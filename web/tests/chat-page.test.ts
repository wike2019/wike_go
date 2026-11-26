import { afterEach, beforeEach, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import { defineComponent, nextTick } from 'vue'
import ElementPlus from 'element-plus'
import ChatPage from '@/views/ai/chat/index.vue'
import * as api from '@/api/aiChat'
import type { ChatMessage, ChatStreamEvent } from '@/types/aiChat'

vi.mock('@/api/aiChat', () => ({
  getChatMeta: vi.fn(), getChatSessions: vi.fn(), getChatMessages: vi.fn(),
  getChatKnowledgeBases: vi.fn(), getChatKbOptions: vi.fn(), streamChat: vi.fn(),
  renameChatSession: vi.fn(), deleteChatSession: vi.fn(),
}))

function deferred<T>() {
  let resolve!: (value: T) => void
  let reject!: (reason: unknown) => void
  const promise = new Promise<T>((yes, no) => { resolve = yes; reject = no })
  return { promise, resolve, reject }
}

const Sidebar = defineComponent({
  props: ['currentId'], emits: ['select', 'create', 'rename', 'remove'],
  template: `<aside><span data-current>{{ currentId }}</span><button data-a @click="$emit('select',1)">A</button><button data-b @click="$emit('select',2)">B</button><button data-new @click="$emit('create')">新建</button></aside>`,
})
const wrappers: ReturnType<typeof mount>[] = []
async function render() {
  const wrapper = mount(ChatPage, { global: { plugins: [ElementPlus], stubs: { SessionSidebar: Sidebar } } })
  wrappers.push(wrapper)
  await flushPromises()
  return wrapper
}
function message(sessionId: number, content: string): ChatMessage {
  return { id: sessionId * 10, sessionId, role: 'user', content, createdAt: new Date().toISOString() }
}

beforeEach(() => {
  vi.resetAllMocks()
  localStorage.clear()
  vi.stubGlobal('matchMedia', vi.fn(() => ({ matches: true, addEventListener() {}, removeEventListener() {} })))
  vi.mocked(api.getChatMeta).mockResolvedValue({ configured: true, model: 'test' })
  vi.mocked(api.getChatSessions).mockResolvedValue([])
  vi.mocked(api.getChatKnowledgeBases).mockResolvedValue([])
  vi.mocked(api.getChatMessages).mockResolvedValue([])
})
afterEach(() => {
  wrappers.splice(0).forEach((w) => w.unmount())
  vi.unstubAllGlobals()
})

it('renders each new-answer delta before the stream completes', async () => {
  const stream = deferred<void>()
  let emit!: (event: ChatStreamEvent) => void
  vi.mocked(api.streamChat).mockImplementation((_body, onEvent) => { emit = onEvent; return stream.promise })
  const w = await render()
  await w.get('textarea').setValue('question')
  await w.get('textarea').trigger('keydown', { key: 'Enter' })
  emit({ type: 'delta', content: '**first**' })
  await nextTick()
  expect(w.get('.markdown strong').text()).toBe('first')
  emit({ type: 'delta', content: ' second' })
  await nextTick()
  expect(w.get('.markdown').text()).toBe('first second')
  stream.resolve()
  await flushPromises()
})

it('removes optimistic messages and restores the draft when sending is rejected', async () => {
  vi.mocked(api.streamChat).mockRejectedValue(new Error('rejected'))
  const w = await render()
  await w.get('textarea').setValue('retry this')
  await w.get('textarea').trigger('keydown', { key: 'Enter' })
  await flushPromises()
  expect(w.findAll('article.message')).toHaveLength(0)
  expect(w.get('textarea').element.value).toBe('retry this')
})

it('ignores an older session response and blocks sending while loading', async () => {
  const a = deferred<ChatMessage[]>(), b = deferred<ChatMessage[]>()
  vi.mocked(api.getChatMessages).mockImplementation(id => id === 1 ? a.promise : b.promise)
  const w = await render()
  await w.get('[data-a]').trigger('click')
  await w.get('[data-b]').trigger('click')
  expect(vi.mocked(api.getChatMessages).mock.calls[0][1]?.aborted).toBe(true)
  await w.get('textarea').setValue('do not send yet')
  await w.get('textarea').trigger('keydown', { key: 'Enter' })
  expect(api.streamChat).not.toHaveBeenCalled()
  b.resolve([message(2, 'B content')])
  await flushPromises()
  a.resolve([message(1, 'A content')])
  await flushPromises()
  expect(w.get('[data-current]').text()).toBe('2')
  expect(w.get('.messages').text()).toContain('B content')
  expect(w.get('.messages').text()).not.toContain('A content')
})

it('invalidates a loading session when starting a new conversation', async () => {
  const pending = deferred<ChatMessage[]>()
  vi.mocked(api.getChatMessages).mockReturnValue(pending.promise)
  const w = await render()
  await w.get('[data-a]').trigger('click')
  await w.get('[data-new]').trigger('click')
  pending.resolve([message(1, 'old content')])
  await flushPromises()
  expect(w.findAll('article.message')).toHaveLength(0)
  expect(w.get('[data-current]').text()).toBe('')
})

it('allows retrying failed message loads without sending into an unseen conversation', async () => {
  vi.mocked(api.getChatMessages).mockRejectedValueOnce(new Error('offline')).mockResolvedValueOnce([message(1, 'loaded')])
  const w = await render()
  await w.get('[data-a]').trigger('click')
  await flushPromises()
  expect(w.get('[role="alert"]').text()).toContain('消息加载失败')
  await w.get('textarea').setValue('wait')
  await w.get('textarea').trigger('keydown', { key: 'Enter' })
  expect(api.streamChat).not.toHaveBeenCalled()
  await w.get('[role="alert"] button').trigger('click')
  await flushPromises()
  expect(w.get('.messages').text()).toContain('loaded')
})

it('aborts streaming on unmount and ignores subsequent events', async () => {
  let signal!: AbortSignal
  const stream = deferred<void>()
  vi.mocked(api.streamChat).mockImplementation((_body, _onEvent, s) => { signal = s; return stream.promise })
  const w = await render()
  await w.get('textarea').setValue('question')
  await w.get('textarea').trigger('keydown', { key: 'Enter' })
  await flushPromises()
  w.unmount()
  expect(signal.aborted).toBe(true)
  const calls = vi.mocked(api.getChatSessions).mock.calls.length
  stream.resolve()
  await flushPromises()
  expect(api.getChatSessions).toHaveBeenCalledTimes(calls)
})
