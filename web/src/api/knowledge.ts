import type { PageResult } from '@/types/api'
import type {
  KbChunk,
  KbChunkOptions,
  KbConfirmResult,
  KbDocDetail,
  KbDocQuery,
  KbDocument,
  KbDraft,
  KbDraftItem,
  KbFileView,
  KbFilters,
  KbMetadata,
  KbMetadataOptions,
  KbSearchResult,
  KbTask,
  KbUpload,
  KnowledgeBase,
  KnowledgeBaseForm,
} from '@/types/knowledge'
import { request } from '@/utils/request'

/** 上传大文件时放宽的超时，后端读超时为 10 分钟 */
const UPLOAD_TIMEOUT = 10 * 60 * 1000
/** 命中测试会调用嵌入和重排序模型 */
const SEARCH_TIMEOUT = 90 * 1000

export function getKnowledgeBases(): Promise<KnowledgeBase[]> {
  return request<KnowledgeBase[]>({ url: '/kb/bases', method: 'get' })
}

export function createKnowledgeBase(data: KnowledgeBaseForm): Promise<KnowledgeBase> {
  return request<KnowledgeBase>({ url: '/kb/bases', method: 'post', data })
}

export function updateKnowledgeBase(id: number, data: KnowledgeBaseForm): Promise<KnowledgeBase> {
  return request<KnowledgeBase>({ url: `/kb/bases/${id}`, method: 'put', data })
}

export function deleteKnowledgeBase(id: number): Promise<void> {
  return request({ url: `/kb/bases/${id}`, method: 'delete' })
}

export function getKbDocuments(kbId: number, params: KbDocQuery): Promise<PageResult<KbDocument>> {
  return request<PageResult<KbDocument>>({ url: `/kb/bases/${kbId}/documents`, method: 'get', params })
}

export function getKbMetadataOptions(kbId: number): Promise<KbMetadataOptions> {
  return request<KbMetadataOptions>({ url: `/kb/bases/${kbId}/metadata-options`, method: 'get' })
}

export function getKbTasks(kbId: number): Promise<KbTask[]> {
  return request<KbTask[]>({ url: `/kb/bases/${kbId}/tasks`, method: 'get' })
}

export function searchKbTest(kbId: number, query: string, filters: KbFilters): Promise<KbSearchResult> {
  return request<KbSearchResult>({
    url: `/kb/bases/${kbId}/search-test`,
    method: 'post',
    data: { query, filters },
    timeout: SEARCH_TIMEOUT,
  })
}

export interface KbUploadForm {
  file: File
  options: KbChunkOptions
  note?: string
}

function uploadForm({ file, options, note }: KbUploadForm): FormData {
  const form = new FormData()
  form.append('file', file)
  form.append('maxChars', String(options.maxChars))
  form.append('overlap', String(options.overlap))
  form.append('splitLevel', String(options.splitLevel))
  if (note) form.append('note', note)
  return form
}

/** 上传 md 或 zip，返回后后台解析，通过 getKbDraft 轮询结果；docId 有值时为给该文档上传新版本 */
export function uploadKbFile(
  target: { kbId: number } | { docId: number },
  data: KbUploadForm,
  onProgress?: (percent: number) => void,
): Promise<KbUpload> {
  const url = 'docId' in target ? `/kb/documents/${target.docId}/versions` : `/kb/bases/${target.kbId}/documents/preview`
  return request<KbUpload>({
    url,
    method: 'post',
    data: uploadForm(data),
    timeout: UPLOAD_TIMEOUT,
    onUploadProgress: (e) => onProgress?.(e.total ? Math.round((e.loaded / e.total) * 100) : 0),
  })
}

export function getKbDraft(uploadId: number): Promise<KbDraft> {
  return request<KbDraft>({ url: `/kb/drafts/${uploadId}`, method: 'get' })
}

export function getKbDraftChunks(uploadId: number, itemId: number): Promise<KbChunk[]> {
  return request<KbChunk[]>({ url: `/kb/drafts/${uploadId}/items/${itemId}/chunks`, method: 'get' })
}

export function getKbDraftFile(uploadId: number, itemId: number): Promise<KbFileView> {
  return request<KbFileView>({ url: `/kb/drafts/${uploadId}/items/${itemId}/file`, method: 'get' })
}

export function saveKbDraftMetadata(uploadId: number, itemId: number, data: KbMetadata): Promise<KbDraftItem> {
  return request<KbDraftItem>({ url: `/kb/drafts/${uploadId}/items/${itemId}/metadata`, method: 'put', data })
}

export function rechunkKbDraft(uploadId: number, options: KbChunkOptions): Promise<void> {
  return request({ url: `/kb/drafts/${uploadId}/rechunk`, method: 'post', data: options })
}

export function confirmKbDraft(uploadId: number, itemIds: number[]): Promise<KbConfirmResult[]> {
  return request<KbConfirmResult[]>({ url: `/kb/drafts/${uploadId}/confirm`, method: 'post', data: { itemIds } })
}

export function discardKbDraft(uploadId: number): Promise<void> {
  return request({ url: `/kb/drafts/${uploadId}`, method: 'delete' })
}

export function getKbDocument(id: number): Promise<KbDocDetail> {
  return request<KbDocDetail>({ url: `/kb/documents/${id}`, method: 'get' })
}

export function deleteKbDocument(id: number): Promise<void> {
  return request({ url: `/kb/documents/${id}`, method: 'delete' })
}

export function setKbDocumentEnabled(id: number, enabled: boolean): Promise<void> {
  return request({ url: `/kb/documents/${id}/enabled`, method: 'put', data: { enabled } })
}

/** 修改元数据会生成新版本，建索引完成后生效 */
export function saveKbDocumentMetadata(id: number, data: KbMetadata): Promise<void> {
  return request({ url: `/kb/documents/${id}/metadata`, method: 'put', data })
}

export function retryKbDocument(id: number): Promise<void> {
  return request({ url: `/kb/documents/${id}/retry`, method: 'post' })
}

export function getKbVersionFile(docId: number, version: number): Promise<KbFileView> {
  return request<KbFileView>({ url: `/kb/documents/${docId}/versions/${version}/file`, method: 'get' })
}

export function getKbVersionChunks(docId: number, version: number): Promise<KbChunk[]> {
  return request<KbChunk[]>({ url: `/kb/documents/${docId}/versions/${version}/chunks`, method: 'get' })
}

/** 修改图片描述；同一知识库中引用该图片的文档共用描述，uploadId 为在上传预览中修改时的上传 */
export function saveKbImage(id: number, data: { summary: string; description: string; uploadId?: number }): Promise<void> {
  return request({ url: `/kb/images/${id}`, method: 'put', data })
}

export function redescribeKbImage(id: number, uploadId?: number): Promise<void> {
  return request({ url: `/kb/images/${id}/describe`, method: 'post', data: { uploadId } })
}
