<script setup lang="ts">
import { computed, ref } from 'vue'
import { ArrowDown, ArrowUp, Delete, Plus } from '@element-plus/icons-vue'
import { FIELD_TYPES, type FieldType, type FormField, type FormSchema } from '@/types/workflow'
import FormRenderer from './FormRenderer.vue'

const schema = defineModel<FormSchema>({ required: true })

const MAX_FIELDS = 30
const RESERVED = new Set(['form', 'vars', 'initiator', 'true', 'false', 'nil', 'in', 'not', 'and', 'or', 'matches', 'contains',
  'startsWith', 'endsWith', 'let', 'if', 'else'])

const activeKey = ref(schema.value.fields[0]?.key ?? '')
const preview = ref<Record<string, unknown>>({})

const index = computed(() => schema.value.fields.findIndex((f) => f.key === activeKey.value))
const active = computed(() => schema.value.fields[index.value])

function keyError(f: FormField): string {
  if (!/^[A-Za-z][A-Za-z0-9_]{0,31}$/.test(f.key)) return '以字母开头，只能包含字母、数字和下划线，最多32位'
  if (RESERVED.has(f.key)) return '是保留字，请换一个'
  if (schema.value.fields.filter((x) => x.key === f.key).length > 1) return '与其他字段重复'
  return ''
}

const errors = computed(() => schema.value.fields.map((f) => (!f.label.trim() ? '缺少名称' : keyError(f) || optionError(f))))

function optionError(f: FormField) {
  if (f.type === 'select' && !(f.options ?? []).some((o) => o.trim())) return '至少需要一个选项'
  if (f.type === 'number' && f.min !== undefined && f.max !== undefined && f.min > f.max) return '最小值不能大于最大值'
  return ''
}

function addField(type: FieldType) {
  if (schema.value.fields.length >= MAX_FIELDS) return
  let n = schema.value.fields.length + 1
  while (schema.value.fields.some((f) => f.key === `field${n}`)) n++
  const label = FIELD_TYPES.find((t) => t.value === type)!.label
  const field: FormField = { key: `field${n}`, label, type, required: false }
  if (type === 'select') field.options = ['选项1', '选项2']
  schema.value.fields.push(field)
  activeKey.value = field.key
}

function move(i: number, delta: number) {
  const list = schema.value.fields
  const j = i + delta
  if (j < 0 || j >= list.length) return
  ;[list[i], list[j]] = [list[j]!, list[i]!]
}

function removeField(i: number) {
  const [removed] = schema.value.fields.splice(i, 1)
  if (removed?.key === activeKey.value) activeKey.value = schema.value.fields[Math.min(i, schema.value.fields.length - 1)]?.key ?? ''
}

function setKey(value: string) {
  if (!active.value) return
  active.value.key = value.trim()
  activeKey.value = active.value.key
}

function setType(type: FieldType) {
  const f = active.value
  if (!f) return
  f.type = type
  if (type === 'select' && !f.options?.length) f.options = ['选项1', '选项2']
  if (type !== 'select') delete f.options
  if (type !== 'select' && type !== 'user') delete f.multiple
  if (type !== 'number') {
    delete f.min
    delete f.max
    delete f.precision
  }
  delete preview.value[f.key]
}

function setNumber(key: 'min' | 'max', value: number | null | undefined) {
  if (!active.value) return
  if (value === null || value === undefined) delete active.value[key]
  else active.value[key] = value
}

const optionsText = computed({
  get: () => (active.value?.options ?? []).join('\n'),
  set: (v: string) => {
    if (active.value) active.value.options = v.split('\n').map((s) => s.trim()).filter(Boolean).slice(0, 50)
  },
})

defineExpose({ firstError: () => {
  const i = errors.value.findIndex(Boolean)
  if (i < 0) return ''
  const f = schema.value.fields[i]!
  activeKey.value = f.key
  return `字段「${f.label || f.key}」${errors.value[i]}`
} })
</script>

