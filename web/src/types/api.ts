/** 后端注册路由时自动同步的 API，只读 */
export interface Api {
  id: number
  path: string
  method: string
  group: string
  description: string
}

export type ApiOrderKey = 'id' | 'path' | 'group' | 'method'

export interface ApiQuery {
  path?: string
  description?: string
  group?: string
  method?: string
  page: number
  count: number
  orderKey?: ApiOrderKey
  desc?: boolean
}

export interface PageInfo {
  sumPage: number
  sumCount: number
  page: number
  count: number
}

export interface PageResult<T> {
  data: T[]
  page: PageInfo
}

export const API_METHODS = [
  { value: 'GET', label: '查看', tag: 'success' },
  { value: 'POST', label: '创建', tag: 'primary' },
  { value: 'PUT', label: '更新', tag: 'warning' },
  { value: 'PATCH', label: '修改', tag: 'warning' },
  { value: 'DELETE', label: '删除', tag: 'danger' },
] as const

export function methodMeta(method: string) {
  return API_METHODS.find((m) => m.value === method) ?? { value: method, label: method, tag: 'info' as const }
}
