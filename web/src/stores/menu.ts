import { defineStore } from 'pinia'
import { computed, ref } from 'vue'
import { getMenuTree } from '@/api/menu'
import { findHomePath, syncMenuRoutes } from '@/router/menuRoutes'
import { createEmptyMenuForm, type Menu } from '@/types/menu'
import { assertSession, sessionVersion } from '@/utils/session'
import { useUserStore } from './user'

const MENU_PAGE = 'views/permission/menu/index.vue'

function containsComponent(menus: Menu[], component: string): boolean {
  return menus.some(
    (m) => m.component === component || containsComponent(m.children ?? [], component),
  )
}

// 数据库里没有指向菜单管理页的菜单时（如初始化的空库），补一个入口，否则无法再进入菜单管理
const fallbackMenu: Menu = {
  ...createEmptyMenuForm(),
  id: -1,
  name: '__menuFallback',
  path: '/permission/menu',
  component: MENU_PAGE,
  meta: { title: '菜单管理', icon: 'Menu' },
}

export const useMenuStore = defineStore('menu', () => {
  const menus = ref<Menu[]>([])
  const loaded = ref(false)
  let pending: Promise<void> | undefined
  let revision = 0

  /** 用于注册路由和渲染侧边栏的菜单树 */
  const routeMenus = computed(() => {
    const profile = useUserStore().profile
    if (!profile) return []
    if (profile.user.isAdmin) {
      return containsComponent(menus.value, MENU_PAGE) ? menus.value : [...menus.value, fallbackMenu]
    }
    const allowed = new Set(profile.permission.menuIds)
    const filter = (list: Menu[]): Menu[] => list.filter(m => allowed.has(m.id))
      .map(m => ({ ...m, children: m.children ? filter(m.children) : undefined }))
    return filter(menus.value)
  })
  const homePath = computed(() => findHomePath(routeMenus.value) ?? '/forbidden')

  function load(force = false): Promise<void> {
    if (pending) return pending
    if (loaded.value && !force) return Promise.resolve()
    const version = sessionVersion()
    const current = revision
    const task = (async () => {
      const result = await getMenuTree()
      assertSession(version)
      if (current !== revision) return
      menus.value = result
      syncMenuRoutes(routeMenus.value)
      loaded.value = true
    })()
    pending = task
    return task.finally(() => { if (pending === task) pending = undefined })
  }

  function reset() {
    revision++
    pending = undefined
    menus.value = []
    loaded.value = false
    syncMenuRoutes([])
  }

  return { menus, loaded, routeMenus, homePath, load, reset }
})
