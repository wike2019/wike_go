<script setup lang="ts">
import { onMounted, reactive, ref, useTemplateRef } from 'vue'
import { Document, Refresh, Search } from '@element-plus/icons-vue'
import { getOperationLogPage } from '@/api/operationLog'
import { API_METHODS, methodMeta } from '@/types/api'
import { formatDateTime, operatorName, type OperationLog, type OperationLogQuery } from '@/types/operationLog'
import OperationLogDrawer from './components/OperationLogDrawer.vue'

type Filters = Pick<OperationLogQuery, 'operator' | 'method' | 'path' | 'status'>

const drawerRef = useTemplateRef('drawerRef')
const loading = ref(false)
const logs = ref<OperationLog[]>([])
const total = ref(0)
const filters = reactive<Filters>({})
const timeRange = ref<[string, string] | null>(null)
const query = reactive<OperationLogQuery>({ page: 1, count: 10 })

async function loadLogs() {
  loading.value = true
  try {
    const res = await getOperationLogPage(query)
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
  Object.assign(filters, { operator: '', method: '', path: '', status: undefined })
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
  <div class="operation-log-page">
    <el-card shadow="never" class="search-card">
      <el-form :model="filters" inline @submit.prevent="handleSearch">
        <el-form-item label="操作人">
          <el-input v-model="filters.operator" placeholder="用户名或昵称" clearable />
        </el-form-item>
        <el-form-item label="请求方法">
          <el-select v-model="filters.method" placeholder="请选择" clearable class="select">
            <el-option
              v-for="m in API_METHODS.filter((m) => m.value !== 'GET')"
              :key="m.value"
              :label="`${m.value} / ${m.label}`"
              :value="m.value"
            />
          </el-select>
        </el-form-item>
        <el-form-item label="请求路径">
          <el-input v-model="filters.path" placeholder="请求路径" clearable />
        </el-form-item>
        <el-form-item label="状态码">
          <el-input-number v-model="filters.status" :controls="false" :min="0" placeholder="如 200" class="status" />
        </el-form-item>
        <el-form-item label="操作时间">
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
        <el-table-column label="操作人" min-width="150" show-overflow-tooltip>
          <template #default="{ row }">{{ operatorName(row) }}</template>
        </el-table-column>
        <el-table-column label="操作时间" width="170">
          <template #default="{ row }">{{ formatDateTime(row.createdAt) }}</template>
        </el-table-column>
        <el-table-column label="状态码" width="90">
          <template #default="{ row }">
            <el-tooltip :content="row.errorMsg" :disabled="!row.errorMsg" placement="top">
              <el-tag :type="row.status === 200 ? 'success' : 'danger'" disable-transitions>{{ row.status }}</el-tag>
            </el-tooltip>
          </template>
        </el-table-column>
        <el-table-column prop="ip" label="请求IP" width="140" />
        <el-table-column label="请求方法" width="110">
          <template #default="{ row }">
            <el-tag :type="methodMeta(row.method).tag" disable-transitions>{{ row.method }}</el-tag>
          </template>
        </el-table-column>
        <el-table-column prop="path" label="请求路径" min-width="220" show-overflow-tooltip />
        <el-table-column label="操作说明" min-width="180" show-overflow-tooltip>
          <template #default="{ row }">{{ row.apiDesc ? `${row.apiGroup} / ${row.apiDesc}` : '-' }}</template>
        </el-table-column>
        <el-table-column label="耗时" width="90">
          <template #default="{ row }">{{ row.latency }} ms</template>
        </el-table-column>
        <el-table-column label="操作" width="90" fixed="right">
          <template #default="{ row }">
            <el-button type="primary" link :icon="Document" @click="drawerRef?.open(row)">详情</el-button>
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
          @current-change="loadLogs"
          @size-change="handleSizeChange"
        />
      </div>
    </el-card>

    <OperationLogDrawer ref="drawerRef" />
  </div>
</template>

<style scoped>
.operation-log-page {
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

.status {
  width: 120px;
}

.pagination {
  display: flex;
  justify-content: flex-end;
  margin-top: 16px;
}
</style>
