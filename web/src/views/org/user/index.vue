<script setup lang="ts">
import { onMounted, reactive, ref, useTemplateRef } from 'vue'
import { ElMessage, ElMessageBox } from 'element-plus'
import { Delete, Edit, Key, Plus, Refresh, Search, UserFilled } from '@element-plus/icons-vue'
import { getDeptTree } from '@/api/dept'
import { getRoles } from '@/api/role'
import { deleteUser, getUserPage, saveUserDepts, saveUserEnabled, saveUserRoles } from '@/api/user'
import { useButtonAuth } from '@/composables/useButtonAuth'
import { usePermissionStore } from '@/stores/permission'
import type { Dept } from '@/types/dept'
import type { Role } from '@/types/role'
import type { User, UserOrderKey, UserQuery } from '@/types/user'
import PasswordDialog from './components/PasswordDialog.vue'
import UserDialog from './components/UserDialog.vue'

type Filters = Pick<UserQuery, 'username' | 'nickname' | 'phone' | 'email'>

const can = useButtonAuth()
const permission = usePermissionStore()
const dialogRef = useTemplateRef('dialogRef')
const passwordDialogRef = useTemplateRef('passwordDialogRef')
const loading = ref(false)
const users = ref<User[]>([])
const roles = ref<Role[]>([])
const depts = ref<Dept[]>([])
const total = ref(0)
const filters = reactive<Filters>({})
const query = reactive<UserQuery>({ page: 1, count: 10 })

async function loadUsers() {
  loading.value = true
  try {
    const res = await getUserPage(query)
    users.value = res.data
    total.value = res.page.sumCount
  } finally {
    loading.value = false
  }
}

async function loadOptions() {
  const [allRoles, deptTree] = await Promise.all([getRoles(), getDeptTree()])
  roles.value = allRoles
  depts.value = deptTree
}

function handleSearch() {
  Object.assign(query, filters, { page: 1 })
  loadUsers()
}

function handleReset() {
  Object.assign(filters, { username: '', nickname: '', phone: '', email: '' })
  handleSearch()
}

function handleSortChange({ prop, order }: { prop: UserOrderKey; order: 'ascending' | 'descending' | null }) {
  query.orderKey = order ? prop : undefined
  query.desc = order === 'descending'
  loadUsers()
}

function handleSizeChange() {
  query.page = 1
  loadUsers()
}

// 行内修改失败时重新拉取，避免界面停留在未保存的值上
async function saveInline(action: () => Promise<void>, msg: string) {
  try {
    await action()
    ElMessage.success(msg)
  } catch {
    await loadUsers()
  }
}

function handleRolesChange(user: User) {
  saveInline(() => saveUserRoles(user.id, user.roleIds), '角色已保存')
}

function handleDeptsChange(user: User) {
  saveInline(() => saveUserDepts(user.id, user.deptIds), '部门已保存')
}

function handleEnabledChange(user: User) {
  saveInline(() => saveUserEnabled(user.id, user.enabled), user.enabled ? '已启用' : '已禁用')
}

async function handleDelete(user: User) {
  const confirmed = await ElMessageBox.confirm(`确定要删除用户「${user.username}」吗？`, '提示', {
    type: 'warning',
    confirmButtonText: '删除',
    cancelButtonText: '取消',
  })
    .then(() => true)
    .catch(() => false)
  if (!confirmed) return

  await deleteUser(user.id)
  ElMessage.success('删除成功')
  if (users.value.length === 1 && query.page > 1) query.page--
  await loadUsers()
}

onMounted(() => {
  loadUsers()
  loadOptions()
})
</script>

