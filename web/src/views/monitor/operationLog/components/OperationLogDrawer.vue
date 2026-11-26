<script setup lang="ts">
import { ref } from 'vue'
import { getOperationLog } from '@/api/operationLog'
import { methodMeta } from '@/types/api'
import { formatDateTime, operatorName, prettyBody, type OperationLog } from '@/types/operationLog'

const visible = ref(false)
const loading = ref(false)
const log = ref<OperationLog>()

async function open(row: OperationLog) {
  log.value = row
  visible.value = true
  loading.value = true
  try {
    log.value = await getOperationLog(row.id)
  } finally {
    loading.value = false
  }
}

defineExpose({ open })
</script>

<template>
  <el-drawer v-model="visible" title="操作详情" size="640px" destroy-on-close>
    <div v-if="log" v-loading="loading">
      <el-descriptions :column="2" border>
        <el-descriptions-item label="操作人">{{ operatorName(log) }}</el-descriptions-item>
        <el-descriptions-item label="操作时间">{{ formatDateTime(log.createdAt) }}</el-descriptions-item>
        <el-descriptions-item label="请求方法">
          <el-tag :type="methodMeta(log.method).tag" disable-transitions>{{ log.method }}</el-tag>
        </el-descriptions-item>
        <el-descriptions-item label="状态码">
          <el-tag :type="log.status === 200 ? 'success' : 'danger'" disable-transitions>{{ log.status }}</el-tag>
        </el-descriptions-item>
        <el-descriptions-item label="请求路径" :span="2">{{ log.path }}</el-descriptions-item>
        <el-descriptions-item label="操作说明" :span="2">
          {{ log.apiDesc ? `${log.apiGroup} / ${log.apiDesc}` : '-' }}
        </el-descriptions-item>
        <el-descriptions-item v-if="log.errorMsg" label="失败原因" :span="2">
          <span class="error">{{ log.errorMsg }}</span>
        </el-descriptions-item>
        <el-descriptions-item label="请求IP">{{ log.ip }}</el-descriptions-item>
        <el-descriptions-item label="耗时">{{ log.latency }} ms</el-descriptions-item>
        <el-descriptions-item v-if="log.traceId" label="请求ID" :span="2">{{ log.traceId }}</el-descriptions-item>
        <el-descriptions-item label="User-Agent" :span="2">{{ log.userAgent || '-' }}</el-descriptions-item>
      </el-descriptions>

      <div class="section-title">请求内容</div>
      <pre class="body">{{ prettyBody(log.request) || '无' }}</pre>
      <div class="section-title">响应内容</div>
      <pre class="body">{{ prettyBody(log.response) || '无' }}</pre>
    </div>
  </el-drawer>
</template>

<style scoped>
.section-title {
  margin: 20px 0 8px;
  font-weight: 600;
}

.body {
  margin: 0;
  padding: 12px;
  max-height: 320px;
  overflow: auto;
  background: var(--el-fill-color-light);
  border-radius: 4px;
  font-size: 12px;
  line-height: 1.6;
  white-space: pre-wrap;
  word-break: break-all;
}

.error {
  color: var(--el-color-danger);
}
</style>
