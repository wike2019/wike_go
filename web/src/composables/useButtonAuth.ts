import { useRoute } from 'vue-router'
import { usePermissionStore } from '@/stores/permission'

/**
 * 按当前路由对应菜单（路由 name 即菜单的路由Name）判断按钮权限。
 * 模板中用法：v-if="can('add')"，按钮名称需与菜单「可控按钮配置」中的按钮名称一致。
 */
export function useButtonAuth() {
  const route = useRoute()
  const permission = usePermissionStore()
  return (button: string) => permission.canUse(String(route.name ?? ''), button)
}
