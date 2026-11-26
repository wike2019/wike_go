import type { LoginForm, LoginResult, LoginVerifyForm, Profile } from '@/types/auth'
import { request } from '@/utils/request'

export function login(data: LoginForm): Promise<LoginResult> {
  return request<LoginResult>({ url: '/auth/login', method: 'post', data })
}

export function verifyLogin(data: LoginVerifyForm): Promise<LoginResult> {
  return request<LoginResult>({ url: '/auth/login/verify', method: 'post', data })
}

export function logout(): Promise<void> {
  return request({ url: '/auth/logout', method: 'post' })
}

export function getProfile(): Promise<Profile> {
  return request<Profile>({ url: '/auth/profile', method: 'get' })
}
