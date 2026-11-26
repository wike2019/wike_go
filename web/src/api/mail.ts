import type { PageResult } from '@/types/api'
import type {
  MailDraft,
  MailGroups,
  MailInput,
  MailMessage,
  MailMessageDetail,
  MailMessageQuery,
  MailMeta,
  MailPreview,
  MailUser,
} from '@/types/mail'
import { download, request, type DownloadResult } from '@/utils/request'

/** 带附件时上传可能较慢，后端读超时为 5 分钟 */
const SEND_TIMEOUT = 5 * 60 * 1000

export function getMailMeta(): Promise<MailMeta> {
  return request<MailMeta>({ url: '/mail/meta', method: 'get' })
}

export function searchMailUsers(params: { keyword?: string; page: number; count: number }): Promise<PageResult<MailUser>> {
  return request<PageResult<MailUser>>({ url: '/mail/recipients/users', method: 'get', params })
}

export function getMailGroups(): Promise<MailGroups> {
  return request<MailGroups>({ url: '/mail/recipients/groups', method: 'get' })
}

export function expandMailGroups(deptIds: number[], roleIds: number[], children: boolean): Promise<MailUser[]> {
  return request<MailUser[]>({
    url: '/mail/recipients/expand',
    method: 'get',
    params: { deptIds: deptIds.join(','), roleIds: roleIds.join(','), children: children ? 1 : 0 },
  })
}

export function previewMail(format: MailInput['format'], content: string, signal?: AbortSignal): Promise<MailPreview> {
  return request<MailPreview>({ url: '/mail/preview', method: 'post', data: { format, content }, signal })
}

/** 有附件时以 multipart 提交，payload 为邮件 JSON */
export function sendMail(input: MailInput, files: File[] = []): Promise<{ id: number }> {
  if (!files.length) return request({ url: '/mail/send', method: 'post', data: input, timeout: SEND_TIMEOUT })
  const form = new FormData()
  form.append('payload', JSON.stringify(input))
  files.forEach((f) => form.append('files', f, f.name))
  return request({ url: '/mail/send', method: 'post', data: form, timeout: SEND_TIMEOUT })
}

export function getMailMessages(params: MailMessageQuery): Promise<PageResult<MailMessage>> {
  return request<PageResult<MailMessage>>({ url: '/mail/messages', method: 'get', params })
}

export function getMailMessage(id: number): Promise<MailMessageDetail> {
  return request<MailMessageDetail>({ url: `/mail/messages/${id}`, method: 'get' })
}

export function downloadMailAttachment(id: number, attachmentId: number): Promise<DownloadResult> {
  return download({ url: `/mail/messages/${id}/attachments/${attachmentId}`, method: 'get', timeout: 60000 })
}

export function resendMail(id: number, onlyFailed: boolean): Promise<{ id: number }> {
  return request({ url: `/mail/messages/${id}/resend`, method: 'post', data: { onlyFailed }, timeout: SEND_TIMEOUT })
}

export function getMailDrafts(): Promise<MailDraft[]> {
  return request<MailDraft[]>({ url: '/mail/drafts', method: 'get' })
}

export function getMailDraft(id: number): Promise<MailDraft> {
  return request<MailDraft>({ url: `/mail/drafts/${id}`, method: 'get' })
}

export function saveMailDraft(input: MailInput, id?: number): Promise<{ id: number; updatedAt: string }> {
  return id
    ? request({ url: `/mail/drafts/${id}`, method: 'put', data: input })
    : request({ url: '/mail/drafts', method: 'post', data: input })
}

export function deleteMailDraft(id: number): Promise<void> {
  return request({ url: `/mail/drafts/${id}`, method: 'delete' })
}
