import type { AIConfig, AIEmbeddingConfig, AIModelConfig, AITestTarget, MailConfig, PasswordPolicy } from '@/types/setting'
import { request } from '@/utils/request'

export function getPasswordPolicy(): Promise<PasswordPolicy> {
  return request<PasswordPolicy>({ url: '/settings/password-policy', method: 'get' })
}

export function savePasswordPolicy(data: PasswordPolicy): Promise<void> {
  return request({ url: '/settings/password-policy', method: 'put', data })
}

export function getMailConfig(): Promise<MailConfig> {
  return request<MailConfig>({ url: '/settings/mail', method: 'get' })
}

export function saveMailConfig(data: MailConfig): Promise<void> {
  return request({ url: '/settings/mail', method: 'put', data })
}

/** 使用传入的配置（未保存也可以）发送测试邮件，password 为空时沿用已保存的密码 */
export function sendTestMail(data: MailConfig, to: string): Promise<void> {
  return request({ url: '/settings/mail/test', method: 'post', data: { ...data, to }, timeout: 30000 })
}

export function getAIConfig(): Promise<AIConfig> {
  return request<AIConfig>({ url: '/settings/ai', method: 'get' })
}

export function saveAIConfig(data: AIConfig): Promise<void> {
  return request({ url: '/settings/ai', method: 'put', data })
}

/** 使用传入的配置（未保存也可以）调用一次模型，apiKey 为空时沿用已保存的 Key；返回后端的结果描述 */
export function testAIConfig(target: AITestTarget, config: AIModelConfig | AIEmbeddingConfig): Promise<{ msg: string }> {
  return request({ url: '/settings/ai/test', method: 'post', data: { target, config }, timeout: 90000 })
}
