import type { Api, ApiQuery, PageResult } from '@/types/api'
import { request } from '@/utils/request'

export function getApiPage(params: ApiQuery): Promise<PageResult<Api>> {
  return request<PageResult<Api>>({ url: '/apis', method: 'get', params })
}

export function getAllApis(): Promise<Api[]> {
  return request<Api[]>({ url: '/apis/all', method: 'get' })
}

export function getApiGroups(): Promise<string[]> {
  return request<string[]>({ url: '/apis/groups', method: 'get' })
}

export function getApiRoles(id: number): Promise<number[]> {
  return request<number[]>({ url: `/apis/${id}/roles`, method: 'get' })
}

export function saveApiRoles(id: number, roleIds: number[]): Promise<void> {
  return request({ url: `/apis/${id}/roles`, method: 'put', data: { roleIds } })
}
