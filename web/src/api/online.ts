import type { PageResult } from '@/types/api'
import type { OnlineUser, OnlineUserQuery } from '@/types/online'
import { request } from '@/utils/request'

export function getOnlineUserPage(params: OnlineUserQuery): Promise<PageResult<OnlineUser>> {
  return request<PageResult<OnlineUser>>({ url: '/online-users', method: 'get', params })
}

export function kickOnlineUsers(sessionIds: string[]) {
  return request<{ msg: string }>({ url: '/online-users', method: 'delete', data: { sessionIds } })
}
