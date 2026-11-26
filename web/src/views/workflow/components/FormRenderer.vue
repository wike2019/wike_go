<script setup lang="ts">
import { computed, onMounted, ref, useTemplateRef } from 'vue'
import type { FormItemRule } from 'element-plus'
import { getUserOptions } from '@/api/workflow'
import type { FormField, FormSchema, UserOption } from '@/types/workflow'

const props = defineProps<{
  schema: FormSchema
  /** 设计器预览：点击字段选中，不校验 */
  design?: boolean
  activeKey?: string
  disabled?: boolean
  /** 已有的人员名称，避免人员选项还没加载时显示为数字 */
  userNames?: Record<string, string>
}>()

const emit = defineEmits<{ select: [key: string] }>()

const model = defineModel<Record<string, unknown>>({ required: true })
const formRef = useTemplateRef('formRef')
const users = ref<UserOption[]>([])

const hasUserField = computed(() => props.schema.fields.some((f) => f.type === 'user'))

const userOptions = computed(() => {
  const list = [...users.value]
  const known = new Set(list.map((u) => u.id))
  for (const [id, name] of Object.entries(props.userNames ?? {})) {
    if (!known.has(Number(id))) list.push({ id: Number(id), username: name, nickname: '' })
  }
  return list
})

const rules = computed(() => {
  const out: Record<string, FormItemRule[]> = {}
  if (props.design) return out
  for (const f of props.schema.fields) {
    const list: FormItemRule[] = []
    if (f.required) {
      const verb = ['select', 'date', 'daterange', 'user'].includes(f.type) ? '请选择' : '请填写'
      list.push({
        required: true,
        trigger: ['blur', 'change'],
        validator: (_r, v, cb) => (isEmpty(v) ? cb(new Error(`${verb}${f.label}`)) : cb()),
      })
    }
    if (f.type === 'text' || f.type === 'textarea') {
      const max = f.type === 'text' ? 200 : 5000
      list.push({ max, message: `${f.label}不能超过${max}个字符`, trigger: 'blur' })
    }
    out[f.key] = list
  }
  return out
})

function isEmpty(v: unknown) {
  return v === undefined || v === null || v === '' || (Array.isArray(v) && v.length === 0)
}

function placeholder(f: FormField) {
  if (f.placeholder) return f.placeholder
  return ['select', 'date', 'user'].includes(f.type) ? `请选择${f.label}` : `请输入${f.label}`
}

function userLabel(u: UserOption) {
  return u.nickname ? `${u.nickname}（${u.username}）` : u.username
}

async function loadUsers() {
  if (!hasUserField.value || props.design) return
  users.value = await getUserOptions().catch(() => [])
}

function validate(): Promise<boolean> {
  return formRef.value?.validate().then(() => true).catch(() => false) ?? Promise.resolve(true)
}

function clearValidate() {
  formRef.value?.clearValidate()
}

onMounted(loadUsers)

defineExpose({ validate, clearValidate })
</script>

<template>
  <el-form ref="formRef" :model="model" :rules="rules" label-position="top" :disabled="disabled" class="wf-form" @submit.prevent>
    <el-row :gutter="16">
      <el-col v-for="f in schema.fields" :key="f.key" :span="f.half ? 12 : 24">
        <div :class="{ 'design-item': design, active: design && activeKey === f.key }" @click="design && emit('select', f.key)">
          <el-form-item :label="f.label" :prop="f.key" :required="f.required">
            <el-input
              v-if="f.type === 'text'"
              v-model="model[f.key] as string"
              :placeholder="placeholder(f)"
              maxlength="200"
              clearable
            />
            <el-input
              v-else-if="f.type === 'textarea'"
              v-model="model[f.key] as string"
              type="textarea"
              :rows="3"
              :placeholder="placeholder(f)"
              maxlength="5000"
              show-word-limit
            />
            <el-input-number
              v-else-if="f.type === 'number'"
              v-model="model[f.key] as number | undefined"
              :min="f.min ?? -Infinity"
              :max="f.max ?? Infinity"
              :precision="f.precision ?? 0"
              :step="f.precision ? Math.pow(10, -f.precision) : 1"
              :placeholder="placeholder(f)"
              controls-position="right"
              class="full"
              :value-on-clear="null"
            />
            <el-date-picker
              v-else-if="f.type === 'date'"
              v-model="model[f.key] as string"
              type="date"
              value-format="YYYY-MM-DD"
              :placeholder="placeholder(f)"
              class="full"
            />
            <el-date-picker
              v-else-if="f.type === 'daterange'"
              v-model="model[f.key] as [string, string]"
              type="daterange"
              value-format="YYYY-MM-DD"
              start-placeholder="开始日期"
              end-placeholder="结束日期"
              class="full"
            />
            <el-select
              v-else-if="f.type === 'select'"
              v-model="model[f.key]"
              :multiple="f.multiple"
              :placeholder="placeholder(f)"
              clearable
              class="full"
            >
              <el-option v-for="o in f.options ?? []" :key="o" :value="o" :label="o" />
            </el-select>
            <el-select
              v-else-if="f.type === 'user'"
              v-model="model[f.key]"
              :multiple="f.multiple"
              filterable
              clearable
              :placeholder="placeholder(f)"
              class="full"
            >
              <el-option v-for="u in userOptions" :key="u.id" :value="u.id" :label="userLabel(u)" />
            </el-select>
          </el-form-item>
        </div>
      </el-col>
    </el-row>
    <el-empty v-if="!schema.fields.length" :image-size="72" description="该流程没有表单字段" />
  </el-form>
</template>

<style scoped>
.full {
  width: 100%;
}

.design-item {
  padding: 6px 10px 0;
  margin: 0 -10px 4px;
  border: 1px dashed transparent;
  border-radius: 6px;
  cursor: pointer;
  transition: border-color 0.15s, background 0.15s;
}

.design-item:hover {
  border-color: var(--el-border-color);
}

.design-item.active {
  border-color: var(--el-color-primary);
  background: var(--el-color-primary-light-9);
}

.design-item :deep(.el-form-item) {
  pointer-events: none;
}
</style>
