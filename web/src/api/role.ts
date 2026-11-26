import type { Role, RoleDataScope, RoleForm, RolePermission } from '@/types/role'
import { request } from '@/utils/request'

export function getRoles(): Promise<Role[]> {
  return request<Role[]>({ url: '/roles', method: 'get' })
}

export function createRole(data: RoleForm): Promise<void> {
  return request({ url: '/roles', method: 'post', data })
}

export function updateRole(id: number, data: RoleForm): Promise<void> {
  return request({ url: `/roles/${id}`, method: 'put', data })
}

export function deleteRole(id: number): Promise<void> {
  return request({ url: `/roles/${id}`, method: 'delete' })
}

export function getRolePermission(id: number): Promise<RolePermission> {
  return request<RolePermission>({ url: `/roles/${id}/permissions`, method: 'get' })
}

export function saveRolePermission(id: number, data: RolePermission & { apiIds?: number[] }): Promise<void> {
  return request({ url: `/roles/${id}/permissions`, method: 'put', data })
}

export function getRoleApis(id: number): Promise<number[]> {
  return request<number[]>({ url: `/roles/${id}/apis`, method: 'get' })
}

export function saveRoleApis(id: number, apiIds: number[]): Promise<void> {
  return request({ url: `/roles/${id}/apis`, method: 'put', data: { apiIds } })
}

export function getRoleDataScope(id: number): Promise<RoleDataScope> {
  return request<RoleDataScope>({ url: `/roles/${id}/data-scope`, method: 'get' })
}

export function saveRoleDataScope(id: number, data: RoleDataScope): Promise<void> {
  return request({ url: `/roles/${id}/data-scope`, method: 'put', data })
}
