/** 与后端 model.KbSettings 保持一致，分数阈值均为 0-1 */
export interface KbSettings {
  chunkMaxChars: number
  chunkOverlap: number
  splitLevel: number
  vectorTopK: number
  textTopK: number
  vectorWeight: number
  textWeight: number
  vectorMinScore: number
  /** 全文召回要求命中的查询词比例（百分比） */
  textMinMatch: number
  rerankEnabled: boolean
  rerankMinScore: number
  /** 低于最高分乘以此比例的结果丢弃，0 为不启用 */
  relativeRatio: number
  /** 重排序不可用时，向量相似度低于此值的结果丢弃 */
  fallbackMinScore: number
  topN: number
  maxContextChars: number
  /** 没有命中资料时直接回复未找到，不调用模型 */
  strictMode: boolean
  imageEnabled: boolean
}

/** 与后端 model.DefaultKbSettings 保持一致 */
export function defaultKbSettings(): KbSettings {
  return {
    chunkMaxChars: 800,
    chunkOverlap: 100,
    splitLevel: 3,
    vectorTopK: 30,
    textTopK: 30,
    vectorWeight: 1,
    textWeight: 1,
    vectorMinScore: 0.3,
    textMinMatch: 30,
    rerankEnabled: true,
    rerankMinScore: 0.35,
    relativeRatio: 0.5,
    fallbackMinScore: 0.5,
    topN: 5,
    maxContextChars: 6000,
    strictMode: true,
    imageEnabled: true,
  }
}

export type KbVisibility = 'private' | 'public'

export interface KnowledgeBase {
  id: number
  name: string
  description: string
  visibility: KbVisibility
  createdBy: number
  /** 首次入库时确定，之后系统换用其他嵌入模型时该库需重建 */
  embeddingModel: string
  dimension: number
  settings: KbSettings
  docCount: number
  canManage: boolean
  createdAt: string
  updatedAt: string
}

export interface KnowledgeBaseForm {
  name: string
  description: string
  visibility: KbVisibility
  settings?: KbSettings
}

/** 文档元数据，固定字段之外的自定义字段放在 custom */
export interface KbMetadata {
  title: string
  author: string
  tags: string[] | null
  category: string
  summary: string
  sourceUrl: string
  appliesTo: string
  /** YYYY-MM-DD */
  effectiveDate: string
  custom: Record<string, string> | null
}

export type KbDocStatus = 'building' | 'active' | 'failed'

export interface KbDocument {
  id: number
  kbId: number
  docKey: string
  name: string
  title: string
  author: string
  tags: string[] | null
  category: string
  appliesTo: string
  effectiveDate: string
  activeVersion: number
  buildingVersion: number
  status: KbDocStatus
  error: string
  enabled: boolean
  chunkCount: number
  imageCount: number
  size: number
  createdAt: string
  updatedAt: string
}

export interface KbDocQuery {
  keyword?: string
  tag?: string
  category?: string
  status?: string
  page: number
  count: number
}

export type KbVersionStatus = 'building' | 'active' | 'archived' | 'failed'

export interface KbDocVersion {
  id: number
  docId: number
  version: number
  status: KbVersionStatus
  error: string
  /** upload 或 metadata（只改元数据） */
  source: string
  fileName: string
  metadata: KbMetadata
  size: number
  chunkCount: number
  createdAt: string
  activatedAt: string | null
}

export interface KbDocDetail {
  document: KbDocument
  metadata: KbMetadata
  versions: KbDocVersion[]
}

export type KbChunkType = 'text' | 'image' | 'summary'

export interface KbChunk {
  id?: number
  seq: number
  chunkType: KbChunkType
  titlePath: string
  content: string
  imageId: number
  imageUrl?: string
  lineStart: number
  lineEnd: number
  charCount: number
  enabled?: boolean
  /** 草稿中单个段落或代码块超过切片上限 */
  oversize?: boolean
}

/** 文档中一处图片引用的解析结果，imageId 为 0 表示图片缺失、过小或无法读取 */
export interface KbImageLink {
  dest: string
  alt: string
  line: number
  imageId: number
  reason?: string
}

export type KbImageStatus = 'pending' | 'ok' | 'failed' | 'skipped'

export interface KbImageView extends KbImageLink {
  url?: string
  status?: KbImageStatus
  summary?: string
  description?: string
  error?: string
  manual?: boolean
  width?: number
  height?: number
}

export interface KbFileView {
  name: string
  body: string
  metadata: KbMetadata
  images: KbImageView[]
}

export interface KbChunkOptions {
  maxChars: number
  overlap: number
  splitLevel: number
}

export type KbUploadStatus = 'parsing' | 'ready' | 'failed' | 'confirmed'

export interface KbUpload {
  id: number
  kbId: number
  docId: number
  fileName: string
  size: number
  status: KbUploadStatus
  error: string
  options: KbChunkOptions
  note: string
  createdAt: string
}

