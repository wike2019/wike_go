import { expect, it } from 'vitest'
import { reactive } from 'vue'
import { lineInRange, matchImage, renderKbMarkdown } from '@/utils/kbMarkdown'
import { renderMarkdown } from '@/utils/markdown'
import { cloneMetadata, type KbImageView, type KbMetadata } from '@/types/knowledge'

it('copies reactive metadata into an independent form value', () => {
  const source = reactive<Partial<KbMetadata>>({ title: '退款政策', tags: ['售后'], custom: { dept: 'finance' } })
  const form = cloneMetadata(source)
  form.tags.push('财务')
  form.custom.owner = '张三'
  expect(form.author).toBe('')
  expect(source.tags).toEqual(['售后'])
  expect(source.custom).toEqual({ dept: 'finance' })
})

function image(dest: string, imageId: number, url?: string): KbImageView {
  return { dest, alt: '', line: 1, imageId, url }
}

it('shows only resolved knowledge images in the source preview', () => {
  const images = [image('images/a.png', 1, '/api/v1/kb/images/1?uid=1&exp=9&sig=x'), image('b.png', 0)]
  images[1].reason = '图片不存在'
  const html = renderKbMarkdown('# 标题\n\n![流程图](images/a.png)\n\n![](b.png)\n\n![](https://evil.test/x.png)\n\n<img src=x onerror=alert(1)>', images)
  expect(html).toContain('<img src="/api/v1/kb/images/1?uid=1&#38;exp=9&#38;sig=x" alt="流程图"')
  expect(html).toContain('[图片（图片不存在）]')
  expect(html).not.toContain('evil.test/x.png"')
  expect(html).not.toContain('<img src=x')
  expect(html).toContain('data-line="1-1"')
})

it('drops unsafe link targets in the source preview', () => {
  const html = renderKbMarkdown('[a](javascript:alert(1)) [b](docs/other.md) [c](https://example.com)', [])
  expect(html).not.toContain('href="javascript:')
  expect(html).not.toContain('href="docs/other.md"')
  expect(html).toContain('href="https://example.com"')
})

it('matches images whose recorded address was truncated', () => {
  const dataUri = `data:image/png;base64,${'A'.repeat(800)}`
  const images = [image(`${dataUri.slice(0, 500)}…`, 3, '/signed')]
  expect(matchImage(images, dataUri)?.imageId).toBe(3)
  expect(matchImage([image('图 1.png', 4)], '%E5%9B%BE%201.png')?.imageId).toBe(4)
  expect(matchImage(images, 'other.png')).toBeUndefined()
})

it('checks whether a block overlaps a chunk line range', () => {
  expect(lineInRange('3-8', 5, 6)).toBe(true)
  expect(lineInRange('3-8', 8, 10)).toBe(true)
  expect(lineInRange('3-8', 9, 10)).toBe(false)
  expect(lineInRange(null, 1, 2)).toBe(false)
})

it('renders only cited knowledge images in chat replies', () => {
  const cited = [{ id: 7, path: '/api/v1/kb/images/7', url: '/api/v1/kb/images/7?uid=1&exp=9&sig=s' }]
  const html = renderMarkdown('![图](/api/v1/kb/images/7)\n\n![伪造](/api/v1/kb/images/8)\n\n![外链](https://evil.test/a.png)\n\n[下载](/api/v1/kb/images/7)', cited)
  expect(html).toContain('<img class="kb-image" src="/api/v1/kb/images/7?uid=1&amp;exp=9&amp;sig=s" alt="图"')
  expect(html).not.toContain('images/8"')
  expect(html).toContain('伪造')
  expect(html).not.toContain('evil.test')
  expect(html).not.toContain('href="/api/v1/kb/images/7"')
})
