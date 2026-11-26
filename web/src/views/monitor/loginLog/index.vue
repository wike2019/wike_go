<script setup lang="ts">
import { onMounted, reactive, ref } from 'vue'
import { Refresh, Search } from '@element-plus/icons-vue'
import { getLoginLogPage } from '@/api/loginLog'
import type { LoginLog, LoginLogQuery } from '@/types/loginLog'
import { formatDateTime } from '@/types/operationLog'

type Filters = Pick<LoginLogQuery, 'username' | 'success'>

const loading = ref(false)
const logs = ref<LoginLog[]>([])
const total = ref(0)
const filters = reactive<Filters>({})
const timeRange = ref<[string, string] | null>(null)
const query = reactive<LoginLogQuery>({ page: 1, count: 10 })

async function loadLogs() {
  loading.value = true
  try {
    const res = await getLoginLogPage(query)
    logs.value = res.data
    total.value = res.page.sumCount
  } finally {
    loading.value = false
  }
}

function handleSearch() {
  const [startTime, endTime] = timeRange.value ?? []
  Object.assign(query, filters, { startTime, endTime, page: 1 })
  loadLogs()
}

function handleReset() {
  Object.assign(filters, { username: '', success: undefined })
  timeRange.value = null
  handleSearch()
}

function handleSizeChange() {
  query.page = 1
  loadLogs()
}

onMounted(loadLogs)
</script>

<template>
  <div class="login-log-page">
    <el-card shadow="never" class="search-card">
      <el-form :model="filters" inline @submit.prevent="handleSearch">
        <el-form-item label="用户名">
          <el-input v-model="filters.username" placeholder="搜索用户名" clearable />
        </el-form-item>
        <el-form-item label="状态">
          <el-select v-model="filters.success" placeholder="请选择" clearable class="select">
            <el-option label="成功" :value="true" />
            <el-option label="失败" :value="false" />
          </el-select>
        </el-form-item>
        <el-form-item label="登录时间">
          <el-date-picker
            v-model="timeRange"
            type="datetimerange"
            value-format="YYYY-MM-DD HH:mm:ss"
            start-placeholder="开始时间"
            end-placeholder="结束时间"
            :default-time="[new Date(2000, 0, 1, 0, 0, 0), new Date(2000, 0, 1, 23, 59, 59)]"
          />
        </el-form-item>
        <el-form-item>
          <el-button type="primary" :icon="Search" native-type="submit">查询</el-button>
          <el-button :icon="Refresh" @click="handleReset">重置</el-button>
        </el-form-item>
      </el-form>
    </el-card>

    <el-card shadow="never" class="table-card">
      <el-table v-loading="loading" :data="logs" row-key="id">
        <el-table-column prop="id" label="ID" width="80" />
        <el-table-column prop="username" label="用户名" min-width="120" show-overflow-tooltip />
        <el-table-column prop="ip" label="登录IP" width="140" />
        <el-table-column label="状态" width="90">
          <template #default="{ row }">
            <el-tag :type="row.success ? 'success' : 'danger'" disable-transitions>
              {{ row.success ? '成功' : '失败' }}
            </el-tag>
          </template>
        </el-table-column>
        <el-table-column prop="message" label="详情" min-width="160" show-overflow-tooltip />
        <el-table-column prop="userAgent" label="浏览器/设备" min-width="300" show-overflow-tooltip />
        <el-table-column label="登录时间" width="170">
          <template #default="{ row }">{{ formatDateTime(row.createdAt) }}</template>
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
          @current-change="loadLogs"
          @size-change="handleSizeChange"
        />
      </div>
    </el-card>
  </div>
</template>

<style scoped>
.login-log-page {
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

.select {
  width: 160px;
}

.pagination {
  display: flex;
  justify-content: flex-end;
  margin-top: 16px;
}
</style>
