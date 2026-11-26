export type MailFormat = 'markdown' | 'html'

export type MailKind = 'to' | 'cc' | 'bcc'

export type MailStatus = 'sending' | 'success' | 'partial' | 'failed'

export type MailRecipientStatus = 'pending' | 'success' | 'failed'

/** 与后端 model.MailAddress 保持一致，userId 不为 0 表示选自系统用户 */
export interface MailAddress {
  email: string
  name: string
  userId: number
}

/** 与后端 mailLimits 保持一致 */
export interface MailLimits {
  maxRecipients: number
  maxSubjectRunes: number
  maxContentBytes: number
  maxAttachments: number
  maxAttachmentBytes: number
  sendsPerMinute: number
  recipientsPerHour: number
}

/** 发件邮箱只返回地址和名称；未配置时 configured 为 false */
export interface MailMeta {
  configured: boolean
  from: string
  fromName: string
  /** 当前用户的有效邮箱，没有时为空 */
  selfEmail: string
  limits: MailLimits
}

export interface MailUser {
  id: number
  username: string
  nickname: string
  email: string
  hasEmail: boolean
}

export interface MailGroup {
  id: number
  name: string
  /** 数据范围内有邮箱的启用成员数，部门不含下级 */
  count: number
  children?: MailGroup[]
}

export interface MailGroups {
  depts: MailGroup[]
  roles: MailGroup[]
}

export interface MailInput {
  subject: string
  format: MailFormat
  content: string
  to: MailAddress[]
  cc: MailAddress[]
  bcc: MailAddress[]
  /** 只发给自己 */
  test?: boolean
}

export interface MailPreview {
  /** 实际发送的完整 HTML 文档，只能放在 sandbox iframe 中展示 */
  html: string
  text: string
}

export interface MailMessage {
  id: number
  createdAt: string
  finishedAt: string | null
  userId: number
  username: string
  nickname: string
  from: string
  fromName: string
  subject: string
  format: MailFormat
  isTest: boolean
  status: MailStatus
  total: number
  successCount: number
  failCount: number
  error: string
  attachmentCount: number
  attachmentSize: number
}

export interface MailRecipient {
  id: number
  kind: MailKind
  email: string
  name: string
  userId: number
  status: MailRecipientStatus
  error: string
}

export interface MailAttachment {
  id: number
  name: string
  contentType: string
  size: number
}

export interface MailMessageDetail extends MailMessage {
  content: string
  html: string
  text: string
  recipients: MailRecipient[]
  attachments: MailAttachment[]
}

export interface MailMessageQuery {
  keyword?: string
  status?: MailStatus | ''
  sender?: string
  page: number
  count: number
}

export interface MailDraft {
  id: number
  createdAt: string
  updatedAt: string
  subject: string
  format: MailFormat
  content?: string
  to: MailAddress[]
  cc: MailAddress[]
  bcc: MailAddress[]
}

export const MAIL_STATUS: Record<MailStatus, { label: string; type: 'primary' | 'success' | 'warning' | 'danger' }> = {
  sending: { label: '发送中', type: 'primary' },
  success: { label: '成功', type: 'success' },
  partial: { label: '部分失败', type: 'warning' },
  failed: { label: '失败', type: 'danger' },
}

export const MAIL_RECIPIENT_STATUS: Record<MailRecipientStatus, { label: string; type: 'info' | 'success' | 'danger' }> = {
  pending: { label: '发送中', type: 'info' },
  success: { label: '已投递', type: 'success' },
  failed: { label: '失败', type: 'danger' },
}

export const MAIL_KIND_LABEL: Record<MailKind, string> = { to: '收件人', cc: '抄送', bcc: '密送' }
