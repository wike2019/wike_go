<script setup lang="ts">
import { onMounted, ref, useTemplateRef } from 'vue'
import { ElMessage, ElMessageBox } from 'element-plus'
import { Delete, Edit, Plus, User } from '@element-plus/icons-vue'
import { deleteMenu, getMenuTree } from '@/api/menu'
import { useButtonAuth } from '@/composables/useButtonAuth'
import { useMenuStore } from '@/stores/menu'
import { usePermissionStore } from '@/stores/permission'
import type { Menu } from '@/types/menu'
import MenuDrawer from './components/MenuDrawer.vue'
import RoleAssignDialog from './components/RoleAssignDialog.vue'

const can = useButtonAuth()
const menuStore = useMenuStore()
const permission = usePermissionStore()
const drawerRef = useTemplateRef('drawerRef')
const roleDialogRef = useTemplateRef('roleDialogRef')
const loading = ref(false)
const menus = ref<Menu[]>([])

async function loadMenus() {
  loading.value = true
  try {
    menus.value = await getMenuTree()
  } finally {
    loading.value = false
  }
}

// 菜单变化会影响动态路由、侧边栏以及当前角色的权限
async function handleSaved() {
  await Promise.all([loadMenus(), menuStore.load(true)])
  await permission.refresh()
}

function handleAdd(parentId = 0) {
  drawerRef.value?.open({ parentId })
}

function handleEdit(menu: Menu) {
  drawerRef.value?.open({ menu })
}

function handleAssignRole(menu: Menu) {
  roleDialogRef.value?.open(menu)
}

async function handleDelete(menu: Menu) {
  const confirmed = await ElMessageBox.confirm(
    `确定要删除菜单「${menu.meta.title}」吗？`,
    '提示',
    { type: 'warning', confirmButtonText: '删除', cancelButtonText: '取消' },
  )
    .then(() => true)
    .catch(() => false)
  if (!confirmed) return

  await deleteMenu(menu.id)
  ElMessage.success('删除成功')
  await handleSaved()
}

onMounted(loadMenus)
</script>

<template>
  <el-card shadow="never" class="menu-page">
    <div class="toolbar">
      <el-button v-if="can('add')" type="primary" :icon="Plus" @click="handleAdd()">
        新增根菜单
      </el-button>
    </div>

    <el-table v-loading="loading" :data="menus" row-key="id">
      <el-table-column prop="id" label="ID" width="90" />
      <el-table-column label="展示名称" min-width="100">
        <template #default="{ row }">{{ row.meta.title }}</template>
      </el-table-column>
      <el-table-column label="图标" min-width="130">
        <template #default="{ row }">
          <span v-if="row.meta.icon" class="icon-cell">
            <el-icon><component :is="row.meta.icon" /></el-icon>
            {{ row.meta.icon }}
          </span>
        </template>
      </el-table-column>
      <el-table-column prop="name" label="路由Name" min-width="100" show-overflow-tooltip />
      <el-table-column prop="path" label="路由Path" min-width="100" show-overflow-tooltip />
      <el-table-column label="是否隐藏" width="80">
        <template #default="{ row }">{{ row.hidden ? '隐藏' : '显示' }}</template>
      </el-table-column>
      <el-table-column prop="parentId" label="父节点" width="70" />
      <el-table-column prop="sort" label="排序" width="60" />
      <el-table-column prop="component" label="文件路径" min-width="150" show-overflow-tooltip />
      <el-table-column label="操作" width="270" fixed="right">
        <template #default="{ row }">
          <el-button v-if="can('addChild')" type="primary" link :icon="Plus" @click="handleAdd(row.id)">
            添加子菜单
          </el-button>
          <el-button v-if="can('edit')" type="primary" link :icon="Edit" @click="handleEdit(row)">
            编辑
          </el-button>
          <el-button v-if="can('assignRole')" type="primary" link :icon="User" @click="handleAssignRole(row)">
            分配角色
          </el-button>
          <el-button v-if="can('delete')" type="danger" link :icon="Delete" @click="handleDelete(row)">
            删除
          </el-button>
        </template>
      </el-table-column>
    </el-table>

    <MenuDrawer ref="drawerRef" :menus="menus" @saved="handleSaved" />
    <RoleAssignDialog ref="roleDialogRef" @saved="permission.refresh()" />
  </el-card>
</template>

<style scoped>
.menu-page {
  border: none;
}

.toolbar {
  margin-bottom: 16px;
}

.icon-cell {
  display: inline-flex;
  align-items: center;
  gap: 6px;
}
</style>
