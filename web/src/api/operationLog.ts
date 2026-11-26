import type { PageResult } from '@/types/api'
import type { OperationLog, OperationLogQuery } from '@/types/operationLog'
import { request } from '@/utils/request'

export function getOperationLogPage(params: OperationLogQuery): Promise<PageResult<OperationLog>> {
  return request<PageResult<OperationLog>>({ url: '/operation-logs', method: 'get', params })
}

export function getOperationLog(id: number): Promise<OperationLog> {
  return request<OperationLog>({ url: `/operation-logs/${id}`, method: 'get' })
}
