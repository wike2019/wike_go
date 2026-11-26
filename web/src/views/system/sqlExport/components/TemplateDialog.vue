<script setup lang="ts">
import { computed, onBeforeUnmount, ref, useTemplateRef, watch } from 'vue'
import { ElMessage, type FormRules } from 'element-plus'
import { Delete, Plus, Refresh } from '@element-plus/icons-vue'
import { getDictionaries } from '@/api/dictionary'
import { createSqlTemplate, detectSqlColumns, updateSqlTemplate } from '@/api/sqlTemplate'
import type { Dictionary } from '@/types/dictionary'
import { createEmptySqlTemplateForm, sqlParamTypeOptions, type SqlTemplate, type SqlTemplateForm } from '@/types/sqlTemplate'
import { extractPlaceholders, mergeColumns, syncParams } from '@/utils/sqlTemplate'

const emit = defineEmits<{ saved: [] }>()

const formRef = useTemplateRef('formRef')
const visible = ref(false)
const submitting = ref(false)
const form = ref<SqlTemplateForm>(createEmptySqlTemplateForm())
const dictionaries = ref<Dictionary[]>([])

const isEdit = computed(() => form.value.id !== undefined)

const rules: FormRules<SqlTemplateForm> = {
  name: [
    { required: true, whitespace: true, message: '请输入模板名称', trigger: 'blur' },
    { max: 64, message: '模板名称不能超过64个字符', trigger: 'blur' },
  ],
  sql: [{ required: true, whitespace: true, message: '请输入 SQL', trigger: 'blur' }],
  remark: [{ max: 255, message: '备注不能超过255个字符', trigger: 'blur' }],
}

let syncTimer: ReturnType<typeof setTimeout> | undefined

function syncNow() {
  clearTimeout(syncTimer)
  form.value.params = syncParams(form.value.params, extractPlaceholders(form.value.sql))
}

watch(
  () => form.value.sql,
  () => {
    clearTimeout(syncTimer)
    syncTimer = setTimeout(syncNow, 300)
  },
)

onBeforeUnmount(() => clearTimeout(syncTimer))

const detecting = ref(false)
/** 最近一次识别字段时的 SQL，SQL 未变化时失焦不再重复识别 */
let detectedSql = ''
let detectSeq = 0

async function detectColumns() {
  syncNow()
  const sql = form.value.sql.trim()
  if (!sql) return
  const seq = ++detectSeq
  detectedSql = sql
  detecting.value = true
  try {
    const fields = await detectSqlColumns(sql, form.value.params)
    if (seq === detectSeq) form.value.columns = mergeColumns(form.value.columns, fields)
  } catch {
    if (seq === detectSeq) detectedSql = ''
  } finally {
    if (seq === detectSeq) detecting.value = false
  }
}

function handleSqlBlur() {
  if (form.value.sql.trim() && form.value.sql.trim() !== detectedSql) detectColumns()
}

async function loadDictionaries() {
  try {
    dictionaries.value = await getDictionaries()
  } catch {
    dictionaries.value = []
  }
}

function open(tpl?: SqlTemplate) {
  form.value = tpl
    ? {
        id: tpl.id,
        name: tpl.name,
        sql: tpl.sql,
        remark: tpl.remark,
        params: tpl.params.map((p) => ({ ...p })),
        columns: tpl.columns.map((c) => ({ ...c })),
      }
    : createEmptySqlTemplateForm()
  detectSeq++
  detecting.value = false
  detectedSql = form.value.sql.trim()
  visible.value = true
  formRef.value?.clearValidate()
  loadDictionaries()
}

async function handleSubmit() {
  const valid = await formRef.value?.validate().catch(() => false)
  if (!valid) return
  syncNow()
  const missingDict = form.value.params.find((p) => p.type === 'select' && !p.dictType)
  if (missingDict) {
    ElMessage.warning(`请为参数「${missingDict.label || missingDict.name}」选择字典`)
    return
  }
  form.value.columns = form.value.columns.filter((c) => c.field.trim() || c.title.trim())
  const incomplete = form.value.columns.find((c) => !c.field.trim() || !c.title.trim())
  if (incomplete) {
    ElMessage.warning(incomplete.field.trim() ? `请填写字段「${incomplete.field}」的列名` : `请填写列名「${incomplete.title}」对应的字段名`)
    return
  }

  submitting.value = true
  try {
    const { id, ...data } = form.value
    data.params = data.params.map((p) => (p.type === 'select' ? p : { ...p, dictType: undefined }))
    if (id !== undefined) {
      await updateSqlTemplate(id, data)
    } else {
      await createSqlTemplate(data)
    }
    ElMessage.success(isEdit.value ? '编辑成功' : '新增成功')
    visible.value = false
    emit('saved')
  } finally {
    submitting.value = false
  }
}

