/** 账号密码登录的尝试记录，不存在的账号 userId 为 0 */
export interface LoginLog {
  id: number
  createdAt: string
  userId: number
  username: string
  ip: string
  success: boolean
  message: string
  userAgent: string
}

export interface LoginLogQuery {
  username?: string
  success?: boolean
  /** 格式 YYYY-MM-DD HH:mm:ss */
  startTime?: string
  endTime?: string
  page: number
  count: number
}