export type KbDraftStatus = 'ok' | 'duplicate_name' | 'duplicate_content' | 'unchanged' | 'invalid' | 'failed'

export interface KbDraftItem {
  id: number
  uploadId: number
  path: string
  docKey: string
  status: KbDraftStatus
  message: string
  existingDoc: number
  metadata: KbMetadata
  metaErrors: Record<string, string> | null
  size: number
  images: KbImageLink[] | null
  warnings: string[] | null
  chunkCount: number
  docId: number
  confirmed: boolean
}

export interface KbDraft {
  upload: KbUpload
  items: KbDraftItem[]
}

export interface KbConfirmResult {
  itemId: number
  path: string
  docId: number
  ok: boolean
  error?: string
}

export interface KbMetadataOptions {
  categories: string[]
  tags: string[]
  appliesTo: string[]
  customKeys: string[]
}

export interface KbFilters {
  tags?: string[]
  category?: string
  appliesTo?: string
  dateFrom?: string
  dateTo?: string
  custom?: Record<string, string>
  docIds?: number[]
}

export interface KbHit {
  chunkId: number
  docId: number
  version: number
  chunkType: KbChunkType
  titlePath: string
  content: string
  imageId?: number
  imageUrl?: string
  lineStart: number
  lineEnd: number
  docName: string
  docTitle: string
  tags: string[] | null
  category?: string
  appliesTo?: string
  effectiveDate?: string
  sourceUrl?: string
  updatedAt: string
  vectorScore?: number
  vectorRank?: number
  textScore?: number
  textRank?: number
  rrfScore: number
  rerankScore?: number
  /** 最终用于排序的分数：重排序分数，或向量相似度 */
  score: number
  dropReason?: string
}

export interface KbSearchResult {
  hits: KbHit[]
  dropped?: KbHit[]
  /** 本次检索的降级说明，如全文检索不可用 */
  degraded: string[]
  reranked: boolean
  costMs: number
}

export type KbTaskStatus = 'pending' | 'running' | 'done' | 'failed'

export interface KbTask {
  id: number
  type: string
  kbId: number
  refId: number
  status: KbTaskStatus
  runAt: string
  attempts: number
  error: string
  createdAt: string
  updatedAt: string
}

export const KB_DOC_STATUS: Record<KbDocStatus, { label: string; type: 'success' | 'warning' | 'danger' }> = {
  building: { label: '建索引中', type: 'warning' },
  active: { label: '已生效', type: 'success' },
  failed: { label: '失败', type: 'danger' },
}

export const KB_VERSION_STATUS: Record<KbVersionStatus, { label: string; type: 'success' | 'warning' | 'danger' | 'info' }> = {
  building: { label: '建索引中', type: 'warning' },
  active: { label: '当前版本', type: 'success' },
  archived: { label: '已归档', type: 'info' },
  failed: { label: '失败', type: 'danger' },
}

export const KB_DRAFT_STATUS: Record<KbDraftStatus, { label: string; type: 'success' | 'warning' | 'danger' | 'info' }> = {
  ok: { label: '可入库', type: 'success' },
  duplicate_name: { label: '同名文档已存在', type: 'warning' },
  duplicate_content: { label: '内容重复', type: 'warning' },
  unchanged: { label: '未变化', type: 'info' },
  invalid: { label: '不合法', type: 'danger' },
  failed: { label: '解析失败', type: 'danger' },
}

export const KB_IMAGE_STATUS: Record<KbImageStatus, { label: string; type: 'success' | 'warning' | 'danger' | 'info' }> = {
  pending: { label: '识别中', type: 'warning' },
  ok: { label: '已识别', type: 'success' },
  failed: { label: '识别失败', type: 'danger' },
  skipped: { label: '未识别', type: 'info' },
}

export const KB_CHUNK_TYPE: Record<KbChunkType, string> = {
  text: '正文',
  image: '图片',
  summary: '摘要',
}

export const KB_TASK_TYPE: Record<string, string> = {
  parse_upload: '解析上传',
  build_version: '建索引',
  delete_version: '清理旧版本',
  delete_doc: '删除文档',
  delete_kb: '删除知识库',
}

export const KB_TASK_STATUS: Record<KbTaskStatus, { label: string; type: 'success' | 'warning' | 'danger' | 'info' }> = {
  pending: { label: '等待中', type: 'info' },
  running: { label: '执行中', type: 'warning' },
  done: { label: '已完成', type: 'success' },
  failed: { label: '失败', type: 'danger' },
}

export function emptyMetadata(): KbMetadata {
  return { title: '', author: '', tags: [], category: '', summary: '', sourceUrl: '', appliesTo: '', effectiveDate: '', custom: {} }
}

/** 深拷贝为可编辑的表单数据；入参可能是响应式代理，不能用 structuredClone */
export function cloneMetadata(m?: Partial<KbMetadata>): KbMetadata {
  return { ...emptyMetadata(), ...m, tags: [...(m?.tags ?? [])], custom: { ...(m?.custom ?? {}) } }
}
