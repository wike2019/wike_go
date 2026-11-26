export interface User {
  id: number
  username: string
  nickname: string
  phone: string
  email: string
  avatar: string
  enabled: boolean
  /** 超级管理员不能删除或禁用 */
  isAdmin: boolean
  roleIds: number[]
  deptIds: number[]
}

/** password 仅新增时提交，编辑用户请走重置密码 */
export type UserForm = Omit<User, 'id' | 'isAdmin'> & { id?: number; password?: string }

export type UserOrderKey = 'id' | 'username'

export interface UserQuery {
  username?: string
  nickname?: string
  phone?: string
  email?: string
  page: number
  count: number
  orderKey?: UserOrderKey
  desc?: boolean
}

export function createEmptyUserForm(): UserForm {
  return {
    username: '',
    password: '',
    nickname: '',
    phone: '',
    email: '',
    avatar: '',
    enabled: true,
    roleIds: [],
    deptIds: [],
  }
}
