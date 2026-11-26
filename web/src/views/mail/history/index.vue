<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref, useTemplateRef } from 'vue'
import { useRouter } from 'vue-router'
import { Paperclip, Refresh, Search } from '@element-plus/icons-vue'
import { getMailMessages } from '@/api/mail'
import { useButtonAuth } from '@/composables/useButtonAuth'
import { usePermissionStore } from '@/stores/permission'
import { formatDateTime } from '@/types/operationLog'
import { MAIL_STATUS, type MailMessage, type MailMessageQuery, type MailStatus } from '@/types/mail'
import MessageDrawer from '../components/MessageDrawer.vue'

const POLL_INTERVAL = 3000

const router = useRouter()
const can = useButtonAuth()
const permission = usePermissionStore()
const drawerRef = useTemplateRef('drawerRef')

const list = ref<MailMessage[]>([])
const total = ref(0)
const loading = ref(false)
const query = ref<MailMessageQuery>({ page: 1, count: 20 })
const canCopy = computed(() => router.hasRoute('mailCompose'))
let pollTimer: ReturnType<typeof setTimeout> | undefined

async function load(silent = false) {
  clearTimeout(pollTimer)
  loading.value = !silent
  try {
    const res = await getMailMessages(query.value)
    list.value = res.data ?? []
    total.value = res.page?.sumCount ?? 0
    if (list.value.some((m) => m.status === 'sending')) pollTimer = setTimeout(() => load(true), POLL_INTERVAL)
  } finally {
    loading.value = false
  }
}

function handleSearch() {
  query.value.page = 1
  load()
}

function handleReset() {
  query.value = { page: 1, count: query.value.count }
  load()
}

function copyToNew(id: number) {
  router.push({ name: 'mailCompose', query: { from: String(id) } })
}

onMounted(() => load())
onBeforeUnmount(() => clearTimeout(pollTimer))
</script>

<template>
  <el-card shadow="never" class="history-card">
    <el-form inline class="filter" @submit.prevent="handleSearch">
      <el-form-item>
        <el-input v-model="query.keyword" placeholder="主题或收件地址" clearable style="width: 220px" />
      </el-form-item>
      <el-form-item v-if="permission.isSuperAdmin">
        <el-input v-model="query.sender" placeholder="发送人" clearable style="width: 140px" />
      </el-form-item>
      <el-form-item>
        <el-select v-model="query.status" placeholder="状态" clearable style="width: 120px">
          <el-option v-for="(s, key) in MAIL_STATUS" :key="key" :value="key" :label="s.label" />
        </el-select>
      </el-form-item>
      <el-form-item>
        <el-button type="primary" :icon="Search" native-type="submit">查询</el-button>
        <el-button :icon="Refresh" @click="handleReset">重置</el-button>
      </el-form-item>
      <span class="scope">{{ permission.isSuperAdmin ? '显示全部用户的发送记录' : '只显示您发送的邮件' }}</span>
    </el-form>

    <el-table v-loading="loading" :data="list" row-key="id" @row-dblclick="(row: MailMessage) => drawerRef?.open(row.id)">
      <el-table-column label="主题" min-width="240">
        <template #default="{ row }">
          <el-link type="primary" underline="never" @click="drawerRef?.open(row.id)">{{ row.subject }}</el-link>
          <el-tag v-if="row.isTest" size="small" type="info" disable-transitions class="gap">测试</el-tag>
          <el-icon v-if="row.attachmentCount" class="gap attach" :title="`${row.attachmentCount} 个附件`"><Paperclip /></el-icon>
          <div class="sub">{{ row.format === 'html' ? 'HTML' : 'Markdown' }} · 发件人 {{ row.from }}</div>
        </template>
      </el-table-column>
      <el-table-column label="发送人" width="130">
        <template #default="{ row }">{{ row.nickname || row.username }}</template>
      </el-table-column>
      <el-table-column label="收件人数" width="130">
        <template #default="{ row }">
          <div>{{ row.total }}</div>
          <div v-if="row.status !== 'sending'" class="sub">
            成功 {{ row.successCount }}<span v-if="row.failCount" class="danger"> · 失败 {{ row.failCount }}</span>
          </div>
        </template>
      </el-table-column>
      <el-table-column label="状态" width="100">
        <template #default="{ row }">
          <el-tooltip :disabled="!row.error" :content="row.error" placement="top">
            <el-tag :type="MAIL_STATUS[row.status as MailStatus].type" size="small" disable-transitions>{{ MAIL_STATUS[row.status as MailStatus].label }}</el-tag>
          </el-tooltip>
        </template>
      </el-table-column>
      <el-table-column label="发送时间" width="170">
        <template #default="{ row }">{{ formatDateTime(row.createdAt) }}</template>
      </el-table-column>
      <el-table-column label="操作" width="160" fixed="right">
        <template #default="{ row }">
          <el-button link type="primary" @click="drawerRef?.open(row.id)">详情</el-button>
          <el-button v-if="canCopy" link type="primary" @click="copyToNew(row.id)">复制为新邮件</el-button>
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
      @current-change="() => load()"
      @size-change="handleSearch"
    />

    <MessageDrawer ref="drawerRef" :can-resend="can('resend')" :can-copy="canCopy" @changed="load(true)" @copy="copyToNew" />
  </el-card>
</template>

<style scoped>
.history-card {
  border: none;
}

.filter :deep(.el-form-item) {
  margin-bottom: 12px;
}

.scope {
  display: inline-block;
  line-height: 32px;
  font-size: 12px;
  color: var(--el-text-color-secondary);
}

.gap {
  margin-left: 6px;
}

.attach {
  vertical-align: middle;
  color: var(--el-text-color-secondary);
}

.sub {
  font-size: 12px;
  color: var(--el-text-color-secondary);
}

.danger {
  color: var(--el-color-danger);
}

.pagination {
  margin-top: 12px;
  justify-content: flex-end;
}
</style>
