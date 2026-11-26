<script setup lang="ts">
import { onMounted, reactive, ref, useTemplateRef } from 'vue'
import { Refresh, Search, User } from '@element-plus/icons-vue'
import { getApiGroups, getApiPage } from '@/api/sysApi'
import { useButtonAuth } from '@/composables/useButtonAuth'
import { API_METHODS, methodMeta, type Api, type ApiOrderKey, type ApiQuery } from '@/types/api'
import ApiRoleDialog from './components/ApiRoleDialog.vue'

type Filters = Pick<ApiQuery, 'path' | 'description' | 'group' | 'method'>

const can = useButtonAuth()
const roleDialogRef = useTemplateRef('roleDialogRef')
const loading = ref(false)
const apis = ref<Api[]>([])
const groups = ref<string[]>([])
const total = ref(0)
const filters = reactive<Filters>({})
const query = reactive<ApiQuery>({ page: 1, count: 10 })

async function loadApis() {
  loading.value = true
  try {
    const res = await getApiPage(query)
    apis.value = res.data
    total.value = res.page.sumCount
  } finally {
    loading.value = false
  }
}

function handleSearch() {
  Object.assign(query, filters, { page: 1 })
  loadApis()
}

function handleReset() {
  Object.assign(filters, { path: '', description: '', group: '', method: '' })
  handleSearch()
}

function handleSortChange({ prop, order }: { prop: ApiOrderKey; order: 'ascending' | 'descending' | null }) {
  query.orderKey = order ? prop : undefined
  query.desc = order === 'descending'
  loadApis()
}

function handleSizeChange() {
  query.page = 1
  loadApis()
}

onMounted(async () => {
  loadApis()
  groups.value = await getApiGroups()
})
</script>

<template>
  <div class="api-page">
    <el-card shadow="never" class="search-card">
      <el-form :model="filters" inline @submit.prevent="handleSearch">
        <el-form-item label="路径">
          <el-input v-model="filters.path" placeholder="路径" clearable />
        </el-form-item>
        <el-form-item label="简介">
          <el-input v-model="filters.description" placeholder="简介" clearable />
        </el-form-item>
        <el-form-item label="API分组">
          <el-select v-model="filters.group" placeholder="请选择" clearable filterable class="select">
            <el-option v-for="g in groups" :key="g" :label="g" :value="g" />
          </el-select>
        </el-form-item>
        <el-form-item label="请求">
          <el-select v-model="filters.method" placeholder="请选择" clearable class="select">
            <el-option
              v-for="m in API_METHODS"
              :key="m.value"
              :label="`${m.value} / ${m.label}`"
              :value="m.value"
            />
          </el-select>
        </el-form-item>
        <el-form-item>
          <el-button type="primary" :icon="Search" native-type="submit">查询</el-button>
          <el-button :icon="Refresh" @click="handleReset">重置</el-button>
        </el-form-item>
      </el-form>
    </el-card>

    <el-card shadow="never" class="table-card">
      <el-alert
        title="API 由后端注册路由时自动同步：分组取自控制器的 GroupName()，简介取自注册路由时填写的说明。如需修改请改代码后重启服务。"
        type="info"
        show-icon
        :closable="false"
        class="mb-16"
      />

      <el-table v-loading="loading" :data="apis" row-key="id" @sort-change="handleSortChange">
        <el-table-column prop="id" label="ID" width="90" sortable="custom" />
        <el-table-column prop="path" label="API路径" min-width="260" sortable="custom" show-overflow-tooltip />
        <el-table-column prop="group" label="API分组" min-width="140" sortable="custom" />
        <el-table-column prop="description" label="API简介" min-width="200" show-overflow-tooltip />
        <el-table-column prop="method" label="请求" width="150" sortable="custom">
          <template #default="{ row }">
            <el-tag :type="methodMeta(row.method).tag" disable-transitions>
              {{ row.method }} / {{ methodMeta(row.method).label }}
            </el-tag>
          </template>
        </el-table-column>
        <el-table-column label="操作" width="120" fixed="right">
          <template #default="{ row }">
            <el-button
              v-if="can('assignRole')"
              type="primary"
              link
              :icon="User"
              @click="roleDialogRef?.open(row)"
            >
              分配角色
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
          @current-change="loadApis"
          @size-change="handleSizeChange"
        />
      </div>
    </el-card>

    <ApiRoleDialog ref="roleDialogRef" />
  </div>
</template>

<style scoped>
.api-page {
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
  width: 180px;
}

.mb-16 {
  margin-bottom: 16px;
}

.pagination {
  display: flex;
  justify-content: flex-end;
  margin-top: 16px;
}
</style>
