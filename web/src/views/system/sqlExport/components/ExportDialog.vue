<script setup lang="ts">
import { computed, ref, useTemplateRef } from 'vue'
import { ElMessage, type FormItemRule } from 'element-plus'
import { exportSqlTemplate, previewSqlTemplate } from '@/api/sqlTemplate'
import type { DictionaryDetail } from '@/types/dictionary'
import type { SqlParam, SqlParamValue, SqlPreview, SqlTemplate } from '@/types/sqlTemplate'
import { getDictionary } from '@/utils/dictionary'
import { saveBlob } from '@/utils/request'

const formRef = useTemplateRef('formRef')
const visible = ref(false)
const template = ref<SqlTemplate>()
const values = ref<Record<string, SqlParamValue>>({})
const options = ref<Record<string, DictionaryDetail[]>>({})
const previewing = ref(false)
const exporting = ref(false)
const preview = ref<SqlPreview>()

const params = computed<SqlParam[]>(() => [...(template.value?.params ?? [])].sort((a, b) => a.sort - b.sort))

const rules = computed(() => {
  const result: Record<string, FormItemRule[]> = {}
  for (const p of params.value) {
    const rule: FormItemRule[] = [
      p.type === 'list'
        ? { required: true, type: 'array', message: `请填写${p.label}`, trigger: 'change' }
        : { required: true, whitespace: true, message: `请填写${p.label}`, trigger: p.type === 'string' || p.type === 'number' ? 'blur' : 'change' },
    ]
    if (p.type === 'number') rule.push({ pattern: /^-?\d+(\.\d+)?$/, message: `${p.label}必须是数字`, trigger: 'blur' })
    result[p.name] = rule
  }
  return result
})

function open(tpl: SqlTemplate) {
  template.value = tpl
  preview.value = undefined
  values.value = Object.fromEntries(tpl.params.map((p) => [p.name, p.type === 'list' ? [] : '']))
  options.value = {}
  visible.value = true
  formRef.value?.clearValidate()
  for (const p of tpl.params) {
    if (p.type !== 'select' || !p.dictType) continue
    getDictionary(p.dictType)
      .then((items) => {
        if (template.value?.id === tpl.id) options.value[p.name] = items
      })
      .catch(() => {})
  }
}

async function validate() {
  if (!formRef.value) return true
  return formRef.value.validate().catch(() => false)
}

async function handlePreview() {
  if (!template.value || !(await validate())) return
  previewing.value = true
  try {
    preview.value = await previewSqlTemplate(template.value.id, values.value)
  } finally {
    previewing.value = false
  }
}

async function handleExport() {
  if (!template.value || !(await validate())) return
  const tpl = template.value
  exporting.value = true
  try {
    const { blob, filename } = await exportSqlTemplate(tpl.id, values.value)
    saveBlob(blob, filename || `${tpl.name}.xlsx`)
    ElMessage.success('导出成功')
  } finally {
    exporting.value = false
  }
}

function formatCell(value: unknown) {
  return value === null || value === undefined ? '' : String(value)
}

defineExpose({ open })
</script>

<template>
  <el-dialog v-model="visible" :title="`导出：${template?.name ?? ''}`" width="900px" destroy-on-close>
    <el-form v-if="params.length" ref="formRef" :model="values" :rules="rules" label-width="110px" class="param-form">
      <el-form-item v-for="p in params" :key="p.name" :label="p.label" :prop="p.name">
        <el-input v-if="p.type === 'string'" v-model="values[p.name] as string" clearable />
        <el-input v-else-if="p.type === 'number'" v-model.trim="values[p.name] as string" placeholder="数字" clearable />
        <el-date-picker
          v-else-if="p.type === 'date'"
          v-model="values[p.name] as string"
          type="date"
          value-format="YYYY-MM-DD"
          placeholder="选择日期"
        />
        <el-date-picker
          v-else-if="p.type === 'datetime'"
          v-model="values[p.name] as string"
          type="datetime"
          value-format="YYYY-MM-DD HH:mm:ss"
          placeholder="选择时间"
        />
        <el-select v-else-if="p.type === 'select'" v-model="values[p.name] as string" filterable placeholder="请选择">
          <el-option v-for="item in options[p.name] ?? []" :key="item.value" :label="item.label" :value="item.value" />
        </el-select>
        <el-select
          v-else-if="p.type === 'list'"
          v-model="values[p.name] as string[]"
          multiple
          filterable
          allow-create
          default-first-option
          :reserve-keyword="false"
          placeholder="输入后回车添加，可添加多个"
        />
      </el-form-item>
    </el-form>
    <div v-else class="muted">该模板没有参数，可直接导出</div>

    <template v-if="preview">
      <div class="preview-title">预览（最多显示前 50 行）</div>
      <el-table :data="preview.rows" border size="small" max-height="360" empty-text="查询结果为空">
        <el-table-column
          v-for="(col, i) in preview.columns"
          :key="i"
          :label="col"
          min-width="120"
          show-overflow-tooltip
        >
          <template #default="{ row }">{{ formatCell(row[i]) }}</template>
        </el-table-column>
      </el-table>
    </template>

    <template #footer>
      <el-button @click="visible = false">取 消</el-button>
      <el-button :loading="previewing" @click="handlePreview">预 览</el-button>
      <el-button type="primary" :loading="exporting" @click="handleExport">导 出</el-button>
    </template>
  </el-dialog>
</template>

<style scoped>
.param-form :deep(.el-select),
.param-form :deep(.el-date-editor) {
  width: 100%;
}

.preview-title {
  margin: 8px 0;
  font-weight: 600;
}

.muted {
  color: var(--el-text-color-secondary);
}
</style>