<template>
  <div class="user-page">
    <el-card shadow="never" class="search-card">
      <el-form :model="filters" inline @submit.prevent="handleSearch">
        <el-form-item label="用户名">
          <el-input v-model="filters.username" placeholder="用户名" clearable />
        </el-form-item>
        <el-form-item label="昵称">
          <el-input v-model="filters.nickname" placeholder="昵称" clearable />
        </el-form-item>
        <el-form-item label="手机号">
          <el-input v-model="filters.phone" placeholder="手机号" clearable />
        </el-form-item>
        <el-form-item label="邮箱">
          <el-input v-model="filters.email" placeholder="邮箱" clearable />
        </el-form-item>
        <el-form-item>
          <el-button type="primary" :icon="Search" native-type="submit">查询</el-button>
          <el-button :icon="Refresh" @click="handleReset">重置</el-button>
        </el-form-item>
      </el-form>
    </el-card>

    <el-card shadow="never" class="table-card">
      <div class="toolbar">
        <el-button v-if="can('add')" type="primary" :icon="Plus" @click="dialogRef?.open()">新增用户</el-button>
      </div>

      <el-table v-loading="loading" :data="users" row-key="id" @sort-change="handleSortChange">
        <el-table-column label="头像" width="70" align="center">
          <template #default="{ row }">
            <el-avatar :size="32" :src="row.avatar || undefined" :icon="UserFilled" />
          </template>
        </el-table-column>
        <el-table-column prop="id" label="ID" width="80" sortable="custom" />
        <el-table-column prop="username" label="用户名" min-width="120" sortable="custom" show-overflow-tooltip />
        <el-table-column prop="nickname" label="昵称" min-width="110" show-overflow-tooltip />
        <el-table-column prop="phone" label="手机号" min-width="120" />
        <el-table-column prop="email" label="邮箱" min-width="160" show-overflow-tooltip />
        <el-table-column label="用户角色" min-width="180">
          <template #default="{ row }">
            <el-select
              v-model="row.roleIds"
              multiple
              collapse-tags
              collapse-tags-tooltip
              placeholder="未分配"
              :disabled="!can('edit') || !permission.isSuperAdmin"
              @change="handleRolesChange(row)"
            >
              <el-option v-for="role in roles" :key="role.id" :label="role.name" :value="role.id" />
            </el-select>
          </template>
        </el-table-column>
        <el-table-column label="所属部门" min-width="180">
          <template #default="{ row }">
            <el-tree-select
              v-model="row.deptIds"
              :data="depts"
              :props="{ label: 'name' }"
              node-key="id"
              multiple
              check-strictly
              collapse-tags
              collapse-tags-tooltip
              default-expand-all
              :render-after-expand="false"
              placeholder="未分配"
              :disabled="!can('edit') || !permission.isSuperAdmin"
              @change="handleDeptsChange(row)"
            />
          </template>
        </el-table-column>
        <el-table-column label="启用" width="80">
          <template #default="{ row }">
            <el-switch
              v-model="row.enabled"
              :disabled="!can('edit') || row.isAdmin"
              @change="handleEnabledChange(row)"
            />
          </template>
        </el-table-column>
        <el-table-column label="操作" width="230" fixed="right">
          <template #default="{ row }">
            <el-button
              v-if="can('delete') && !row.isAdmin"
              type="danger"
              link
              :icon="Delete"
              @click="handleDelete(row)"
            >
              删除
            </el-button>
            <el-button v-if="can('edit') && (permission.isSuperAdmin || !row.isAdmin)" type="primary" link :icon="Edit" @click="dialogRef?.open(row)">
              编辑
            </el-button>
            <el-button
              v-if="can('resetPassword') && (permission.isSuperAdmin || !row.isAdmin)"
              type="primary"
              link
              :icon="Key"
              @click="passwordDialogRef?.open(row)"
            >
              重置密码
            </el-button>
          </template>
        </el-table-column>
      </el-table>

      <div class="pagination">
        <el-pagination
          v-model:current-page="query.page"
          v-model:page-size="query.count"
          :total="total"
          :page-sizes="[10, 20, 50, 100]"
          layout="total, sizes, prev, pager, next, jumper"
          background
          @current-change="loadUsers"
          @size-change="handleSizeChange"
        />
      </div>
    </el-card>

    <UserDialog ref="dialogRef" :roles="roles" :depts="depts" @saved="loadUsers" />
    <PasswordDialog ref="passwordDialogRef" />
  </div>
</template>

<style scoped>
.user-page {
  display: flex;
  flex-direction: column;
  gap: 12px;
}

.search-card,
.table-card {
  border: none;
}

.search-card :deep(.el-form-item) {
  margin-bottom: 0;
}

.toolbar {
  margin-bottom: 16px;
}

.pagination {
  display: flex;
  justify-content: flex-end;
  margin-top: 16px;
}
</style>
