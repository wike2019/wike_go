import type { ServerState } from '@/types/server'
import { request } from '@/utils/request'

export function getServerState(): Promise<ServerState> {
  return request<ServerState>({ url: '/server/state', method: 'get' })
}
