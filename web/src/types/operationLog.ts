/** 登录用户发起的增删改请求记录，操作人和 API 信息为操作发生时的快照 */
export interface OperationLog {
  id: number
  createdAt: string
  userId: number
  username: string
  nickname: string
  ip: string
  method: string
  path: string
  apiGroup: string
  apiDesc: string
  /** 业务失败时为业务错误码，否则为 HTTP 状态码 */
  status: number
  errorMsg: string
  /** 毫秒 */
  latency: number
  traceId: string
  userAgent: string
  /** 仅详情接口返回，已脱敏 */
  request?: string
  /** 仅详情接口返回 */
  response?: string
}

export interface OperationLogQuery {
  operator?: string
  method?: string
  path?: string
  status?: number
  /** 格式 YYYY-MM-DD HH:mm:ss */
  startTime?: string
  endTime?: string
  page: number
  count: number
}

export function formatDateTime(value: string) {
  const d = new Date(value)
  const pad = (n: number) => String(n).padStart(2, '0')
  return `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())} ${pad(d.getHours())}:${pad(d.getMinutes())}:${pad(d.getSeconds())}`
}

export function operatorName(log: Pick<OperationLog, 'username' | 'nickname'>) {
  return log.nickname ? `${log.username}(${log.nickname})` : log.username
}

/** JSON 内容格式化后展示，非 JSON 原样返回 */
export function prettyBody(body?: string) {
  if (!body) return ''
  try {
    return JSON.stringify(JSON.parse(body), null, 2)
  } catch {
    return body
  }
}
