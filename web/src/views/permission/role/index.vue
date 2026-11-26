<script setup lang="ts">
import { onMounted, ref, useTemplateRef } from 'vue'
import { ElMessage, ElMessageBox } from 'element-plus'
import { ArrowDown, Delete, Edit, Key, Plus } from '@element-plus/icons-vue'
import { deleteRole, getRoles, saveRoleDataScope } from '@/api/role'
import { useButtonAuth } from '@/composables/useButtonAuth'
import { usePermissionStore } from '@/stores/permission'
import { DataScope, dataScopeLabel, dataScopeOptions, type Role } from '@/types/role'
import DataScopeDialog from './components/DataScopeDialog.vue'
import PermissionDrawer from './components/PermissionDrawer.vue'
import RoleDialog from './components/RoleDialog.vue'

const can = useButtonAuth()
const permission = usePermissionStore()
const dialogRef = useTemplateRef('dialogRef')
const drawerRef = useTemplateRef('drawerRef')
const scopeDialogRef = useTemplateRef('scopeDialogRef')
const loading = ref(false)
const roles = ref<Role[]>([])

async function loadRoles() {
  loading.value = true
  try {
    roles.value = await getRoles()
  } finally {
    loading.value = false
  }
}

async function handleSaved() {
  await loadRoles()
  await permission.refresh()
}

async function handleDelete(role: Role) {
  const confirmed = await ElMessageBox.confirm(
    `确定要删除角色「${role.name}」吗？该角色的菜单和按钮权限会一并删除。`,
    '提示',
    { type: 'warning', confirmButtonText: '删除', cancelButtonText: '取消' },
  )
    .then(() => true)
    .catch(() => false)
  if (!confirmed) return

  await deleteRole(role.id)
  ElMessage.success('删除成功')
  await handleSaved()
}

// 自定义部门需要先选部门，由弹窗保存；再次选择自定义部门可修改已选部门
async function handleDataScope(role: Role, scope: DataScope) {
  if (scope === DataScope.Custom) {
    scopeDialogRef.value?.open(role)
    return
  }
  if (scope === role.dataScope) return
  await saveRoleDataScope(role.id, { dataScope: scope, deptIds: [] })
  ElMessage.success('数据权限已保存')
  await loadRoles()
}

onMounted(loadRoles)
</script>

<template>
  <el-card shadow="never" class="role-page">
    <div class="toolbar">
      <el-button v-if="can('add')" type="primary" :icon="Plus" @click="dialogRef?.open()">
        新增角色
      </el-button>
    </div>

    <el-table v-loading="loading" :data="roles" row-key="id">
      <el-table-column prop="id" label="ID" width="90" />
      <el-table-column prop="name" label="角色名称" min-width="160" />
      <el-table-column label="数据权限" width="160">
        <template #default="{ row }">
          <el-dropdown v-if="can('dataScope')" trigger="click" @command="handleDataScope(row, $event)">
            <span class="scope-trigger">
              {{ dataScopeLabel(row.dataScope) }}
              <el-icon><ArrowDown /></el-icon>
            </span>
            <template #dropdown>
              <el-dropdown-menu>
                <el-dropdown-item
                  v-for="o in dataScopeOptions"
                  :key="o.value"
                  :command="o.value"
                  :disabled="o.value === row.dataScope && o.value !== DataScope.Custom"
                >
                  {{ o.label }}
                </el-dropdown-item>
              </el-dropdown-menu>
            </template>
          </el-dropdown>
          <span v-else>{{ dataScopeLabel(row.dataScope) }}</span>
        </template>
      </el-table-column>
      <el-table-column prop="remark" label="备注" min-width="240" show-overflow-tooltip />
      <el-table-column label="操作" width="240" fixed="right">
        <template #default="{ row }">
          <el-button v-if="can('permission')" type="primary" link :icon="Key" @click="drawerRef?.open(row)">
            设置权限
          </el-button>
          <el-button v-if="can('edit')" type="primary" link :icon="Edit" @click="dialogRef?.open(row)">
            编辑
          </el-button>
          <el-button v-if="can('delete')" type="danger" link :icon="Delete" @click="handleDelete(row)">
            删除
          </el-button>
        </template>
      </el-table-column>
    </el-table>

    <RoleDialog ref="dialogRef" @saved="handleSaved" />
    <PermissionDrawer ref="drawerRef" @saved="handleSaved" />
    <DataScopeDialog ref="scopeDialogRef" @saved="loadRoles" />
  </el-card>
</template>

<style scoped>
.role-page {
  border: none;
}

.toolbar {
  margin-bottom: 16px;
}

.scope-trigger {
  display: inline-flex;
  align-items: center;
  gap: 4px;
  cursor: pointer;
  color: var(--el-color-primary);
}
</style>
