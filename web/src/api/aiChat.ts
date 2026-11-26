import type { ChatKnowledgeBase, ChatMessage, ChatMeta, ChatSession, ChatStreamEvent } from '@/types/aiChat'
import type { KbFilters, KbMetadataOptions } from '@/types/knowledge'
import { request } from '@/utils/request'
import { sessionSignal } from '@/utils/session'
import { postEventStream } from '@/utils/sse'

const STREAM_TIMEOUT = 6 * 60 * 1000

export function getChatMeta(): Promise<ChatMeta> {
  return request<ChatMeta>({ url: '/ai-chats/meta', method: 'get' })
}

export function getChatSessions(): Promise<ChatSession[]> {
  return request<ChatSession[]>({ url: '/ai-chats', method: 'get' })
}

export function getChatMessages(id: number, signal?: AbortSignal): Promise<ChatMessage[]> {
  return request<ChatMessage[]>({ url: `/ai-chats/${id}/messages`, method: 'get', signal: signal && AbortSignal.any([signal, sessionSignal()]) })
}

export function getChatKnowledgeBases(): Promise<ChatKnowledgeBase[]> {
  return request<ChatKnowledgeBase[]>({ url: '/ai-chats/knowledge-bases', method: 'get' })
}

export function getChatKbOptions(id: number): Promise<KbMetadataOptions> {
  return request<KbMetadataOptions>({ url: `/ai-chats/knowledge-bases/${id}/options`, method: 'get' })
}

/** 提问时选择的知识库和元数据过滤条件，与联网搜索互斥 */
export interface ChatKbOptions {
  kbId?: number
  kbFilters?: KbFilters
}

export function renameChatSession(id: number, title: string): Promise<void> {
  return request({ url: `/ai-chats/${id}`, method: 'put', data: { title } })
}

export function deleteChatSession(id: number): Promise<void> {
  return request({ url: `/ai-chats/${id}`, method: 'delete' })
}

export type ChatStreamBody =
  | ({ sessionId?: number; content: string; search?: boolean } & ChatKbOptions)
  | ({ regenerateId: number; search?: boolean } & ChatKbOptions)

const STREAM_EVENTS = new Set<string>(['session', 'delta', 'done', 'error', 'search', 'knowledge'])

/** 发送新消息，或在 regenerateId 有值时重新生成该对话的最后一条回复 */
export function streamChat(body: ChatStreamBody, onEvent: (event: ChatStreamEvent) => void, signal: AbortSignal): Promise<void> {
  const regenerate = 'regenerateId' in body
  return postEventStream(
    `/ai-chats/${regenerate ? `${body.regenerateId}/regenerate` : 'completions'}`,
    regenerate ? { search: body.search === true, kbId: body.kbId, kbFilters: body.kbFilters } : body,
    onEvent,
    signal,
    STREAM_EVENTS,
    STREAM_TIMEOUT,
  )
}
