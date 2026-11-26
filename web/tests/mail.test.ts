import { afterEach, expect, it } from 'vitest'
import { mount } from '@vue/test-utils'
import { defineComponent, h, ref } from 'vue'
import ElementPlus from 'element-plus'
import MailFrame from '@/views/mail/components/MailFrame.vue'
import RecipientInput from '@/views/mail/components/RecipientInput.vue'
import type { MailAddress } from '@/types/mail'
import { byteLength, extractBody, isValidEmail, mergeAddresses, parseAddressList } from '@/utils/mail'

const wrappers: ReturnType<typeof mount>[] = []
afterEach(() => wrappers.splice(0).forEach((w) => w.unmount()))

it('validates addresses like the backend', () => {
  expect(isValidEmail('a.b+tag@example.co')).toBe(true)
  for (const bad of ['a@b', 'a b@c.d', '张三 <a@b.c>', 'a@b.c>\r\nBcc: x@y.z', `${'a'.repeat(250)}@b.cn`]) {
    expect(isValidEmail(bad)).toBe(false)
  }
})

it('parses pasted lists with names, mixed separators and invalid entries', () => {
  const { valid, invalid } = parseAddressList('张三 <zs@example.com>, ls@example.com；ww@example.com\n"赵六"<zl@example.com>  a@x.com b@y.com; bad, @no')
  expect(valid.map((a) => a.email)).toEqual(['zs@example.com', 'ls@example.com', 'ww@example.com', 'zl@example.com', 'a@x.com', 'b@y.com'])
  expect(valid[0].name).toBe('张三')
  expect(valid[3].name).toBe('赵六')
  expect(invalid).toEqual(['bad', '@no'])
})

it('dedupes case-insensitively against the list and other fields', () => {
  const list: MailAddress[] = [{ email: 'A@example.com', name: '', userId: 0 }]
  const { list: next, added, duplicated } = mergeAddresses(
    list,
    [
      { email: 'a@EXAMPLE.com', name: '', userId: 0 },
      { email: 'cc@example.com', name: '', userId: 0 },
      { email: 'new@example.com', name: 'N', userId: 3 },
      { email: 'New@example.com', name: '', userId: 0 },
    ],
    new Set(['cc@example.com']),
  )
  expect(next.map((a) => a.email)).toEqual(['A@example.com', 'new@example.com'])
  expect(added).toBe(1)
  expect(duplicated).toBe(3)
})

it('counts utf-8 bytes and extracts the body fragment for markdown to html conversion', () => {
  expect(byteLength('邮件a')).toBe(7)
  expect(extractBody('<!DOCTYPE html><html><head><meta charset="utf-8"></head><body style="x"><div><p>正文</p></div></body></html>')).toBe('<div><p>正文</p></div>')
})

it('renders mail html only inside a script-free sandboxed iframe', () => {
  const w = mount(MailFrame, { props: { html: '<p>hi</p><script>parent.alert(1)</script>' } })
  wrappers.push(w)
  const frame = w.find('iframe')
  expect(frame.attributes('sandbox')).toBe('allow-same-origin')
  expect(frame.attributes('srcdoc')).toContain('<script>')
  expect(w.html()).not.toMatch(/allow-(scripts|popups|forms|top-navigation)/)
  expect(w.find('p').exists()).toBe(false)
})

it('adds typed and pasted addresses as chips and skips ones taken by other fields', async () => {
  const model = ref<MailAddress[]>([])
  const Host = defineComponent({
    setup: () => () =>
      h(RecipientInput, {
        label: '收件人',
        taken: new Set(['cc@example.com']),
        modelValue: model.value,
        'onUpdate:modelValue': (v: MailAddress[]) => (model.value = v),
      }),
  })
  const w = mount(Host, { global: { plugins: [ElementPlus] }, attachTo: document.body })
  wrappers.push(w)
  const input = w.find('input.chip-input')
  await input.setValue('one@example.com')
  await input.trigger('keydown', { key: 'Enter' })
  expect(model.value.map((a) => a.email)).toEqual(['one@example.com'])

  const clipboardData = { getData: () => 'two@example.com; cc@example.com\nbad-address, one@example.com' }
  await input.trigger('paste', { clipboardData })
  expect(model.value.map((a) => a.email)).toEqual(['one@example.com', 'two@example.com'])
  expect((input.element as HTMLInputElement).value).toBe('bad-address')
  expect(w.text()).toContain('2 人')

  await input.setValue('')
  await input.trigger('keydown', { key: 'Backspace' })
  expect(model.value.map((a) => a.email)).toEqual(['one@example.com'])
})
