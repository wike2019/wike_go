<script setup lang="ts">
import { nextTick, onMounted, reactive, ref, useTemplateRef } from 'vue'
import { ElMessage, ElMessageBox } from 'element-plus'
import { Delete, Edit, Plus, Refresh, Search } from '@element-plus/icons-vue'
import { deleteDept, getDeptTree, getDeptUsers, saveDeptUsers } from '@/api/dept'
import { getUserPage } from '@/api/user'
import { useButtonAuth } from '@/composables/useButtonAuth'
import type { Dept } from '@/types/dept'
import type { User, UserQuery } from '@/types/user'
import DeptDialog from './components/DeptDialog.vue'

type Filters = Pick<UserQuery, 'username' | 'nickname'>

const can = useButtonAuth()
const dialogRef = useTemplateRef('dialogRef')
const tableRef = useTemplateRef('tableRef')
const treeRef = useTemplateRef('treeRef')

const deptLoading = ref(false)
const depts = ref<Dept[]>([])
const current = ref<Dept>()

const userLoading = ref(false)
const saving = ref(false)
const users = ref<User[]>([])
const total = ref(0)
const filters = reactive<Filters>({})
const query = reactive<UserQuery>({ page: 1, count: 10 })
/** 当前部门的成员，跨分页保留勾选状态，保存时整体提交 */
const memberIds = ref(new Set<number>())
const dirty = ref(false)

async function loadDepts() {
  deptLoading.value = true
  try {
    depts.value = await getDeptTree()
  } finally {
    deptLoading.value = false
  }
  const exists = current.value && findDept(depts.value, current.value.id)
  if (exists) {
    current.value = exists
    await nextTick()
    treeRef.value?.setCurrentKey(exists.id)
  } else if (depts.value[0]) {
    await selectDept(depts.value[0], true)
  } else {
    current.value = undefined
  }
}

function findDept(list: Dept[], id: number): Dept | undefined {
  for (const dept of list) {
    if (dept.id === id) return dept
    const found = dept.children && findDept(dept.children, id)
    if (found) return found
  }
}

async function confirmDiscard() {
  if (!dirty.value) return true
  return ElMessageBox.confirm('当前部门的成员修改尚未保存，确定放弃吗？', '提示', {
    type: 'warning',
    confirmButtonText: '放弃',
    cancelButtonText: '取消',
  })
    .then(() => true)
    .catch(() => false)
}

async function selectDept(dept: Dept, force = false) {
  if (!force && current.value?.id === dept.id) return
  if (!force && !(await confirmDiscard())) {
    treeRef.value?.setCurrentKey(current.value?.id)
    return
  }
  current.value = dept
  await nextTick()
  treeRef.value?.setCurrentKey(dept.id)
  dirty.value = false
  memberIds.value = new Set(await getDeptUsers(dept.id))
  syncSelection()
}

async function loadUsers() {
  userLoading.value = true
  try {
    const res = await getUserPage(query)
    users.value = res.data
    total.value = res.page.sumCount
  } finally {
    userLoading.value = false
  }
  syncSelection()
}

async function syncSelection() {
  await nextTick()
  const table = tableRef.value
  if (!table) return
  table.clearSelection()
  users.value.forEach((u) => memberIds.value.has(u.id) && table.toggleRowSelection(u, true))
}

function handleSelect(selection: User[], row: User) {
  if (selection.includes(row)) {
    memberIds.value.add(row.id)
  } else {
    memberIds.value.delete(row.id)
  }
  dirty.value = true
}

function handleSelectAll(selection: User[]) {
  users.value.forEach((u) => (selection.length ? memberIds.value.add(u.id) : memberIds.value.delete(u.id)))
  dirty.value = true
}

function handleSearch() {
  Object.assign(query, filters, { page: 1 })
  loadUsers()
}

function handleReset() {
  Object.assign(filters, { username: '', nickname: '' })
  handleSearch()
}

function handleSizeChange() {
  query.page = 1
  loadUsers()
}

async function handleSaveMembers() {
  if (!current.value) return
  saving.value = true
  try {
    await saveDeptUsers(current.value.id, [...memberIds.value])
    dirty.value = false
    ElMessage.success('成员已保存')
  } finally {
    saving.value = false
  }
}

async function handleDelete(dept: Dept) {
  const confirmed = await ElMessageBox.confirm(
    `确定要删除部门「${dept.name}」吗？部门成员关系会一并删除。`,
    '提示',
    { type: 'warning', confirmButtonText: '删除', cancelButtonText: '取消' },
  )
    .then(() => true)
    .catch(() => false)
  if (!confirmed) return

  await deleteDept(dept.id)
  ElMessage.success('删除成功')
  if (current.value?.id === dept.id) {
    current.value = undefined
    dirty.value = false
  }
  await loadDepts()
}

