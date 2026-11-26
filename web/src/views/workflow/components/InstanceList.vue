<script setup lang="ts">
import { onMounted, ref, useTemplateRef } from 'vue'
import { useRoute } from 'vue-router'
import { Refresh, Search } from '@element-plus/icons-vue'
import { getDefinitions, getMonitorInstances, getMyInstances, type WfListQuery } from '@/api/workflow'
import { formatDateTime } from '@/types/operationLog'
import { INSTANCE_STATUS, type Instance } from '@/types/workflow'
import { formatDuration } from '@/utils/workflow'
import InstanceDrawer from './InstanceDrawer.vue'

const props = defineProps<{ monitor?: boolean; canForceCancel?: boolean; canRetry?: boolean }>()

const route = useRoute()
const drawerRef = useTemplateRef('drawerRef')
const list = ref<Instance[]>([])
const total = ref(0)
const loading = ref(false)
const query = ref<WfListQuery>({ page: 1, count: 20 })
const definitions = ref<{ id: number; name: string }[]>([])

async function load() {
  loading.value = true
  try {
    const res = await (props.monitor ? getMonitorInstances : getMyInstances)(query.value)
    list.value = res.data ?? []
    total.value = res.page?.sumCount ?? 0
  } finally {
    loading.value = false
  }
}

function search() {
  query.value.page = 1
  load()
}

function reset() {
  query.value = { page: 1, count: query.value.count }
  load()
}

onMounted(() => {
  load()
  if (props.monitor) getDefinitions().then((d) => (definitions.value = d)).catch(() => {})
  const id = Number(route.query.id)
  if (id) drawerRef.value?.open(id)
})
</script>

<template>
  <el-card shadow="never" class="page">
    <el-form inline class="filter" @submit.prevent="search">
      <el-form-item>
        <el-input v-model="query.keyword" placeholder="标题、流程名称或编号" clearable style="width: 220px" />
      </el-form-item>
      <el-form-item v-if="monitor">
        <el-select v-model="query.definitionId" placeholder="流程" clearable filterable style="width: 150px">
          <el-option v-for="d in definitions" :key="d.id" :value="d.id" :label="d.name" />
        </el-select>
      </el-form-item>
      <el-form-item>
        <el-select v-model="query.status" placeholder="状态" clearable style="width: 130px">
          <el-option v-for="(s, key) in INSTANCE_STATUS" :key="key" :value="key" :label="s.label" />
        </el-select>
      </el-form-item>
      <el-form-item>
        <el-button type="primary" :icon="Search" native-type="submit">查询</el-button>
        <el-button :icon="Refresh" @click="reset">重置</el-button>
      </el-form-item>
    </el-form>

    <el-table v-loading="loading" :data="list" row-key="id" @row-dblclick="(row: Instance) => drawerRef?.open(row.id)">
      <el-table-column label="编号" prop="id" width="80" />
      <el-table-column label="标题" min-width="220">
        <template #default="{ row }">
          <el-link type="primary" underline="never" @click="drawerRef?.open(row.id)">{{ row.title }}</el-link>
          <div class="sub">{{ row.name }} · v{{ row.version }}</div>
        </template>
      </el-table-column>
      <el-table-column v-if="monitor" label="发起人" width="140">
        <template #default="{ row }">
          {{ row.initiator || '-' }}
          <div v-if="row.deptName" class="sub">{{ row.deptName }}</div>
        </template>
      </el-table-column>
      <el-table-column label="状态" width="110">
        <template #default="{ row }">
          <el-tooltip :disabled="!row.error" :content="row.error" placement="top">
            <el-tag :type="INSTANCE_STATUS[row.status as Instance['status']].type" size="small" disable-transitions>
              {{ INSTANCE_STATUS[row.status as Instance['status']].label }}
            </el-tag>
          </el-tooltip>
        </template>
      </el-table-column>
      <el-table-column label="当前节点" min-width="140">
        <template #default="{ row }">{{ row.status === 'running' || row.status === 'error' ? row.current || '-' : '-' }}</template>
      </el-table-column>
      <el-table-column label="发起时间" width="170">
        <template #default="{ row }">{{ formatDateTime(row.createdAt) }}</template>
      </el-table-column>
      <el-table-column label="耗时" width="110">
        <template #default="{ row }">{{ formatDuration(row.createdAt, row.finishedAt) }}</template>
      </el-table-column>
      <el-table-column label="操作" width="90" fixed="right">
        <template #default="{ row }">
          <el-button link type="primary" @click="drawerRef?.open(row.id)">详情</el-button>
        </template>
      </el-table-column>
    </el-table>
    <el-pagination
      v-model:current-page="query.page"
      v-model:page-size="query.count"
      class="pagination"
      :total="total"
      :page-sizes="[20, 50, 100]"
      layout="total, sizes, prev, pager, next"
      @current-change="load"
      @size-change="search"
    />
    <InstanceDrawer ref="drawerRef" :monitor="monitor" :can-force-cancel="canForceCancel" :can-retry="canRetry" @changed="load" />
  </el-card>
</template>

<style scoped>
.page {
  border: none;
}

.filter :deep(.el-form-item) {
  margin-bottom: 12px;
}

.sub {
  font-size: 12px;
  color: var(--el-text-color-secondary);
}

.pagination {
  margin-top: 12px;
  justify-content: flex-end;
}
</style>
