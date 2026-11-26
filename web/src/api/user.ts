import type { PageResult } from '@/types/api'
import type { User, UserForm, UserQuery } from '@/types/user'
import { request } from '@/utils/request'

export function getUserPage(params: UserQuery): Promise<PageResult<User>> {
  return request<PageResult<User>>({ url: '/users', method: 'get', params })
}

export function createUser(data: UserForm): Promise<void> {
  return request({ url: '/users', method: 'post', data })
}

export function updateUser(id: number, data: UserForm): Promise<void> {
  return request({ url: `/users/${id}`, method: 'put', data })
}

export function deleteUser(id: number): Promise<void> {
  return request({ url: `/users/${id}`, method: 'delete' })
}

export function saveUserRoles(id: number, roleIds: number[]): Promise<void> {
  return request({ url: `/users/${id}/roles`, method: 'put', data: { roleIds } })
}

export function saveUserDepts(id: number, deptIds: number[]): Promise<void> {
  return request({ url: `/users/${id}/depts`, method: 'put', data: { deptIds } })
}

export function saveUserEnabled(id: number, enabled: boolean): Promise<void> {
  return request({ url: `/users/${id}/enabled`, method: 'put', data: { enabled } })
}

export function resetUserPassword(id: number, password: string): Promise<void> {
  return request({ url: `/users/${id}/password`, method: 'put', data: { password } })
}
