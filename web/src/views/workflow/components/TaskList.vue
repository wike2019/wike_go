<script setup lang="ts">
import { onMounted, ref, useTemplateRef } from 'vue'
import { useRoute } from 'vue-router'
import { ElMessage, ElMessageBox } from 'element-plus'
import { Refresh, Search, Select } from '@element-plus/icons-vue'
import { batchApprove, getDoneTasks, getTodoTasks, type WfListQuery } from '@/api/workflow'
import { useWorkflowStore } from '@/stores/workflow'
import { formatDateTime } from '@/types/operationLog'
import { INSTANCE_STATUS, TASK_STATUS, type TaskRow } from '@/types/workflow'
import { formatDuration } from '@/utils/workflow'
import InstanceDrawer from './InstanceDrawer.vue'

const props = defineProps<{ done?: boolean; canBatch?: boolean }>()

const route = useRoute()
const workflow = useWorkflowStore()
const drawerRef = useTemplateRef('drawerRef')
const list = ref<TaskRow[]>([])
const total = ref(0)
const loading = ref(false)
const batching = ref(false)
const selection = ref<TaskRow[]>([])
const query = ref<WfListQuery>({ page: 1, count: 20 })

async function load() {
  loading.value = true
  try {
    const res = await (props.done ? getDoneTasks : getTodoTasks)(query.value)
    list.value = res.data ?? []
    total.value = res.page?.sumCount ?? 0
    if (!props.done) workflow.refreshTodo()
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

async function batch() {
  const rows = selection.value
  if (!rows.length) return
  const comment = await ElMessageBox.prompt(`将同意选中的 ${rows.length} 条待办。`, '批量通过', {
    inputPlaceholder: '审批意见（可选）',
    inputValue: '同意',
    confirmButtonText: '全部同意',
    inputValidator: (v) => (v ?? '').length <= 500 || '不能超过500个字符',
  }).then((r) => r.value ?? '', () => undefined)
  if (comment === undefined) return
  batching.value = true
  try {
    const res = await batchApprove(rows.map((r) => r.id), comment)
    const failed = res.filter((r) => !r.ok)
    if (!failed.length) ElMessage.success(`已通过 ${res.length} 条`)
    else ElMessage.warning(`通过 ${res.length - failed.length} 条，失败 ${failed.length} 条：${failed[0]?.msg ?? ''}`)
  } finally {
    batching.value = false
    load()
  }
}

onMounted(() => {
  load()
  const id = Number(route.query.id)
  if (id) drawerRef.value?.open(id)
})
</script>

<template>
  <el-card shadow="never" class="page">
    <el-form inline class="filter" @submit.prevent="search">
      <el-form-item>
        <el-input v-model="query.keyword" placeholder="标题、流程或节点名称" clearable style="width: 220px" />
      </el-form-item>
      <el-form-item v-if="done">
        <el-select v-model="query.status" placeholder="我的处理" clearable style="width: 120px">
          <el-option v-for="k in ['approved', 'rejected', 'returned', 'transferred'] as const" :key="k" :value="k" :label="TASK_STATUS[k].label" />
        </el-select>
      </el-form-item>
      <el-form-item>
        <el-button type="primary" :icon="Search" native-type="submit">查询</el-button>
        <el-button :icon="Refresh" @click="reset">重置</el-button>
      </el-form-item>
      <el-form-item v-if="!done && canBatch">
        <el-button type="success" plain :icon="Select" :disabled="!selection.length" :loading="batching" @click="batch">
          批量通过{{ selection.length ? `（${selection.length}）` : '' }}
        </el-button>
      </el-form-item>
    </el-form>

    <el-table
      v-loading="loading"
      :data="list"
      row-key="id"
      @selection-change="(rows: TaskRow[]) => (selection = rows)"
      @row-dblclick="(row: TaskRow) => drawerRef?.open(row.instanceId, row.id)"
    >
      <el-table-column v-if="!done && canBatch" type="selection" width="44" />
      <el-table-column label="标题" min-width="220">
        <template #default="{ row }">
          <el-link type="primary" underline="never" @click="drawerRef?.open(row.instanceId, row.id)">{{ row.title }}</el-link>
          <div class="sub">{{ row.name }} · 编号 {{ row.instanceId }}</div>
        </template>
      </el-table-column>
      <el-table-column label="发起人" prop="initiator" width="120" />
      <el-table-column label="审批节点" width="140">
        <template #default="{ row }">
          {{ row.nodeName }}
          <el-tag v-if="row.overdue" size="small" type="danger" disable-transitions class="gap">超时</el-tag>
        </template>
      </el-table-column>
      <template v-if="done">
        <el-table-column label="我的处理" width="100">
          <template #default="{ row }">
            <el-tag :type="TASK_STATUS[row.status as TaskRow['status']].type" size="small" disable-transitions>{{ TASK_STATUS[row.status as TaskRow['status']].label }}</el-tag>
          </template>
        </el-table-column>
        <el-table-column label="申请状态" width="110">
          <template #default="{ row }">
            <el-tag :type="INSTANCE_STATUS[row.instanceStatus as TaskRow['instanceStatus']].type" size="small" effect="plain" disable-transitions>
              {{ INSTANCE_STATUS[row.instanceStatus as TaskRow['instanceStatus']].label }}
            </el-tag>
          </template>
        </el-table-column>
        <el-table-column label="处理时间" width="170">
          <template #default="{ row }">{{ row.handledAt ? formatDateTime(row.handledAt) : '-' }}</template>
        </el-table-column>
      </template>
      <template v-else>
        <el-table-column label="到达时间" width="170">
          <template #default="{ row }">{{ formatDateTime(row.createdAt) }}</template>
        </el-table-column>
        <el-table-column label="已等待" width="110">
          <template #default="{ row }">{{ formatDuration(row.createdAt) }}</template>
        </el-table-column>
      </template>
      <el-table-column label="操作" width="90" fixed="right">
        <template #default="{ row }">
          <el-button link type="primary" @click="drawerRef?.open(row.instanceId, row.id)">{{ done ? '详情' : '处理' }}</el-button>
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
    <InstanceDrawer ref="drawerRef" @changed="load" />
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

.gap {
  margin-left: 4px;
}

.pagination {
  margin-top: 12px;
  justify-content: flex-end;
}
</style>