defineExpose({ open })
</script>

<template>
  <el-dialog v-model="visible" :title="isEdit ? '编辑模板' : '新增模板'" width="860px" destroy-on-close>
    <el-form ref="formRef" :model="form" :rules="rules" label-width="80px">
      <el-form-item label="模板名称" prop="name">
        <el-input v-model="form.name" maxlength="64" placeholder="如：订单明细导出，也用作导出文件名" />
      </el-form-item>
      <el-form-item label="SQL" prop="sql">
        <el-input
          v-model="form.sql"
          type="textarea"
          class="sql-input"
          :autosize="{ minRows: 8, maxRows: 18 }"
          placeholder="SELECT id, no, amount FROM orders WHERE created_at >= {{start}} AND status = {{status}}"
          @blur="handleSqlBlur"
        />
        <div class="tip">
          只支持一条 SELECT / WITH 查询，在业务库只读执行。用 <code v-pre>{{参数名}}</code> 表示参数（字母开头，可含数字和下划线），
          不要加引号；多个值用 <code v-pre>IN ({{ids}})</code>。参数会根据 SQL 自动增删。
        </div>
      </el-form-item>
      <el-form-item label="参数">
        <el-table v-if="form.params.length" :data="form.params" row-key="name" size="small" class="param-table">
          <el-table-column prop="name" label="参数名" width="140" show-overflow-tooltip />
          <el-table-column label="显示名称" min-width="160">
            <template #default="{ row }">
              <el-input v-model="row.label" maxlength="32" :placeholder="row.name" />
            </template>
          </el-table-column>
          <el-table-column label="类型" width="130">
            <template #default="{ row }">
              <el-select v-model="row.type">
                <el-option v-for="opt in sqlParamTypeOptions" :key="opt.value" :label="opt.label" :value="opt.value" />
              </el-select>
            </template>
          </el-table-column>
          <el-table-column label="字典" min-width="200">
            <template #default="{ row }">
              <el-select
                v-if="row.type === 'select'"
                v-model="row.dictType"
                filterable
                allow-create
                default-first-option
                placeholder="选择字典"
              >
                <el-option
                  v-for="dict in dictionaries"
                  :key="dict.id"
                  :label="`${dict.name}（${dict.type}）`"
                  :value="dict.type"
                />
              </el-select>
              <span v-else class="muted">—</span>
            </template>
          </el-table-column>
        </el-table>
        <span v-else class="muted">SQL 中没有参数</span>
      </el-form-item>
      <el-form-item label="Excel列名">
        <el-table v-if="form.columns.length" v-loading="detecting" :data="form.columns" size="small" class="param-table">
          <el-table-column label="字段名" min-width="200">
            <template #default="{ row }">
              <el-input v-model="row.field" maxlength="64" placeholder="查询结果中的字段名或别名" />
            </template>
          </el-table-column>
          <el-table-column label="Excel 列名" min-width="200">
            <template #default="{ row }">
              <el-input v-model="row.title" maxlength="64" placeholder="导出时显示的列名" />
            </template>
          </el-table-column>
          <el-table-column label="操作" width="70" align="center">
            <template #default="{ $index }">
              <el-button type="danger" link :icon="Delete" title="删除" @click="form.columns.splice($index, 1)" />
            </template>
          </el-table-column>
        </el-table>
        <div class="column-actions">
          <el-button :icon="Refresh" size="small" :loading="detecting" @click="detectColumns">从 SQL 识别字段</el-button>
          <el-button :icon="Plus" size="small" @click="form.columns.push({ field: '', title: '' })">添加列名</el-button>
          <span class="tip">SQL 输入框失焦时自动识别，列名默认为字段名，可直接修改；未配置的字段导出时使用原字段名</span>
        </div>
      </el-form-item>
      <el-form-item label="备注" prop="remark">
        <el-input v-model="form.remark" type="textarea" :rows="2" maxlength="255" show-word-limit />
      </el-form-item>
    </el-form>
    <template #footer>
      <el-button @click="visible = false">取 消</el-button>
      <el-button type="primary" :loading="submitting" @click="handleSubmit">确 定</el-button>
    </template>
  </el-dialog>
</template>

<style scoped>
.sql-input :deep(textarea) {
  font-family: ui-monospace, SFMono-Regular, Menlo, Consolas, monospace;
}

.tip {
  font-size: 12px;
  line-height: 1.6;
  margin-top: 4px;
  color: var(--el-text-color-secondary);
}

.param-table {
  width: 100%;
}

.column-actions {
  display: flex;
  align-items: center;
  gap: 12px;
  width: 100%;
  margin-top: 8px;
}

.column-actions .tip {
  margin-top: 0;
}

.muted {
  color: var(--el-text-color-secondary);
}
</style>
