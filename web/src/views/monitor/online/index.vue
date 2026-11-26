<script setup lang="ts">
import { onMounted, reactive, ref } from 'vue'
import { ElMessage, ElMessageBox } from 'element-plus'
import { Refresh, Search, SwitchButton } from '@element-plus/icons-vue'
import { getOnlineUserPage, kickOnlineUsers } from '@/api/online'
import { useButtonAuth } from '@/composables/useButtonAuth'
import type { OnlineUser, OnlineUserQuery } from '@/types/online'
import { formatDateTime } from '@/types/operationLog'

type Filters = Pick<OnlineUserQuery, 'ip' | 'username'>

const can = useButtonAuth()
const loading = ref(false)
const users = ref<OnlineUser[]>([])
const total = ref(0)
const selected = ref<OnlineUser[]>([])
const filters = reactive<Filters>({})
const query = reactive<OnlineUserQuery>({ page: 1, count: 10 })

async function loadUsers() {
  loading.value = true
  try {
    const res = await getOnlineUserPage(query)
    users.value = res.data
    total.value = res.page.sumCount
  } finally {
    loading.value = false
  }
}

function handleSearch() {
  Object.assign(query, filters, { page: 1 })
  loadUsers()
}

function handleReset() {
  Object.assign(filters, { ip: '', username: '' })
  handleSearch()
}

function handleSizeChange() {
  query.page = 1
  loadUsers()
}

function rowIndex(index: number) {
  return (query.page - 1) * query.count + index + 1
}

async function handleKick(rows: OnlineUser[]) {
  const message =
    rows.length === 1
      ? `确定要强退用户「${rows[0].username}」吗？`
      : `确定要强退选中的 ${rows.length} 个会话吗？`
  const confirmed = await ElMessageBox.confirm(message, '提示', {
    type: 'warning',
    confirmButtonText: '强退',
    cancelButtonText: '取消',
  })
    .then(() => true)
    .catch(() => false)
  if (!confirmed) return

  try {
    const res = await kickOnlineUsers(rows.map((row) => row.sessionId))
    ElMessage.success(res.msg)
    if (rows.length >= users.value.length && query.page > 1) query.page--
  } finally {
    await loadUsers()
  }
}

onMounted(loadUsers)
</script>

<template>
  <div class="online-page">
    <el-card shadow="never" class="search-card">
      <el-form :model="filters" inline @submit.prevent="handleSearch">
        <el-form-item label="登录地址">
          <el-input v-model="filters.ip" placeholder="搜索登录IP" clearable />
        </el-form-item>
        <el-form-item label="登录名称">
          <el-input v-model="filters.username" placeholder="搜索用户名" clearable />
        </el-form-item>
        <el-form-item>
          <el-button type="primary" :icon="Search" native-type="submit">查询</el-button>
          <el-button :icon="Refresh" @click="handleReset">重置</el-button>
        </el-form-item>
      </el-form>
    </el-card>

    <el-card shadow="never" class="table-card">
      <div v-if="can('forceLogout')" class="toolbar">
        <el-button type="danger" plain :icon="SwitchButton" :disabled="!selected.length" @click="handleKick(selected)">
          强退
        </el-button>
      </div>

      <el-table
        v-loading="loading"
        :data="users"
        row-key="sessionId"
        @selection-change="(rows: OnlineUser[]) => (selected = rows)"
      >
        <el-table-column
          v-if="can('forceLogout')"
          type="selection"
          width="45"
          :selectable="(row: OnlineUser) => !row.current"
        />
        <el-table-column type="index" label="序号" width="60" :index="rowIndex" />
        <el-table-column prop="sessionId" label="会话编号" min-width="140" show-overflow-tooltip />
        <el-table-column prop="username" label="登录名称" min-width="110" show-overflow-tooltip />
        <el-table-column label="部门名称" min-width="110" show-overflow-tooltip>
          <template #default="{ row }">{{ row.deptNames.join('、') || '—' }}</template>
        </el-table-column>
        <el-table-column prop="ip" label="主机" width="140" />
        <el-table-column label="登录地点" min-width="130" show-overflow-tooltip>
          <template #default="{ row }">{{ row.location || '—' }}</template>
        </el-table-column>
        <el-table-column label="浏览器" min-width="110" show-overflow-tooltip>
          <template #default="{ row }">{{ row.browser || '—' }}</template>
        </el-table-column>
        <el-table-column label="操作系统" min-width="120" show-overflow-tooltip>
          <template #default="{ row }">{{ row.os || '—' }}</template>
        </el-table-column>
        <el-table-column label="会话状态" width="100">
          <template #default="{ row }">
            <el-tag :type="row.current ? 'primary' : 'success'" disable-transitions>
              {{ row.current ? '当前' : '在线' }}
            </el-tag>
          </template>
        </el-table-column>
        <el-table-column label="登录时间" width="170">
          <template #default="{ row }">{{ formatDateTime(row.loginAt) }}</template>
        </el-table-column>
        <el-table-column label="最后访问时间" width="170">
          <template #default="{ row }">{{ formatDateTime(row.lastAccessAt) }}</template>
        </el-table-column>
        <el-table-column v-if="can('forceLogout')" label="操作" width="90" fixed="right">
          <template #default="{ row }">
            <el-button v-if="!row.current" type="danger" link :icon="SwitchButton" @click="handleKick([row])">
              强退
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
  </div>
</template>

<style scoped>
.online-page {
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
  margin-bottom: 12px;
}

.pagination {
  display: flex;
  justify-content: flex-end;
  margin-top: 16px;
}
</style>
