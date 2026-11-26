<script setup lang="ts">
import { ref, watch } from 'vue'
import { Delete, Plus } from '@element-plus/icons-vue'
import type { KbMetadata, KbMetadataOptions } from '@/types/knowledge'

const props = defineProps<{
  options?: KbMetadataOptions
  /** 后端返回的字段错误，键为字段名，自定义字段为 custom.键名 */
  errors?: Record<string, string> | null
  disabled?: boolean
}>()

const model = defineModel<KbMetadata>({ required: true })

const CUSTOM_KEY = /^[A-Za-z0-9_]{1,32}$/

/** 自定义字段在编辑时用有序列表，便于新增空行 */
const customRows = ref<{ key: string; value: string }[]>([])

watch(
  () => model.value,
  (meta) => {
    customRows.value = Object.entries(meta.custom ?? {}).map(([key, value]) => ({ key, value }))
  },
  { immediate: true },
)

function syncCustom() {
  const custom: Record<string, string> = {}
  for (const row of customRows.value) {
    const key = row.key.trim()
    if (key) custom[key] = row.value
  }
  model.value.custom = custom
}

function addCustom() {
  customRows.value.push({ key: '', value: '' })
}

function removeCustom(index: number) {
  customRows.value.splice(index, 1)
  syncCustom()
}

function keyError(key: string) {
  const k = key.trim()
  if (!k) return ''
  if (!CUSTOM_KEY.test(k)) return '字段名只能包含字母、数字和下划线，最长32个字符'
  return customRows.value.filter((r) => r.key.trim() === k).length > 1 ? '字段名重复' : ''
}

function fieldError(name: string) {
  return props.errors?.[name] ?? ''
}
</script>

<template>
  <el-form label-width="90px" :disabled="disabled" class="metadata-form">
    <el-form-item label="标题" :error="fieldError('title')">
      <el-input v-model="model.title" maxlength="200" placeholder="留空时取文档第一个标题或文件名" />
    </el-form-item>
    <el-form-item label="作者" :error="fieldError('author')">
      <el-input v-model="model.author" maxlength="64" />
    </el-form-item>
    <el-form-item label="标签" :error="fieldError('tags')">
      <el-select
        v-model="model.tags"
        multiple
        filterable
        allow-create
        default-first-option
        :reserve-keyword="false"
        placeholder="输入后回车添加"
        style="width: 100%"
      >
        <el-option v-for="t in options?.tags ?? []" :key="t" :value="t" :label="t" />
      </el-select>
    </el-form-item>
    <el-form-item label="分类" :error="fieldError('category')">
      <el-select v-model="model.category" filterable allow-create clearable default-first-option placeholder="选择或输入" style="width: 100%">
        <el-option v-for="c in options?.categories ?? []" :key="c" :value="c" :label="c" />
      </el-select>
    </el-form-item>
    <el-form-item label="适用版本" :error="fieldError('appliesTo')">
      <el-select v-model="model.appliesTo" filterable allow-create clearable default-first-option placeholder="如 v2、2026版" style="width: 100%">
        <el-option v-for="v in options?.appliesTo ?? []" :key="v" :value="v" :label="v" />
      </el-select>
    </el-form-item>
    <el-form-item label="生效日期" :error="fieldError('effectiveDate')">
      <el-date-picker v-model="model.effectiveDate" type="date" value-format="YYYY-MM-DD" placeholder="选择日期" style="width: 100%" />
    </el-form-item>
    <el-form-item label="来源链接" :error="fieldError('sourceUrl')">
      <el-input v-model="model.sourceUrl" maxlength="512" placeholder="http:// 或 https:// 开头" />
    </el-form-item>
    <el-form-item label="摘要" :error="fieldError('summary')">
      <el-input v-model="model.summary" type="textarea" :rows="3" maxlength="500" show-word-limit placeholder="填写后会单独生成一个摘要切片参与检索" />
    </el-form-item>
    <el-form-item label="自定义字段" :error="fieldError('custom')">
      <div class="custom-list">
        <div v-for="(row, i) in customRows" :key="i" class="custom-row">
          <el-form-item :error="keyError(row.key) || fieldError(`custom.${row.key.trim()}`)" class="custom-key">
            <el-autocomplete
              v-model="row.key"
              :fetch-suggestions="(q: string, cb: (items: { value: string }[]) => void) => cb((options?.customKeys ?? []).filter((k) => k.includes(q)).map((value) => ({ value })))"
              placeholder="字段名"
              @change="syncCustom"
              @blur="syncCustom"
              @select="syncCustom"
            />
          </el-form-item>
          <el-input v-model="row.value" maxlength="200" placeholder="值" class="custom-value" @input="syncCustom" />
          <el-button link type="danger" :icon="Delete" @click="removeCustom(i)" />
        </div>
        <el-button link type="primary" :icon="Plus" @click="addCustom">添加字段</el-button>
      </div>
    </el-form-item>
  </el-form>
</template>

<style scoped>
.custom-list {
  width: 100%;
}

.custom-row {
  display: flex;
  gap: 8px;
  align-items: flex-start;
  margin-bottom: 8px;
}

.custom-key {
  width: 160px;
  margin-bottom: 0;
}

.custom-value {
  flex: 1;
}
</style>