<template>
  <div class="form-designer">
    <aside class="types">
      <div class="title">添加字段</div>
      <button
        v-for="t in FIELD_TYPES"
        :key="t.value"
        class="type"
        :disabled="schema.fields.length >= MAX_FIELDS"
        @click="addField(t.value)"
      >
        <el-icon><component :is="t.icon" /></el-icon>{{ t.label }}
        <el-icon class="plus"><Plus /></el-icon>
      </button>
      <div class="hint">最多 {{ MAX_FIELDS }} 个字段。字段标识用于分支条件和脚本，例如 <code>days &gt; 3</code></div>
    </aside>

    <section class="preview">
      <div class="title">
        表单预览 <span class="sub">{{ schema.fields.length }} 个字段 · 点击字段编辑</span>
      </div>
      <div class="sheet">
        <FormRenderer v-model="preview" :schema="schema" design :active-key="activeKey" @select="(k: string) => (activeKey = k)" />
      </div>
    </section>

    <aside class="fields">
      <div class="title">字段列表</div>
      <ul class="list">
        <li
          v-for="(f, i) in schema.fields"
          :key="i"
          :class="{ active: f.key === activeKey, invalid: errors[i] }"
          @click="activeKey = f.key"
        >
          <span class="name">{{ f.label || '未命名' }}<i v-if="f.required">*</i></span>
          <code>{{ f.key }}</code>
          <span class="ops" @click.stop>
            <el-button link :icon="ArrowUp" :disabled="i === 0" @click="move(i, -1)" />
            <el-button link :icon="ArrowDown" :disabled="i === schema.fields.length - 1" @click="move(i, 1)" />
            <el-button link :icon="Delete" @click="removeField(i)" />
          </span>
        </li>
      </ul>
      <el-empty v-if="!schema.fields.length" :image-size="60" description="从左侧添加字段" />

      <template v-if="active">
        <div class="title">字段属性</div>
        <el-form label-position="top" @submit.prevent>
          <el-form-item label="字段名称" :error="!active.label.trim() ? '请填写字段名称' : ''">
            <el-input v-model="active.label" maxlength="32" />
          </el-form-item>
          <el-form-item label="字段标识" :error="keyError(active)">
            <el-input :model-value="active.key" maxlength="32" @update:model-value="setKey" />
          </el-form-item>
          <el-form-item label="类型">
            <el-select :model-value="active.type" class="full" @update:model-value="setType">
              <el-option v-for="t in FIELD_TYPES" :key="t.value" :value="t.value" :label="t.label" />
            </el-select>
          </el-form-item>
          <el-form-item label="占位提示">
            <el-input v-model="active.placeholder" maxlength="64" placeholder="可选" />
          </el-form-item>
          <el-form-item v-if="active.type === 'select'" label="选项（每行一个）" :error="optionError(active)">
            <el-input v-model="optionsText" type="textarea" :rows="4" />
          </el-form-item>
          <template v-if="active.type === 'number'">
            <el-form-item label="取值范围">
              <div class="range">
                <el-input-number
                  :model-value="active.min"
                  placeholder="最小"
                  controls-position="right"
                  :value-on-clear="null"
                  @update:model-value="(v: number | null | undefined) => setNumber('min', v)"
                />
                <span>~</span>
                <el-input-number
                  :model-value="active.max"
                  placeholder="最大"
                  controls-position="right"
                  :value-on-clear="null"
                  @update:model-value="(v: number | null | undefined) => setNumber('max', v)"
                />
              </div>
            </el-form-item>
            <el-form-item label="小数位数">
              <el-input-number v-model="active.precision" :min="0" :max="4" controls-position="right" />
            </el-form-item>
          </template>
          <el-form-item>
            <div class="switches">
              <el-checkbox v-model="active.required">必填</el-checkbox>
              <el-checkbox v-if="active.type === 'select' || active.type === 'user'" v-model="active.multiple">多选</el-checkbox>
              <el-checkbox v-model="active.half">占半行</el-checkbox>
            </div>
          </el-form-item>
        </el-form>
      </template>
    </aside>
  </div>
</template>

<style scoped>
.form-designer {
  display: flex;
  height: 100%;
  min-height: 0;
  border: 1px solid var(--el-border-color-lighter);
  border-radius: 6px;
  overflow: hidden;
  background: #fff;
}

.title {
  margin: 4px 0 10px;
  font-size: 13px;
  font-weight: 600;
  color: var(--el-text-color-primary);
}

.sub {
  margin-left: 6px;
  font-weight: normal;
  font-size: 12px;
  color: var(--el-text-color-secondary);
}

.types {
  width: 176px;
  flex-shrink: 0;
  padding: 12px;
  border-right: 1px solid var(--el-border-color-lighter);
}

.type {
  display: flex;
  align-items: center;
  gap: 8px;
  width: 100%;
  height: 34px;
  margin-bottom: 6px;
  padding: 0 10px;
  border: 1px solid var(--el-border-color-lighter);
  border-radius: 4px;
  background: #fff;
  color: var(--el-text-color-regular);
  font-size: 13px;
  cursor: pointer;
  transition: border-color 0.15s, color 0.15s;
}

.type:hover:not(:disabled) {
  border-color: var(--el-color-primary);
  color: var(--el-color-primary);
}

.type:disabled {
  cursor: not-allowed;
  opacity: 0.5;
}

.type .plus {
  margin-left: auto;
  opacity: 0.5;
}

.hint {
  margin-top: 10px;
  font-size: 12px;
  line-height: 1.6;
  color: var(--el-text-color-secondary);
}

.preview {
  flex: 1;
  min-width: 0;
  padding: 12px 20px;
  overflow-y: auto;
  background: var(--el-fill-color-lighter);
}

.sheet {
  max-width: 640px;
  margin: 0 auto;
  padding: 20px 24px 8px;
  border-radius: 6px;
  background: #fff;
  box-shadow: var(--el-box-shadow-lighter);
}

.fields {
  width: 300px;
  flex-shrink: 0;
  padding: 12px 14px;
  border-left: 1px solid var(--el-border-color-lighter);
  overflow-y: auto;
}

.list {
  margin: 0 0 12px;
  padding: 0;
  list-style: none;
}

.list li {
  display: flex;
  align-items: center;
  gap: 6px;
  height: 34px;
  padding: 0 4px 0 10px;
  border-radius: 4px;
  cursor: pointer;
  font-size: 13px;
}

.list li:hover {
  background: var(--el-fill-color-light);
}

.list li.active {
  background: var(--el-color-primary-light-9);
  color: var(--el-color-primary);
}

.list li.invalid .name {
  color: var(--el-color-danger);
}

.list .name {
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.list .name i {
  margin-left: 2px;
  color: var(--el-color-danger);
  font-style: normal;
}

.list code {
  font-size: 11px;
  color: var(--el-text-color-secondary);
}

.list .ops {
  display: inline-flex;
  margin-left: auto;
}

.list .ops .el-button + .el-button {
  margin-left: 2px;
}

.full {
  width: 100%;
}

.range {
  display: flex;
  align-items: center;
  gap: 6px;
}

.range .el-input-number {
  width: 116px;
}

.switches {
  display: flex;
  flex-wrap: wrap;
  gap: 4px 16px;
}
</style>
