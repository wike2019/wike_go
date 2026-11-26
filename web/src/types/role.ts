/** 与后端 model.DataScope 保持一致 */
export const DataScope = {
  All: 1,
  Dept: 2,
  DeptAndChild: 3,
  Self: 4,
  Custom: 5,
} as const

export type DataScope = (typeof DataScope)[keyof typeof DataScope]

export const dataScopeOptions = [
  { value: DataScope.All, label: '全部数据' },
  { value: DataScope.Dept, label: '本部门' },
  { value: DataScope.DeptAndChild, label: '本部门及以下' },
  { value: DataScope.Self, label: '仅本人' },
  { value: DataScope.Custom, label: '自定义部门' },
]

export function dataScopeLabel(scope: DataScope) {
  return dataScopeOptions.find((o) => o.value === scope)?.label ?? '未知'
}

export interface Role {
  id: number
  name: string
  remark: string
  dataScope: DataScope
}

export type RoleForm = Pick<Role, 'name' | 'remark'> & { id?: number }

export interface RolePermission {
  menuIds: number[]
  /** 键为菜单ID，值为授予的按钮名称 */
  buttons: Record<number, string[]>
}

export interface RoleDataScope {
  dataScope: DataScope
  /** 仅在 dataScope 为自定义部门时有意义 */
  deptIds: number[]
}
