import { defineStore } from 'pinia'
import { ref } from 'vue'
import type { Menu } from '@/types/menu'
import { useUserStore } from './user'
import { useMenuStore } from './menu'
import { syncMenuRoutes } from '@/router/menuRoutes'
import { assertSession, sessionVersion } from '@/utils/session'

const adminOnlyComponents = new Set([
  'views/permission/menu/index.vue', 'views/permission/role/index.vue',
  'views/permission/api/index.vue', 'views/org/department/index.vue',
  'views/system/config/index.vue',
])

export const usePermissionStore = defineStore('permission', () => {
  const ready = ref(false)
  const error = ref(false)
  let pending: Promise<void> | undefined
  let revision = 0
  /** 超级管理员拥有全部权限 */
  const isSuperAdmin = ref(false)
  /** 菜单 name -> 该菜单下已授予的按钮 */
  const granted = ref(new Map<string, Set<string>>())

  /** 重新拉取当前登录用户的权限，角色授权变更后需调用 */
  function refresh(): Promise<void> {
    if (pending) return pending
    const version = sessionVersion()
    const current = revision
    ready.value = false
    error.value = false
    const task = (async () => {
      const { user, permission } = await useUserStore().loadProfile()
      assertSession(version)
      const menuStore = useMenuStore()
      await menuStore.load()
      assertSession(version)
      if (current !== revision) return
      const menuIds = new Set(permission.menuIds)
      const next = new Map<string, Set<string>>()
      const walk = (list: Menu[]) =>
        list.forEach((m) => {
          if (menuIds.has(m.id)) next.set(m.name, new Set(adminOnlyComponents.has(m.component) ? [] : permission.buttons[m.id] ?? []))
          if (m.children) walk(m.children)
        })
      walk(menuStore.menus)
      isSuperAdmin.value = user.isAdmin
      granted.value = next
      syncMenuRoutes(menuStore.routeMenus)
      ready.value = true
    })().catch(err => {
      if (version === sessionVersion() && current === revision) error.value = true
      throw err
    })
    pending = task
    return task.finally(() => { if (pending === task) pending = undefined })
  }

  function reset() {
    revision++
    pending = undefined
    ready.value = false
    error.value = false
    isSuperAdmin.value = false
    granted.value = new Map()
  }

  function canAccess(menuName: string) {
    return ready.value && (isSuperAdmin.value || granted.value.has(menuName))
  }

  function canUse(menuName: string, button: string) {
    return ready.value && (isSuperAdmin.value || (granted.value.get(menuName)?.has(button) ?? false))
  }

  return { ready, error, isSuperAdmin, refresh, reset, canAccess, canUse }
})
