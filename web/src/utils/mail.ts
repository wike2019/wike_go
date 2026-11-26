import type { MailAddress, MailUser } from '@/types/mail'

/** 与后端 model.ValidMailAddress 保持一致，不接受带名称的形式 */
const MAIL_PATTERN = /^[^\s@<>",;]+@[^\s@<>",;]+\.[^\s@<>",;]+$/

export function isValidEmail(email: string): boolean {
  return email.length <= 254 && MAIL_PATTERN.test(email)
}

/** 去重用的键，地址不区分大小写 */
export function mailKey(email: string): string {
  return email.trim().toLowerCase()
}

export function userToAddress(u: MailUser): MailAddress {
  return { email: u.email, name: u.nickname || u.username, userId: u.id }
}

/**
 * 解析手动输入或粘贴的地址列表：以逗号、分号（含全角）、换行分隔，
 * 支持「名称 <a@b.com>」；没有尖括号但含空白时按空白再拆分
 */
export function parseAddressList(text: string): { valid: MailAddress[]; invalid: string[] } {
  const valid: MailAddress[] = []
  const invalid: string[] = []
  for (const raw of text.split(/[,;，；\n\r]+/)) {
    let rest = raw.trim()
    while (rest) {
      // 名称不含 @，避免把「a@x.com 张三 <b@y.com>」整段当成名称
      const named = /^(?:"([^"]*)"|([^<>"@]*?))\s*<([^<>]*)>/.exec(rest)
      if (named) {
        const email = named[3].trim()
        if (isValidEmail(email)) valid.push({ email, name: (named[1] ?? named[2] ?? '').trim(), userId: 0 })
        else invalid.push(named[0].trim())
        rest = rest.slice(named[0].length).trim()
        continue
      }
      const part = /^\S+/.exec(rest)![0]
      if (isValidEmail(part)) valid.push({ email: part, name: '', userId: 0 })
      else invalid.push(part)
      rest = rest.slice(part.length).trim()
    }
  }
  return { valid, invalid }
}

/**
 * 把 incoming 合并进 list：taken 为其他字段（抄送、密送等）已占用的键，与 list 本身一起参与去重。
 * 返回新数组和被忽略的重复数
 */
export function mergeAddresses(list: MailAddress[], incoming: MailAddress[], taken: Set<string> = new Set()) {
  const seen = new Set([...taken, ...list.map((a) => mailKey(a.email))])
  const next = [...list]
  let duplicated = 0
  for (const a of incoming) {
    const key = mailKey(a.email)
    if (seen.has(key)) {
      duplicated++
      continue
    }
    seen.add(key)
    next.push({ ...a, email: a.email.trim() })
  }
  return { list: next, added: next.length - list.length, duplicated }
}

export function formatAddress(a: MailAddress): string {
  return a.name ? `${a.name} <${a.email}>` : a.email
}

export function formatBytes(n: number): string {
  if (n < 1024) return `${n} B`
  if (n < 1 << 20) return `${(n / 1024).toFixed(1)} KB`
  return `${(n / (1 << 20)).toFixed(1)} MB`
}

/** UTF-8 字节数，与后端对正文大小的限制一致 */
export function byteLength(text: string): number {
  return new TextEncoder().encode(text).length
}

/** 取出预览文档 body 中的片段，用于把 Markdown 转换为 HTML 源码 */
export function extractBody(html: string): string {
  const doc = new DOMParser().parseFromString(html, 'text/html')
  return doc.body.innerHTML.trim()
}
