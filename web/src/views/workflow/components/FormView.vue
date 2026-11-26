<script setup lang="ts">
import type { FormSchema } from '@/types/workflow'
import { formatFieldValue } from '@/utils/workflow'

defineProps<{
  schema: FormSchema
  data: Record<string, unknown>
  userNames?: Record<string, string>
}>()
</script>

<template>
  <el-descriptions :column="2" border size="default" class="form-view">
    <el-descriptions-item
      v-for="f in schema.fields"
      :key="f.key"
      :label="f.label"
      :span="f.half ? 1 : 2"
      label-class-name="fv-label"
    >
      <span :class="{ pre: f.type === 'textarea' }">{{ formatFieldValue(f, data[f.key], userNames) }}</span>
    </el-descriptions-item>
  </el-descriptions>
  <el-empty v-if="!schema.fields.length" :image-size="60" description="没有表单内容" />
</template>

<style scoped>
.form-view :deep(.fv-label) {
  width: 110px;
}

.pre {
  white-space: pre-wrap;
  word-break: break-word;
}
</style>
