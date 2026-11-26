import type { RouteComponent } from 'vue-router'

const modules = import.meta.glob<RouteComponent>([
  '../views/**/*.vue',
  '!../views/**/components/**',
])

/** 可作为菜单组件的页面，key 形如 views/permission/menu/index.vue */
export const viewModules = Object.fromEntries(
  Object.entries(modules).map(([path, loader]) => [path.replace(/^\.\.\//, ''), loader]),
)

export const viewPaths = Object.keys(viewModules).sort()
