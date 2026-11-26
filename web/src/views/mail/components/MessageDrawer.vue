<script setup lang="ts">
import { computed, onBeforeUnmount, ref } from 'vue'
import { ElMessage, ElMessageBox } from 'element-plus'
import { CopyDocument, Download, RefreshRight } from '@element-plus/icons-vue'
import { downloadMailAttachment, getMailMessage, resendMail } from '@/api/mail'
import { formatDateTime } from '@/types/operationLog'
import { MAIL_KIND_LABEL, MAIL_RECIPIENT_STATUS, MAIL_STATUS, type MailAttachment, type MailKind, type MailMessageDetail } from '@/types/mail'
import { saveBlob } from '@/utils/request'
import { formatBytes } from '@/utils/mail'
import MailFrame from './MailFrame.vue'

const POLL_INTERVAL = 1500

defineProps<{ canResend: boolean; canCopy: boolean }>()
const emit = defineEmits<{ changed: []; copy: [id: number] }>()

const visible = ref(false)
const loading = ref(false)
const detail = ref<MailMessageDetail>()
const tab = ref<'html' | 'text' | 'source'>('html')
const onlyFailed = ref(false)
const resending = ref(false)
let pollTimer: ReturnType<typeof setTimeout> | undefined

const recipients = computed(() => (detail.value?.recipients ?? []).filter((r) => !onlyFailed.value || r.status === 'failed'))

async function load(id: number, silent = false) {
  clearTimeout(pollTimer)
  loading.value = !silent
  try {
    detail.value = await getMailMessage(id)
    if (detail.value.status === 'sending' && visible.value) pollTimer = setTimeout(() => load(id, true), POLL_INTERVAL)
    else if (silent) emit('changed')
  } finally {
    loading.value = false
  }
}

function open(id: number) {
  visible.value = true
  tab.value = 'html'
  onlyFailed.value = false
  detail.value = undefined
  load(id)
}

async function resend(failedOnly: boolean) {
  const d = detail.value
  if (!d) return
  const count = failedOnly ? d.failCount : d.total
  const ok = await ElMessageBox.confirm(
    `将按原正文和附件重新发送给${failedOnly ? '上次失败的' : '全部'} ${count} 个收件人，生成一条新的发送记录。`,
    failedOnly ? '重发失败的收件人' : '重新发送',
    { type: 'warning', confirmButtonText: '发送', cancelButtonText: '取消' },
  )
    .then(() => true)
    .catch(() => false)
  if (!ok) return
  resending.value = true
  try {
    const res = await resendMail(d.id, failedOnly)
    ElMessage.success('已提交重新发送')
    emit('changed')
    load(res.id)
  } finally {
    resending.value = false
  }
}

async function downloadFile(a: MailAttachment) {
  if (!detail.value) return
  const { blob } = await downloadMailAttachment(detail.value.id, a.id)
  saveBlob(blob, a.name)
}

function stopPolling() {
  clearTimeout(pollTimer)
}

onBeforeUnmount(stopPolling)

defineExpose({ open })
</script>

