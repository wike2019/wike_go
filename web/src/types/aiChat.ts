import type { KbFilters } from './knowledge'

export interface ChatSession {
  id: number
  title: string
  createdAt: string
  updatedAt: string
}

/** 知识库引用中的图片；path 为回答中引用的地址，url 为带签名的访问地址 */
export interface ChatImage {
  id: number
  path: string
  url: string
}

/** 联网搜索的网页，或 kind 为 kb 时的知识库资料 */
export interface ChatCitation {
  kind?: 'kb'
  title: string
  url: string
  snippet?: string
  kbId?: number
  docId?: number
  version?: number
  chunkId?: number
  titlePath?: string
  appliesTo?: string
  effectiveDate?: string
  score?: number
  imageIds?: number[]
  images?: ChatImage[]
}

export interface ChatMessage {
  id: number
  sessionId: number
  role: 'user' | 'assistant'
  content: string
  reasoning?: string
  webSearch?: boolean
  /** 记在用户消息上，表示这一问使用的知识库 */
  kbId?: number
  kbFilters?: KbFilters
  citations?: ChatCitation[]
  createdAt: string
  /** 正在生成，仅存在于当前页面 */
  pending?: boolean
  /** 正在等待搜索结果，仅存在于当前页面 */
  searching?: boolean
  /** 正在检索知识库，仅存在于当前页面 */
  kbSearching?: boolean
  searchNote?: string
  error?: string
}

export interface ChatMeta {
  configured: boolean
  model: string
}

export interface ChatStreamEvent {
  type: 'session' | 'delta' | 'done' | 'error' | 'search' | 'knowledge'
  id?: number
  title?: string
  content?: string
  reasoning?: string
  messageId?: number
  message?: string
  results?: ChatCitation[]
  /** knowledge 事件中本次检索的降级说明 */
  degraded?: string[]
}

/** 可用于问答的知识库 */
export interface ChatKnowledgeBase {
  id: number
  name: string
  description: string
  docCount: number
}
