import type { PageResult } from '@/types/api'
import type { LoginLog, LoginLogQuery } from '@/types/loginLog'
import { request } from '@/utils/request'

export function getLoginLogPage(params: LoginLogQuery): Promise<PageResult<LoginLog>> {
  return request<PageResult<LoginLog>>({ url: '/login-logs', method: 'get', params })
}
