import { ElMessage } from 'element-plus'
import type { Router } from 'vue-router'
import { useMenuStore } from '@/stores/menu'
import { useUserStore } from '@/stores/user'
import { usePermissionStore } from '@/stores/permission'
import { setUnauthorizedHandler } from '@/utils/request'
import { LOGIN_ROUTE_NAME } from './index'

const CHUNK_RELOAD_KEY = 'wike:chunk-reload'

function loginLocation(redirect: string) {
  return { name: LOGIN_ROUTE_NAME, query: redirect === '/' ? {} : { redirect } }
}

function recoverFromStaleChunk(error: unknown) {
  const message = error instanceof Error ? error.message : String(error)
  if (!/Failed to fetch dynamically imported module|Importing a module script failed|error loading dynamically imported module/i.test(message)) return
  if (sessionStorage.getItem(CHUNK_RELOAD_KEY)) {
    sessionStorage.removeItem(CHUNK_RELOAD_KEY)
    return
  }
  sessionStorage.setItem(CHUNK_RELOAD_KEY, '1')
  window.location.reload()
}

export function setupRouterGuard(router: Router) {
  router.onError(recoverFromStaleChunk)
  router.afterEach(() => sessionStorage.removeItem(CHUNK_RELOAD_KEY))

  // 并发请求可能同时返回 401，只有第一个会清掉 token，其余直接忽略，避免重复提示
  setUnauthorizedHandler((msg) => {
    const userStore = useUserStore()
    if (!userStore.token) return
    userStore.clear()
    ElMessage.warning(msg)
    const current = router.currentRoute.value
    if (current.name !== LOGIN_ROUTE_NAME) router.replace(loginLocation(current.fullPath))
  })

  router.beforeEach(async (to) => {
    const userStore = useUserStore()
    if (to.name === LOGIN_ROUTE_NAME) return userStore.token ? '/' : true
    if (!userStore.token) return loginLocation(to.fullPath)
    if (to.name === 'sessionError') return true

    const menuStore = useMenuStore()
    const permission = usePermissionStore()
    if (!menuStore.loaded || !permission.ready) {
      try {
        await permission.refresh()
      } catch {
        if (!userStore.token) return loginLocation(to.fullPath)
        return { name: 'sessionError', query: { redirect: to.fullPath } }
      }
      if (!userStore.token) return loginLocation(to.fullPath)
      return to.path === '/' ? menuStore.homePath : to.fullPath
    }
    if (to.path === '/' && menuStore.homePath !== '/') return menuStore.homePath
    if (to.matched.some(record =>
      record.name && !['layout', 'notFound', 'forbidden'].includes(String(record.name)) &&
      !permission.canAccess(String(record.name)),
    )) return { name: 'forbidden' }
  })
}
