import type { RolePermission } from './role'
import type { User } from './user'

export interface LoginForm {
  username: string
  password: string
}

/** 新登录地点需要邮箱验证码确认时返回 */
export interface LoginVerify {
  ticket: string
  /** 脱敏后的收件邮箱，如 a***@example.com */
  email: string
  /** 验证码有效期（秒） */
  expiresIn: number
}

export interface LoginResult {
  token?: string
  verify?: LoginVerify
}

export interface LoginVerifyForm {
  ticket: string
  code: string
}

export interface Profile {
  user: User
  /** 当前用户全部角色合并后的菜单和按钮权限，超级管理员为空 */
  permission: RolePermission
}
