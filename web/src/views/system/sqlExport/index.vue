<script setup lang="ts">
import { onMounted, ref, useTemplateRef } from 'vue'
import { ElMessage, ElMessageBox } from 'element-plus'
import { Delete, Download, Edit, Plus, Refresh, Search } from '@element-plus/icons-vue'
import { deleteSqlTemplate, getSqlTemplates } from '@/api/sqlTemplate'
import { useButtonAuth } from '@/composables/useButtonAuth'
import { formatDateTime } from '@/types/operationLog'
import type { SqlTemplate } from '@/types/sqlTemplate'
import ExportDialog from './components/ExportDialog.vue'
import TemplateDialog from './components/TemplateDialog.vue'

const can = useButtonAuth()
const templateDialogRef = useTemplateRef('templateDialogRef')
const exportDialogRef = useTemplateRef('exportDialogRef')

const loading = ref(false)
const keyword = ref('')
const templates = ref<SqlTemplate[]>([])

async function loadTemplates() {
  loading.value = true
  try {
    templates.value = await getSqlTemplates(keyword.value.trim() || undefined)
  } finally {
    loading.value = false
  }
}

function handleReset() {
  keyword.value = ''
  loadTemplates()
}

async function handleDelete(tpl: SqlTemplate) {
  const confirmed = await ElMessageBox.confirm(`确定要删除模板「${tpl.name}」吗？`, '提示', {
    type: 'warning',
    confirmButtonText: '删除',
    cancelButtonText: '取消',
  })
    .then(() => true)
    .catch(() => false)
  if (!confirmed) return
  await deleteSqlTemplate(tpl.id)
  ElMessage.success('删除成功')
  await loadTemplates()
}

onMounted(loadTemplates)
</script>

<template>
  <div class="sql-export-page">
    <el-card shadow="never" class="search-card">
      <el-form inline @submit.prevent="loadTemplates">
        <el-form-item label="模板">
          <el-input v-model="keyword" placeholder="搜索模板名称或备注" clearable />
        </el-form-item>
        <el-form-item>
          <el-button type="primary" :icon="Search" native-type="submit">查询</el-button>
          <el-button :icon="Refresh" @click="handleReset">重置</el-button>
        </el-form-item>
      </el-form>
    </el-card>

    <el-card shadow="never" class="table-card">
      <div v-if="can('add')" class="toolbar">
        <el-button type="primary" :icon="Plus" @click="templateDialogRef?.open()">新增模板</el-button>
      </div>
      <el-table v-loading="loading" :data="templates" row-key="id">
        <el-table-column prop="id" label="ID" width="70" />
        <el-table-column prop="name" label="模板名称" min-width="160" show-overflow-tooltip />
        <el-table-column label="参数" min-width="220">
          <template #default="{ row }">
            <el-tag v-for="p in row.params" :key="p.name" class="param-tag" type="info" disable-transitions>
              {{ p.label }}
            </el-tag>
            <span v-if="!row.params.length">—</span>
          </template>
        </el-table-column>
        <el-table-column prop="remark" label="备注" min-width="200" show-overflow-tooltip />
        <el-table-column label="更新时间" width="170">
          <template #default="{ row }">{{ formatDateTime(row.updatedAt) }}</template>
        </el-table-column>
        <el-table-column label="操作" width="230" fixed="right">
          <template #default="{ row }">
            <el-button v-if="can('export')" type="success" link :icon="Download" @click="exportDialogRef?.open(row)">
              导出
            </el-button>
            <el-button v-if="can('edit')" type="primary" link :icon="Edit" @click="templateDialogRef?.open(row)">
              编辑
            </el-button>
            <el-button v-if="can('delete')" type="danger" link :icon="Delete" @click="handleDelete(row)">
              删除
            </el-button>
          </template>
        </el-table-column>
      </el-table>
    </el-card>

    <TemplateDialog ref="templateDialogRef" @saved="loadTemplates" />
    <ExportDialog ref="exportDialogRef" />
  </div>
</template>

<style scoped>
.sql-export-page {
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

.param-tag {
  margin: 2px 6px 2px 0;
}
</style>