<template>
  <el-drawer v-model="visible" size="760px" :title="detail?.subject || '发送记录'" @closed="stopPolling">
    <div v-loading="loading" class="drawer-body">
      <template v-if="detail">
        <el-descriptions :column="2" size="small" border>
          <el-descriptions-item label="状态">
            <el-tag :type="MAIL_STATUS[detail.status].type" size="small" disable-transitions>{{ MAIL_STATUS[detail.status].label }}</el-tag>
            <el-tag v-if="detail.isTest" size="small" type="info" disable-transitions class="gap">测试邮件</el-tag>
          </el-descriptions-item>
          <el-descriptions-item label="结果">成功 {{ detail.successCount }} / 失败 {{ detail.failCount }} / 共 {{ detail.total }}</el-descriptions-item>
          <el-descriptions-item label="发件人">{{ detail.fromName ? `${detail.fromName} <${detail.from}>` : detail.from }}</el-descriptions-item>
          <el-descriptions-item label="发送人">{{ detail.nickname || detail.username }}</el-descriptions-item>
          <el-descriptions-item label="发送时间">{{ formatDateTime(detail.createdAt) }}</el-descriptions-item>
          <el-descriptions-item label="完成时间">{{ detail.finishedAt ? formatDateTime(detail.finishedAt) : '—' }}</el-descriptions-item>
          <el-descriptions-item label="格式">{{ detail.format === 'html' ? 'HTML' : 'Markdown' }}</el-descriptions-item>
          <el-descriptions-item label="附件">
            <span v-if="!detail.attachments.length">无</span>
            <el-button v-for="a in detail.attachments" :key="a.id" link type="primary" :icon="Download" @click="downloadFile(a)">
              {{ a.name }}（{{ formatBytes(a.size) }}）
            </el-button>
          </el-descriptions-item>
        </el-descriptions>
        <el-alert v-if="detail.error" type="error" :closable="false" :title="detail.error" class="section" />

        <div class="toolbar section">
          <el-button v-if="canResend" :icon="RefreshRight" :loading="resending" :disabled="detail.status === 'sending'" @click="resend(false)">重新发送</el-button>
          <el-button
            v-if="canResend && detail.failCount > 0"
            type="warning"
            plain
            :loading="resending"
            :disabled="detail.status === 'sending'"
            @click="resend(true)"
          >
            重发失败的 {{ detail.failCount }} 个
          </el-button>
          <el-button v-if="canCopy" :icon="CopyDocument" @click="emit('copy', detail.id)">复制为新邮件</el-button>
        </div>

        <el-tabs v-model="tab" class="section">
          <el-tab-pane label="正文" name="html">
            <MailFrame :html="detail.html" height="360px" />
          </el-tab-pane>
          <el-tab-pane label="纯文本" name="text">
            <pre class="plain">{{ detail.text }}</pre>
          </el-tab-pane>
          <el-tab-pane label="源码" name="source">
            <pre class="plain">{{ detail.content }}</pre>
          </el-tab-pane>
        </el-tabs>

        <div class="recipients-head section">
          <span class="section-title">收件人（{{ detail.recipients.length }}）</span>
          <el-checkbox v-model="onlyFailed" :disabled="!detail.failCount">只看失败</el-checkbox>
        </div>
        <el-table :data="recipients" size="small" max-height="320">
          <el-table-column label="类型" width="70">
            <template #default="{ row }">{{ MAIL_KIND_LABEL[row.kind as MailKind] }}</template>
          </el-table-column>
          <el-table-column label="收件人" min-width="200">
            <template #default="{ row }">
              <div>{{ row.email }}</div>
              <div v-if="row.name" class="sub">{{ row.name }}<template v-if="row.userId"> · 系统用户</template></div>
            </template>
          </el-table-column>
          <el-table-column label="状态" width="90">
            <template #default="{ row }">
              <el-tag :type="MAIL_RECIPIENT_STATUS[row.status as keyof typeof MAIL_RECIPIENT_STATUS].type" size="small" disable-transitions>
                {{ MAIL_RECIPIENT_STATUS[row.status as keyof typeof MAIL_RECIPIENT_STATUS].label }}
              </el-tag>
            </template>
          </el-table-column>
          <el-table-column prop="error" label="失败原因" min-width="200" show-overflow-tooltip />
        </el-table>
        <div class="sub section">「已投递」表示发件服务器已接收，不代表已进入对方收件箱；退信会发回发件邮箱。</div>
      </template>
    </div>
  </el-drawer>
</template>

<style scoped>
.section {
  margin-top: 12px;
}

.gap {
  margin-left: 6px;
}

.toolbar {
  display: flex;
  flex-wrap: wrap;
  gap: 8px;
}

.toolbar .el-button + .el-button {
  margin-left: 0;
}

.plain {
  margin: 0;
  max-height: 360px;
  padding: 12px;
  overflow: auto;
  white-space: pre-wrap;
  word-break: break-word;
  font-size: 13px;
  border: 1px solid var(--el-border-color-lighter);
  border-radius: 6px;
  background: var(--el-fill-color-lighter);
}

.recipients-head {
  display: flex;
  justify-content: space-between;
  align-items: center;
  margin-bottom: 6px;
}

.section-title {
  font-weight: 600;
}

.sub {
  font-size: 12px;
  color: var(--el-text-color-secondary);
}
</style>
