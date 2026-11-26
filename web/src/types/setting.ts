/** 与后端 model.PasswordPolicy 保持一致 */
export interface PasswordPolicy {
  minLength: number
  requireUpper: boolean
  requireLower: boolean
  requireDigit: boolean
  requireSpecial: boolean
}

export type MailEncryption = 'ssl' | 'starttls' | 'none'

/** 发件邮箱（SMTP）配置，与后端 model.MailConfig 保持一致；读取时 password 恒为空，用 hasPassword 表示是否已设置 */
export interface MailConfig {
  host: string
  port: number
  encryption: MailEncryption
  from: string
  fromName: string
  /** 为空时使用发件邮箱登录 */
  username: string
  /** 保存时留空表示不修改 */
  password: string
  hasPassword?: boolean
}

export const MAIL_ENCRYPTIONS: { value: MailEncryption; label: string; port: number }[] = [
  { value: 'ssl', label: 'SSL/TLS', port: 465 },
  { value: 'starttls', label: 'STARTTLS', port: 587 },
  { value: 'none', label: '不加密', port: 25 },
]

/** 兼容 OpenAI 接口的模型配置，与后端 model.AIModelConfig 保持一致；读取时 apiKey 恒为空，用 hasApiKey 表示是否已设置 */
export interface AIModelConfig {
  baseUrl: string
  /** 保存时留空表示不修改 */
  apiKey: string
  model: string
  hasApiKey?: boolean
}

export interface AIEmbeddingConfig extends AIModelConfig {
  /** 0 表示使用模型默认维度 */
  dimensions: number
}

/** 大模型配置：chat 用于问答查询，embedding 用于生成文本向量，vision 用于把知识库文档中的图片转成文字，rerank 用于知识库检索结果重排序 */
export interface AIConfig {
  chat: AIModelConfig
  embedding: AIEmbeddingConfig
  vision: AIModelConfig
  rerank: AIModelConfig
}

export type AITestTarget = keyof AIConfig

export const AI_MAX_DIMENSIONS = 16384

export const PASSWORD_MIN_LENGTH_LIMIT = 6
export const PASSWORD_MAX_LENGTH = 32

export function describePasswordPolicy(p: PasswordPolicy) {
  const kinds = [
    p.requireUpper && '大写字母',
    p.requireLower && '小写字母',
    p.requireDigit && '数字',
    p.requireSpecial && '特殊字符',
  ].filter(Boolean)
  const msg = `密码需为${p.minLength}-${PASSWORD_MAX_LENGTH}位`
  return kinds.length ? `${msg}，且包含${kinds.join('、')}` : msg
}

/** 返回密码不满足策略的原因，满足时返回空字符串；特殊字符指字母、数字和空白以外的字符 */
export function checkPassword(p: PasswordPolicy, password: string) {
  const length = [...password].length
  if (length > PASSWORD_MAX_LENGTH) return `密码不能超过${PASSWORD_MAX_LENGTH}位`
  const ok =
    length >= p.minLength &&
    (!p.requireUpper || /\p{Lu}/u.test(password)) &&
    (!p.requireLower || /\p{Ll}/u.test(password)) &&
    (!p.requireDigit || /\p{Nd}/u.test(password)) &&
    (!p.requireSpecial || /[^\p{L}\p{Nd}\s]/u.test(password))
  return ok ? '' : describePasswordPolicy(p)
}
