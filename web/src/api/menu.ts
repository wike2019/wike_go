import * as mock from '@/mock/menu'
import type { Menu, MenuForm } from '@/types/menu'
import { request } from '@/utils/request'

const useMock = import.meta.env.VITE_USE_MOCK === 'true'

export function getMenuTree(): Promise<Menu[]> {
  if (useMock) return mock.getMenuTree()
  return request<Menu[]>({ url: '/menus/tree', method: 'get' })
}

export function createMenu(data: MenuForm): Promise<void> {
  if (useMock) return mock.createMenu(data)
  return request({ url: '/menus', method: 'post', data })
}

export function updateMenu(id: number, data: MenuForm): Promise<void> {
  if (useMock) return mock.updateMenu(id, data)
  return request({ url: `/menus/${id}`, method: 'put', data })
}

export function deleteMenu(id: number): Promise<void> {
  if (useMock) return mock.deleteMenu(id)
  return request({ url: `/menus/${id}`, method: 'delete' })
}

export function getMenuRoles(id: number): Promise<number[]> {
  return request<number[]>({ url: `/menus/${id}/roles`, method: 'get' })
}

export function saveMenuRoles(id: number, roleIds: number[]): Promise<void> {
  return request({ url: `/menus/${id}/roles`, method: 'put', data: { roleIds } })
}
