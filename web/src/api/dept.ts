import type { Dept, DeptForm } from '@/types/dept'
import { request } from '@/utils/request'

export function getDeptTree(): Promise<Dept[]> {
  return request<Dept[]>({ url: '/depts/tree', method: 'get' })
}

export function createDept(data: DeptForm): Promise<void> {
  return request({ url: '/depts', method: 'post', data })
}

export function updateDept(id: number, data: DeptForm): Promise<void> {
  return request({ url: `/depts/${id}`, method: 'put', data })
}

export function deleteDept(id: number): Promise<void> {
  return request({ url: `/depts/${id}`, method: 'delete' })
}

export function getDeptUsers(id: number): Promise<number[]> {
  return request<number[]>({ url: `/depts/${id}/users`, method: 'get' })
}

export function saveDeptUsers(id: number, userIds: number[]): Promise<void> {
  return request({ url: `/depts/${id}/users`, method: 'put', data: { userIds } })
}
