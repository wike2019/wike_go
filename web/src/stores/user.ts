import { defineStore } from 'pinia'
import { computed, ref } from 'vue'
import { getProfile, login as loginApi, logout as logoutApi, verifyLogin as verifyLoginApi } from '@/api/auth'
import type { LoginForm, LoginResult, LoginVerify, LoginVerifyForm, Profile } from '@/types/auth'
import { getToken, removeToken, setToken } from '@/utils/token'
import { assertSession, invalidateSession, sessionVersion } from '@/utils/session'
import { clearDictionaryCache } from '@/utils/dictionary'
import { useMenuStore } from './menu'
import { usePermissionStore } from './permission'

export const useUserStore = defineStore('user', () => {
  const token = ref(getToken())
  const profile = ref<Profile | null>(null)

  const displayName = computed(() => profile.value?.user.nickname || profile.value?.user.username || '')

  /** 新登录地点需要邮箱验证时返回验证信息，此时尚未登录 */
  async function login(form: LoginForm): Promise<LoginVerify | undefined> {
    const res = await loginApi(form)
    if (res.verify) return res.verify
    applyToken(res)
  }

  async function verifyLogin(form: LoginVerifyForm) {
    applyToken(await verifyLoginApi(form))
  }

  function applyToken(res: LoginResult) {
    if (!res.token) throw new Error('登录失败')
    token.value = res.token
    setToken(res.token)
    // 上一个会话失效时正在进行的菜单请求可能把空菜单标记为已加载，新会话需重新加载
    resetSession()
  }

  async function loadProfile() {
    const version = sessionVersion()
    const result = await getProfile()
    assertSession(version)
    profile.value = result
    return result
  }

  async function logout() {
    const version = sessionVersion()
    await logoutApi().catch(() => undefined)
    if (version === sessionVersion()) clear()
  }

  /** 清除本地登录状态 */
  function clear() {
    token.value = ''
    removeToken()
    resetSession()
  }

  function resetSession() {
    invalidateSession()
    clearDictionaryCache()
    profile.value = null
    useMenuStore().reset()
    usePermissionStore().reset()
  }

  return { token, profile, displayName, login, verifyLogin, loadProfile, logout, clear }
})
