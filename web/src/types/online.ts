/** 在线会话，每个账号同一时间只有一个会话 */
export interface OnlineUser {
  sessionId: string
  userId: number
  username: string
  nickname: string
  deptNames: string[]
  /** 首次访问时的 IP */
  ip: string
  /** 如「江苏省 南京市」，无法识别时为空 */
  location: string
  browser: string
  os: string
  loginAt: string
  lastAccessAt: string
  /** 是否为当前浏览器自己的会话，不能强退 */
  current: boolean
}

export interface OnlineUserQuery {
  ip?: string
  username?: string
  page: number
  count: number
}
