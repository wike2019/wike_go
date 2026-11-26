<script setup lang="ts">
defineProps<{
  label: string
  /** 数值颜色，如按使用率变色 */
  color?: string
  /** 数值较长时（如两个速率）缩小字号 */
  small?: boolean
}>()

defineSlots<{
  default(): unknown
  sub?(): unknown
}>()
</script>

<template>
  <el-card shadow="never" class="stat-card">
    <div class="label">{{ label }}</div>
    <div class="value" :class="{ small }" :style="color ? { color } : undefined"><slot /></div>
    <div v-if="$slots.sub" class="sub"><slot name="sub" /></div>
  </el-card>
</template>

<style scoped>
.stat-card {
  border: none;
}

.label {
  font-size: 13px;
  color: var(--el-text-color-secondary);
}

.value {
  margin-top: 8px;
  overflow: hidden;
  font-size: 24px;
  font-weight: 600;
  line-height: 1.2;
  color: var(--el-text-color-primary);
  text-overflow: ellipsis;
  white-space: nowrap;
}

.value.small {
  font-size: 16px;
  line-height: 29px;
}

.sub {
  margin-top: 6px;
  overflow: hidden;
  font-size: 12px;
  color: var(--el-text-color-secondary);
  text-overflow: ellipsis;
  white-space: nowrap;
}
</style>
