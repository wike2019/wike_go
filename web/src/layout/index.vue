<script setup lang="ts">
import { computed } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { storeToRefs } from 'pinia'
import { ArrowDown, Expand, Fold, Grid, SwitchButton, UserFilled } from '@element-plus/icons-vue'
import { LAYOUT_ROUTE_NAME, LOGIN_ROUTE_NAME } from '@/router'
import { useAppStore } from '@/stores/app'
import { useMenuStore } from '@/stores/menu'
import { usePermissionStore } from '@/stores/permission'
import { useUserStore } from '@/stores/user'
import type { Menu } from '@/types/menu'
import SidebarItem from './components/SidebarItem.vue'

const route = useRoute()
const router = useRouter()
const appStore = useAppStore()
const permission = usePermissionStore()
const userStore = useUserStore()
const { sidebarCollapsed } = storeToRefs(appStore)
const { routeMenus } = storeToRefs(useMenuStore())

// 过滤掉隐藏的、当前用户无权访问的菜单；子菜单全被过滤掉的目录也一并隐藏
function filterMenus(menus: Menu[]): Menu[] {
  return menus.flatMap((m) => {
    if (m.hidden || !permission.canAccess(m.name)) return []
    if (!m.children?.length) return [m]
    const children = filterMenus(m.children)
    return children.length ? [{ ...m, children }] : []
  })
}

const sidebarMenus = computed(() => filterMenus(routeMenus.value))
const breadcrumbs = computed(() => route.matched.filter((r) => r.meta.title))
const forbidden = computed(
  () =>
    permission.ready &&
    route.matched.some(
      (r) =>
        typeof r.name === 'string' &&
        r.name !== LAYOUT_ROUTE_NAME &&
        r.name !== 'notFound' &&
        r.name !== 'forbidden' &&
        !permission.canAccess(r.name),
    ),
)

async function handleLogout() {
  await userStore.logout()
  router.replace({ name: LOGIN_ROUTE_NAME })
}

function retryPermissions() { permission.refresh().catch(() => undefined) }
</script>

<template>
  <el-container class="layout">
    <el-aside :width="sidebarCollapsed ? '64px' : '220px'" class="layout-aside">
      <div class="logo">
        <el-icon :size="22"><Grid /></el-icon>
        <span v-show="!sidebarCollapsed">Wike Admin</span>
      </div>
      <el-scrollbar>
        <el-menu
          router
          :default-active="route.path"
          :collapse="sidebarCollapsed"
          :collapse-transition="false"
          class="layout-menu"
        >
          <SidebarItem v-for="menu in sidebarMenus" :key="menu.id" :menu="menu" base-path="/" />
        </el-menu>
      </el-scrollbar>
    </el-aside>

    <el-container direction="vertical" class="layout-body">
      <el-header class="layout-header" height="56px">
        <el-icon class="collapse-btn" :size="18" @click="appStore.toggleSidebar">
          <Expand v-if="sidebarCollapsed" />
          <Fold v-else />
        </el-icon>
        <el-breadcrumb separator="/">
          <el-breadcrumb-item v-for="item in breadcrumbs" :key="item.path">
            {{ item.meta.title }}
          </el-breadcrumb-item>
        </el-breadcrumb>
        <div class="header-right">
          <el-dropdown trigger="click" @command="handleLogout">
            <span class="user-entry">
              <el-avatar :size="28" :src="userStore.profile?.user.avatar || undefined" :icon="UserFilled" />
              <span>{{ userStore.displayName }}</span>
              <el-tag v-if="permission.isSuperAdmin" size="small" effect="plain">超级管理员</el-tag>
              <el-icon><ArrowDown /></el-icon>
            </span>
            <template #dropdown>
              <el-dropdown-menu>
                <el-dropdown-item command="logout" :icon="SwitchButton">退出登录</el-dropdown-item>
              </el-dropdown-menu>
            </template>
          </el-dropdown>
        </div>
      </el-header>

      <el-main class="layout-main">
        <el-result v-if="permission.error" icon="error" title="权限加载失败">
          <template #extra><el-button @click="retryPermissions">重试</el-button></template>
        </el-result>
        <el-skeleton v-else-if="!permission.ready" animated />
        <el-result
          v-else-if="forbidden"
          icon="warning"
          title="无权访问"
          sub-title="当前账号未被授予该页面的访问权限，请联系管理员分配"
        />
        <router-view v-else />
      </el-main>
    </el-container>
  </el-container>
</template>

<style scoped>
.layout {
  height: 100%;
}

.layout-aside {
  display: flex;
  flex-direction: column;
  background: #fff;
  border-right: 1px solid var(--el-border-color-lighter);
  transition: width 0.2s;
  overflow: hidden;
}

.logo {
  display: flex;
  align-items: center;
  justify-content: center;
  gap: 8px;
  height: 56px;
  flex-shrink: 0;
  font-size: 18px;
  font-weight: 600;
  color: var(--el-color-primary);
  white-space: nowrap;
}

.layout-menu {
  border-right: none;
}

.layout-body {
  min-width: 0;
}

.layout-header {
  display: flex;
  align-items: center;
  gap: 16px;
  background: #fff;
  border-bottom: 1px solid var(--el-border-color-lighter);
}

.collapse-btn {
  cursor: pointer;
  color: var(--el-text-color-regular);
}

.header-right {
  display: flex;
  align-items: center;
  gap: 8px;
  margin-left: auto;
  color: var(--el-text-color-regular);
}

.user-entry {
  display: flex;
  align-items: center;
  gap: 8px;
  cursor: pointer;
  outline: none;
  color: var(--el-text-color-regular);
}

.layout-main {
  padding: 16px;
}
</style>