onMounted(() => {
  loadDepts()
  loadUsers()
})
</script>

<template>
  <div class="dept-page">
    <el-card shadow="never" class="dept-card">
      <div class="card-header">
        <span class="title">部门列表</span>
        <el-button v-if="can('add')" type="primary" :icon="Plus" @click="dialogRef?.open({})">新增部门</el-button>
      </div>
      <el-tree
        ref="treeRef"
        v-loading="deptLoading"
        :data="depts"
        :props="{ label: 'name' }"
        node-key="id"
        highlight-current
        default-expand-all
        :expand-on-click-node="false"
        @node-click="selectDept"
      >
        <template #default="{ data }">
          <div class="tree-node">
            <span class="tree-label">{{ data.name }}</span>
            <span class="tree-actions" @click.stop>
              <el-button v-if="can('add')" link type="primary" :icon="Plus" title="添加子部门" @click="dialogRef?.open({ parentId: data.id })" />
              <el-button v-if="can('edit')" link type="primary" :icon="Edit" title="编辑" @click="dialogRef?.open({ dept: data })" />
              <el-button v-if="can('delete')" link type="danger" :icon="Delete" title="删除" @click="handleDelete(data)" />
            </span>
          </div>
        </template>
        <template #empty>
          <el-empty description="暂无部门" :image-size="80" />
        </template>
      </el-tree>
    </el-card>

    <el-card shadow="never" class="member-card">
      <template v-if="current">
        <div class="card-header">
          <span class="title">「{{ current.name }}」成员</span>
          <el-button v-if="can('member')" type="primary" :loading="saving" @click="handleSaveMembers">
            保存成员
          </el-button>
        </div>

        <el-card shadow="never" class="search-card">
          <el-form :model="filters" inline @submit.prevent="handleSearch">
            <el-form-item label="用户名">
              <el-input v-model="filters.username" placeholder="用户名" clearable />
            </el-form-item>
            <el-form-item label="昵称">
              <el-input v-model="filters.nickname" placeholder="昵称" clearable />
            </el-form-item>
            <el-form-item>
              <el-button type="primary" :icon="Search" native-type="submit">查询</el-button>
              <el-button :icon="Refresh" @click="handleReset">重置</el-button>
            </el-form-item>
          </el-form>
        </el-card>

        <el-table
          ref="tableRef"
          v-loading="userLoading"
          :data="users"
          row-key="id"
          @select="handleSelect"
          @select-all="handleSelectAll"
        >
          <el-table-column type="selection" width="50" :selectable="() => can('member')" />
          <el-table-column prop="id" label="ID" width="90" />
          <el-table-column prop="username" label="用户名" min-width="160" show-overflow-tooltip />
          <el-table-column prop="nickname" label="昵称" min-width="160" show-overflow-tooltip />
        </el-table>

        <div class="pagination">
          <el-pagination
            v-model:current-page="query.page"
            v-model:page-size="query.count"
            :total="total"
            :page-sizes="[10, 20, 50, 100]"
            layout="total, sizes, prev, pager, next"
            background
            @current-change="loadUsers"
            @size-change="handleSizeChange"
          />
        </div>
      </template>
      <el-empty v-else description="请先在左侧选择或新增部门" />
    </el-card>

    <DeptDialog ref="dialogRef" :depts="depts" @saved="loadDepts" />
  </div>
</template>

<style scoped>
.dept-page {
  display: flex;
  gap: 12px;
  align-items: flex-start;
}

.dept-card,
.member-card {
  border: none;
}

.dept-card {
  width: 280px;
  flex-shrink: 0;
}

.member-card {
  flex: 1;
  min-width: 0;
}

.card-header {
  display: flex;
  align-items: center;
  justify-content: space-between;
  margin-bottom: 16px;
}

.title {
  font-weight: 600;
}

.tree-node {
  flex: 1;
  display: flex;
  align-items: center;
  justify-content: space-between;
  min-width: 0;
  padding-right: 8px;
}

.tree-label {
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.tree-actions {
  display: none;
}

.tree-node:hover .tree-actions {
  display: inline-flex;
}

.tree-actions .el-button + .el-button {
  margin-left: 4px;
}

.dept-card :deep(.el-tree-node__content) {
  height: 36px;
  border-radius: 4px;
}

.search-card {
  margin-bottom: 12px;
  background: var(--el-fill-color-lighter);
}

.search-card :deep(.el-form-item) {
  margin-bottom: 0;
}

.pagination {
  display: flex;
  justify-content: flex-end;
  margin-top: 16px;
}
</style>
