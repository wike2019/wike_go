import type { RouteRecordRaw } from 'vue-router'
import NotFound from '@/components/NotFound.vue'
import type { Menu } from '@/types/menu'
import router, { LAYOUT_ROUTE_NAME } from './index'
import { viewModules } from './views'

let removeRoutes: Array<() => void> = []

export function joinPath(base: string, path: string): string {
  if (path.startsWith('/')) return path
  return `${base.replace(/\/$/, '')}/${path}`
}

function isNavigable(menu: Menu): boolean {
  return !menu.hidden && !menu.path.includes(':')
}

function toRoute(menu: Menu, parentPath: string): RouteRecordRaw {
  const fullPath = joinPath(parentPath, menu.path)
  const children = menu.children ?? []
  const record: RouteRecordRaw = {
    path: menu.path,
    name: menu.name,
    component: viewModules[menu.component] ?? NotFound,
    meta: { title: menu.meta.title, icon: menu.meta.icon, hidden: menu.hidden },
    children: children.map((child) => toRoute(child, fullPath)),
  }
  const first = children.find(isNavigable) ?? children.find((c) => !c.path.includes(':'))
  if (first) record.redirect = joinPath(fullPath, first.path)
  return record
}

/** 用最新的菜单树替换之前注册的动态路由 */
export function syncMenuRoutes(menus: Menu[]) {
  removeRoutes.forEach((remove) => remove())
  removeRoutes = menus.map((menu) => router.addRoute(LAYOUT_ROUTE_NAME, toRoute(menu, '/')))
}

/** 第一个在侧边栏可见的叶子菜单，作为首页 */
export function findHomePath(menus: Menu[], parentPath = '/'): string | undefined {
  for (const menu of menus) {
    if (!isNavigable(menu)) continue
    const fullPath = joinPath(parentPath, menu.path)
    if (!menu.children?.length) return fullPath
    const childPath = findHomePath(menu.children, fullPath)
    if (childPath) return childPath
  }
  return undefined
}
