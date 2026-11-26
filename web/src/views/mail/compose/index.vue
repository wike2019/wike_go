<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, reactive, ref, useTemplateRef, watch } from 'vue'
import { onBeforeRouteLeave, useRoute, useRouter } from 'vue-router'
import { ElMessage, ElMessageBox } from 'element-plus'
import { Delete, Document, FolderOpened, Paperclip, Position, Promotion, Refresh } from '@element-plus/icons-vue'
import {
  deleteMailDraft,
  downloadMailAttachment,
  getMailDraft,
  getMailDrafts,
  getMailMessage,
  getMailMeta,
  previewMail,
  saveMailDraft,
  sendMail,
} from '@/api/mail'
import { useButtonAuth } from '@/composables/useButtonAuth'
import { usePermissionStore } from '@/stores/permission'
import { formatDateTime } from '@/types/operationLog'
import { MAIL_KIND_LABEL, MAIL_STATUS, type MailAddress, type MailDraft, type MailFormat, type MailInput, type MailKind, type MailMessageDetail, type MailMeta } from '@/types/mail'
import { byteLength, extractBody, formatBytes, mailKey } from '@/utils/mail'
import MailFrame from '../components/MailFrame.vue'
import RecipientInput from '../components/RecipientInput.vue'
import RecipientPicker from '../components/RecipientPicker.vue'

const PREVIEW_DELAY = 400
const POLL_INTERVAL = 1500

const route = useRoute()
const router = useRouter()
const can = useButtonAuth()
const permission = usePermissionStore()
const pickerRef = useTemplateRef('pickerRef')
const toRef = useTemplateRef('toRef')
const ccRef = useTemplateRef('ccRef')
const bccRef = useTemplateRef('bccRef')
const editorRef = useTemplateRef('editorRef')
const fileInput = useTemplateRef('fileInput')

const meta = ref<MailMeta>()
const metaLoading = ref(true)
const form = reactive<MailInput>({ subject: '', format: 'markdown', content: '', to: [], cc: [], bcc: [] })
const files = ref<File[]>([])
const showCc = ref(false)
const showBcc = ref(false)
const draftId = ref<number>()
const sending = ref(false)
const savingDraft = ref(false)
const loadingSource = ref(false)

const limits = computed(() => meta.value?.limits)
const configured = computed(() => !!meta.value?.configured)
const canSend = computed(() => can('send'))
const total = computed(() => form.to.length + form.cc.length + form.bcc.length)
const contentBytes = computed(() => byteLength(form.content))
const attachmentBytes = computed(() => files.value.reduce((n, f) => n + f.size, 0))
const senderText = computed(() => (meta.value?.fromName ? `${meta.value.fromName} <${meta.value.from}>` : meta.value?.from ?? ''))
const canOpenConfig = computed(() => permission.isSuperAdmin && router.hasRoute('config'))

const keysOf = (...lists: MailAddress[][]) => new Set(lists.flat().map((a) => mailKey(a.email)))
const takenFor = computed<Record<MailKind, Set<string>>>(() => ({
  to: keysOf(form.cc, form.bcc),
  cc: keysOf(form.to, form.bcc),
  bcc: keysOf(form.to, form.cc),
}))

// ---------- 未保存提醒 ----------
const snapshot = () => JSON.stringify([form, files.value.map((f) => [f.name, f.size])])
const baseline = ref(snapshot())
const dirty = computed(() => snapshot() !== baseline.value)
const markClean = () => (baseline.value = snapshot())

function beforeUnload(e: BeforeUnloadEvent) {
  if (!dirty.value) return
  e.preventDefault()
  e.returnValue = ''
}

onBeforeRouteLeave(async () => {
  if (!dirty.value) return true
  return ElMessageBox.confirm('邮件尚未发送，离开后未保存的内容将丢失。', '离开写邮件', {
    type: 'warning',
    confirmButtonText: '离开',
    cancelButtonText: '留下',
  })
    .then(() => true)
    .catch(() => false)
})

// ---------- 预览 ----------
const previewHtml = ref('')
const previewText = ref('')
const previewTab = ref<'html' | 'text'>('html')
const previewing = ref(false)
let previewTimer: ReturnType<typeof setTimeout> | undefined
let previewAbort: AbortController | undefined

function schedulePreview() {
  clearTimeout(previewTimer)
  previewTimer = setTimeout(refreshPreview, PREVIEW_DELAY)
}

async function refreshPreview() {
  previewAbort?.abort()
  if (!form.content.trim()) {
    previewHtml.value = ''
    previewText.value = ''
    return
  }
  if (limits.value && contentBytes.value > limits.value.maxContentBytes) return
  const ctrl = new AbortController()
  previewAbort = ctrl
  previewing.value = true
  try {
    const res = await previewMail(form.format, form.content, ctrl.signal)
    if (ctrl.signal.aborted) return
    previewHtml.value = res.html
    previewText.value = res.text
  } catch {
    // 预览失败时保留上一次结果，错误已由请求层提示
  } finally {
    if (previewAbort === ctrl) previewing.value = false
  }
}

watch(() => [form.content, form.format], schedulePreview)

// ---------- 格式切换 ----------
async function changeFormat(next: string | number | boolean | undefined) {
  const target = next as MailFormat
  if (target === form.format) return
  if (!form.content.trim()) {
    form.format = target
    return
  }
  if (target === 'html') {
    const action = await ElMessageBox.confirm('可以把当前 Markdown 转换为等效的 HTML 源码继续编辑，也可以清空正文重新编写。', '切换为 HTML', {
      type: 'info',
      distinguishCancelAndClose: true,
      confirmButtonText: '转换为 HTML',
      cancelButtonText: '清空正文',
    })
      .then(() => 'convert')
      .catch((a: string) => a)
    if (action === 'close') return
    if (action === 'convert') {
      const res = await previewMail('markdown', form.content)
      form.content = extractBody(res.html)
    } else {
      form.content = ''
    }
    form.format = 'html'
    return
  }
  const ok = await ElMessageBox.confirm('HTML 无法自动转换为 Markdown，切换后将清空当前正文。', '切换为 Markdown', {
    type: 'warning',
    confirmButtonText: '清空并切换',
    cancelButtonText: '取消',
  })
    .then(() => true)
    .catch(() => false)
  if (!ok) return
  form.content = ''
  form.format = 'markdown'
}

// ---------- Markdown 工具栏 ----------
const MD_TOOLS: { label: string; before: string; after?: string; placeholder: string; block?: boolean }[] = [
  { label: '标题', before: '## ', placeholder: '标题', block: true },
  { label: '粗体', before: '**', after: '**', placeholder: '粗体文字' },
  { label: '斜体', before: '*', after: '*', placeholder: '斜体文字' },
  { label: '链接', before: '[', after: '](https://)', placeholder: '链接文字' },
  { label: '列表', before: '- ', placeholder: '列表项', block: true },
  { label: '引用', before: '> ', placeholder: '引用内容', block: true },
  { label: '代码', before: '```\n', after: '\n```', placeholder: '代码', block: true },
  { label: '表格', before: '| 列1 | 列2 |\n| --- | --- |\n| ', after: ' |  |', placeholder: '内容', block: true },
]

function insertMarkdown(tool: (typeof MD_TOOLS)[number]) {
  const el = editorRef.value?.textarea
  if (!el) return
  const start = el.selectionStart
  const end = el.selectionEnd
  const selected = form.content.slice(start, end) || tool.placeholder
  let before = tool.before
  if (tool.block && start > 0 && form.content[start - 1] !== '\n') before = `\n${before}`
  form.content = form.content.slice(0, start) + before + selected + (tool.after ?? '') + form.content.slice(end)
  requestAnimationFrame(() => {
    el.focus()
    el.setSelectionRange(start + before.length, start + before.length + selected.length)
  })
}

// ---------- 收件人 ----------
let pickTarget: MailKind = 'to'
function openPicker(kind: MailKind) {
  pickTarget = kind
  pickerRef.value?.open(MAIL_KIND_LABEL[kind])
}

function onPicked(addresses: MailAddress[]) {
  const key = pickTarget
  const taken = takenFor.value[key]
  const seen = new Set([...taken, ...form[key].map((a) => mailKey(a.email))])
  let duplicated = 0
  const next = [...form[key]]
  for (const a of addresses) {
    const k = mailKey(a.email)
    if (seen.has(k)) {
      duplicated++
      continue
    }
    seen.add(k)
    next.push(a)
  }
  const added = next.length - form[key].length
  form[key] = next
  ElMessage.success(`已添加 ${added} 个${MAIL_KIND_LABEL[key]}${duplicated ? `，${duplicated} 个重复地址已忽略` : ''}`)
}

// ---------- 附件 ----------
function addFiles(e: Event) {
  const input = e.target as HTMLInputElement
  const picked = [...(input.files ?? [])]
  input.value = ''
  const max = limits.value
  if (!max) return
  let size = attachmentBytes.value
  const next = [...files.value]
  for (const f of picked) {
    if (next.length >= max.maxAttachments) {
      ElMessage.warning(`附件最多 ${max.maxAttachments} 个`)
      break
    }
    if (next.some((x) => x.name === f.name && x.size === f.size)) continue
    if (size + f.size > max.maxAttachmentBytes) {
      ElMessage.warning(`附件总大小不能超过 ${formatBytes(max.maxAttachmentBytes)}，「${f.name}」未添加`)
      continue
    }
    size += f.size
    next.push(f)
  }
  files.value = next
}

function removeFile(f: File) {
  files.value = files.value.filter((x) => x !== f)
}

// ---------- 发送 ----------
/** 把输入框中尚未确认的地址先加入；有格式错误时返回 false */
function commitPending(): boolean {
  let ok = true
  for (const r of [toRef.value, ccRef.value, bccRef.value]) {
    if (r?.pending() && r.commit()) ok = false
  }
  return ok
}

function validate(test: boolean): string {
  const max = limits.value
  if (!configured.value) return '尚未配置发件邮箱，无法发送'
  if (!form.subject.trim()) return '请输入邮件主题'
  if (!form.content.trim()) return '请输入邮件正文'
  if (max && [...form.subject.trim()].length > max.maxSubjectRunes) return `主题不能超过 ${max.maxSubjectRunes} 个字符`
  if (max && contentBytes.value > max.maxContentBytes) return `正文不能超过 ${formatBytes(max.maxContentBytes)}`
  if (test) return meta.value?.selfEmail ? '' : '您的账号未填写邮箱，无法发送测试邮件，请在个人资料或用户管理中补充'
  if (!form.to.length) return '请至少添加一个收件人'
  if (max && total.value > max.maxRecipients) return `收件人、抄送和密送合计不能超过 ${max.maxRecipients} 个（当前 ${total.value} 个）`
  return ''
}

const result = reactive({ visible: false, id: 0, test: false, detail: undefined as MailMessageDetail | undefined })
let pollTimer: ReturnType<typeof setTimeout> | undefined

async function pollResult() {
  clearTimeout(pollTimer)
  if (!result.visible || !result.id) return
  try {
    result.detail = await getMailMessage(result.id)
  } catch {
    return
  }
  if (result.detail.status === 'sending') pollTimer = setTimeout(pollResult, POLL_INTERVAL)
}

const failedRecipients = computed(() => result.detail?.recipients.filter((r) => r.status === 'failed') ?? [])

async function handleSend(test = false) {
  if (!commitPending()) return
  const msg = validate(test)
  if (msg) {
    ElMessage.warning(msg)
    return
  }
  if (!test) {
    const parts = [`收件人 ${form.to.length} 个`]
    if (form.cc.length) parts.push(`抄送 ${form.cc.length} 个`)
    if (form.bcc.length) parts.push(`密送 ${form.bcc.length} 个`)
    const ok = await ElMessageBox.confirm(`将以「${senderText.value}」发送给 ${parts.join('、')}，发送后无法撤回。`, '确认发送', {
      type: 'warning',
      confirmButtonText: '发送',
      cancelButtonText: '再检查一下',
    })
      .then(() => true)
      .catch(() => false)
    if (!ok) return
  }
  sending.value = true
  try {
    const input: MailInput = { ...form, subject: form.subject.trim(), test }
    const res = await sendMail(input, files.value)
    Object.assign(result, { visible: true, id: res.id, test, detail: undefined })
    pollResult()
    if (!test) {
      if (draftId.value) {
        deleteMailDraft(draftId.value).catch(() => undefined)
        draftId.value = undefined
      }
      markClean()
    }
  } finally {
    sending.value = false
  }
}

function resetForm() {
  Object.assign(form, { subject: '', format: 'markdown', content: '', to: [], cc: [], bcc: [] })
  files.value = []
  showCc.value = showBcc.value = false
  draftId.value = undefined
  markClean()
}

async function handleNew() {
  if (dirty.value) {
    const ok = await ElMessageBox.confirm('清空当前内容并新建一封邮件？', '新邮件', { type: 'warning', confirmButtonText: '新建', cancelButtonText: '取消' })
      .then(() => true)
      .catch(() => false)
    if (!ok) return
  }
  resetForm()
}

function stopPolling() {
  clearTimeout(pollTimer)
}

function closeResult(next?: 'new' | 'history') {
  result.visible = false
  stopPolling()
  if (next === 'new') resetForm()
  if (next === 'history' && router.hasRoute('mailHistory')) router.push({ name: 'mailHistory' })
}

// ---------- 草稿 ----------
const draftsVisible = ref(false)
const drafts = ref<MailDraft[]>([])
const draftsLoading = ref(false)

async function handleSaveDraft() {
  commitPending()
  if (!form.subject.trim() && !form.content.trim() && !total.value) {
    ElMessage.warning('没有可保存的内容')
    return
  }
  savingDraft.value = true
  try {
    const res = await saveMailDraft({ ...form }, draftId.value)
    draftId.value = res.id
    markClean()
    ElMessage.success(files.value.length ? '草稿已保存（附件不随草稿保存）' : '草稿已保存')
  } finally {
    savingDraft.value = false
  }
}

async function openDrafts() {
  draftsVisible.value = true
  draftsLoading.value = true
  try {
    drafts.value = await getMailDrafts()
  } finally {
    draftsLoading.value = false
  }
}

function fill(src: Pick<MailInput, 'subject' | 'format' | 'content' | 'to' | 'cc' | 'bcc'>) {
  form.subject = src.subject
  form.format = src.format
  form.content = src.content
  form.to = [...(src.to ?? [])]
  form.cc = [...(src.cc ?? [])]
  form.bcc = [...(src.bcc ?? [])]
  showCc.value = form.cc.length > 0
  showBcc.value = form.bcc.length > 0
}

async function openDraft(d: MailDraft) {
  if (dirty.value) {
    const ok = await ElMessageBox.confirm('打开草稿将替换当前未保存的内容。', '打开草稿', { type: 'warning', confirmButtonText: '打开', cancelButtonText: '取消' })
      .then(() => true)
      .catch(() => false)
    if (!ok) return
  }
  const full = await getMailDraft(d.id)
  fill({ ...full, content: full.content ?? '' })
  files.value = []
  draftId.value = full.id
  markClean()
  draftsVisible.value = false
}

async function removeDraft(d: MailDraft) {
  await deleteMailDraft(d.id)
  drafts.value = drafts.value.filter((x) => x.id !== d.id)
  if (draftId.value === d.id) draftId.value = undefined
  ElMessage.success('草稿已删除')
}

// ---------- 从发送记录复制 ----------
async function copyFromMessage(id: number) {
  const src = await getMailMessage(id)
  const pick = (kind: MailKind) => src.recipients.filter((r) => r.kind === kind).map((r) => ({ email: r.email, name: r.name, userId: r.userId }))
  fill({
    subject: src.isTest ? src.subject.replace(/^\[测试\] /, '') : src.subject,
    format: src.format,
    content: src.content,
    to: src.isTest ? [] : pick('to'),
    cc: src.isTest ? [] : pick('cc'),
    bcc: src.isTest ? [] : pick('bcc'),
  })
  const copied: File[] = []
  for (const a of src.attachments) {
    try {
      const { blob } = await downloadMailAttachment(src.id, a.id)
      copied.push(new File([blob], a.name, { type: a.contentType || 'application/octet-stream' }))
    } catch {
      ElMessage.warning(`附件「${a.name}」复制失败`)
    }
  }
  files.value = copied
  ElMessage.success('已复制为新邮件，请检查后发送')
}

onMounted(async () => {
  window.addEventListener('beforeunload', beforeUnload)
  try {
    meta.value = await getMailMeta()
  } finally {
    metaLoading.value = false
  }
  const from = Number(route.query.from)
  const draft = Number(route.query.draft)
  if (from || draft) {
    loadingSource.value = true
    try {
      if (from) await copyFromMessage(from)
      else await openDraft({ id: draft } as MailDraft)
    } finally {
      loadingSource.value = false
      router.replace({ query: {} })
    }
  }
  markClean()
})

onBeforeUnmount(() => {
  window.removeEventListener('beforeunload', beforeUnload)
  clearTimeout(previewTimer)
  clearTimeout(pollTimer)
  previewAbort?.abort()
})
</script>

<template>
  <div v-loading="loadingSource" class="compose-page">
    <el-card shadow="never" class="compose-card">
      <div class="head">
        <div class="title">写邮件<el-tag v-if="draftId" size="small" type="info" disable-transitions class="draft-tag">草稿</el-tag></div>
        <div class="head-actions">
          <el-button :icon="Document" @click="handleNew">新邮件</el-button>
          <el-button :icon="FolderOpened" @click="openDrafts">草稿箱</el-button>
        </div>
      </div>

      <el-skeleton v-if="metaLoading" :rows="1" animated />
      <el-alert v-else-if="!configured" type="warning" show-icon :closable="false" class="sender-alert">
        <template #title>
          尚未配置发件邮箱，暂时无法发送。
          <el-link v-if="canOpenConfig" type="primary" underline="always" @click="router.push({ name: 'config' })">前往「系统设置 → 系统配置 → 发件邮箱」</el-link>
          <span v-else>请联系超级管理员在「系统设置 → 系统配置 → 发件邮箱」中配置。</span>
        </template>
      </el-alert>

      <el-form label-width="64px" class="compose-form" @submit.prevent>
        <el-form-item label="发件人">
          <div class="sender">
            <span v-if="configured" class="sender-addr">{{ senderText }}</span>
            <span v-else class="muted">未配置</span>
            <el-tag size="small" type="info" disable-transitions>系统配置的发件邮箱，不可更改</el-tag>
          </div>
        </el-form-item>
        <el-form-item label="收件人">
          <RecipientInput ref="toRef" v-model="form.to" label="收件人" :taken="takenFor.to" @pick="openPicker('to')" />
          <div class="cc-toggles">
            <el-button v-if="!showCc" link type="primary" size="small" @click="showCc = true">添加抄送</el-button>
            <el-button v-if="!showBcc" link type="primary" size="small" @click="showBcc = true">添加密送</el-button>
            <span class="muted total" :class="{ over: limits && total > limits.maxRecipients }">
              合计 {{ total }}<template v-if="limits"> / {{ limits.maxRecipients }}</template> 人
            </span>
          </div>
        </el-form-item>
        <el-form-item v-if="showCc" label="抄送">
          <RecipientInput ref="ccRef" v-model="form.cc" label="抄送" :taken="takenFor.cc" @pick="openPicker('cc')" />
        </el-form-item>
        <el-form-item v-if="showBcc" label="密送">
          <RecipientInput ref="bccRef" v-model="form.bcc" label="密送" :taken="takenFor.bcc" @pick="openPicker('bcc')" />
          <div class="muted field-tip">密送地址不会出现在邮件头中，其他收件人看不到。</div>
        </el-form-item>
        <el-form-item label="主题">
          <el-input v-model="form.subject" placeholder="请输入邮件主题" :maxlength="limits?.maxSubjectRunes" show-word-limit clearable />
        </el-form-item>
        <el-form-item label="附件">
          <div class="attachments">
            <el-button size="small" :icon="Paperclip" @click="fileInput?.click()">添加附件</el-button>
            <input ref="fileInput" type="file" multiple hidden @change="addFiles" />
            <span v-if="limits" class="muted">
              {{ files.length }} / {{ limits.maxAttachments }} 个，{{ formatBytes(attachmentBytes) }} / {{ formatBytes(limits.maxAttachmentBytes) }}
            </span>
            <el-tag v-for="f in files" :key="f.name + f.size" closable disable-transitions class="file-tag" @close="removeFile(f)">
              {{ f.name }}<span class="muted">（{{ formatBytes(f.size) }}）</span>
            </el-tag>
          </div>
        </el-form-item>
      </el-form>

      <div class="editor-bar">
        <el-radio-group :model-value="form.format" size="small" @update:model-value="changeFormat">
          <el-radio-button value="markdown">Markdown</el-radio-button>
          <el-radio-button value="html">HTML</el-radio-button>
        </el-radio-group>
        <div v-if="form.format === 'markdown'" class="md-tools">
          <el-button v-for="t in MD_TOOLS" :key="t.label" size="small" text @click="insertMarkdown(t)">{{ t.label }}</el-button>
        </div>
        <span v-else class="muted">脚本、事件属性、外部样式表和 javascript: 链接会在发送时被移除，请使用行内样式</span>
        <span class="muted bytes" :class="{ over: limits && contentBytes > limits.maxContentBytes }">
          {{ formatBytes(contentBytes) }}<template v-if="limits"> / {{ formatBytes(limits.maxContentBytes) }}</template>
        </span>
      </div>

      <div class="workspace">
        <div class="pane">
          <el-input
            ref="editorRef"
            v-model="form.content"
            type="textarea"
            resize="none"
            class="editor"
            :placeholder="form.format === 'markdown' ? '# 标题\n\n用 Markdown 编写正文，右侧实时预览实际发送的效果' : '<p style=&quot;color:#333&quot;>在此编写 HTML 正文</p>'"
          />
        </div>
        <div class="pane preview-pane">
          <div class="preview-head">
            <el-radio-group v-model="previewTab" size="small">
              <el-radio-button value="html">预览</el-radio-button>
              <el-radio-button value="text">纯文本</el-radio-button>
            </el-radio-group>
            <span class="muted">
              <el-icon v-if="previewing" class="is-loading"><Refresh /></el-icon>
              与实际发送内容一致，纯文本部分会一并发送
            </span>
          </div>
          <template v-if="form.content.trim()">
            <MailFrame v-if="previewTab === 'html'" :html="previewHtml" class="preview-body" />
            <pre v-else class="text-preview preview-body">{{ previewText }}</pre>
          </template>
          <el-empty v-else description="输入正文后在此预览" :image-size="80" class="preview-body" />
        </div>
      </div>

      <div class="actions">
        <el-tooltip :disabled="canSend" content="没有发送权限，请联系管理员授予「send」按钮" placement="top">
          <span>
            <el-button type="primary" :icon="Promotion" :loading="sending" :disabled="!configured || !canSend" @click="handleSend(false)">发送</el-button>
          </span>
        </el-tooltip>
        <el-tooltip :content="meta?.selfEmail ? `只发送到 ${meta.selfEmail}，主题前加「[测试] 」` : '您的账号未填写邮箱'" placement="top">
          <span>
            <el-button :icon="Position" :loading="sending" :disabled="!configured || !canSend || !meta?.selfEmail" @click="handleSend(true)">发送测试邮件给自己</el-button>
          </span>
        </el-tooltip>
        <el-button :loading="savingDraft" @click="handleSaveDraft">{{ draftId ? '保存草稿' : '存为草稿' }}</el-button>
        <span v-if="dirty" class="muted">有未保存的修改</span>
        <span v-if="limits" class="muted limit-tip">每分钟最多发送 {{ limits.sendsPerMinute }} 封，每小时最多 {{ limits.recipientsPerHour }} 个收件人</span>
      </div>
    </el-card>

    <RecipientPicker ref="pickerRef" @confirm="onPicked" />

    <el-drawer v-model="draftsVisible" title="草稿箱" size="420px">
      <div v-loading="draftsLoading">
        <el-empty v-if="!drafts.length && !draftsLoading" description="暂无草稿" />
        <div v-for="d in drafts" :key="d.id" class="draft-item" :class="{ active: d.id === draftId }" @click="openDraft(d)">
          <div class="draft-title">{{ d.subject || '（无主题）' }}</div>
          <div class="muted">
            {{ d.format === 'html' ? 'HTML' : 'Markdown' }} · {{ d.to.length + d.cc.length + d.bcc.length }} 个收件人 · {{ formatDateTime(d.updatedAt) }}
          </div>
          <el-popconfirm title="确定删除该草稿？" @confirm="removeDraft(d)">
            <template #reference>
              <el-button class="draft-del" link type="danger" :icon="Delete" @click.stop />
            </template>
          </el-popconfirm>
        </div>
      </div>
    </el-drawer>

    <el-dialog v-model="result.visible" :title="result.test ? '测试邮件' : '发送结果'" width="520px" :close-on-click-modal="false" @closed="stopPolling">
      <div v-if="!result.detail || result.detail.status === 'sending'" class="result-sending">
        <el-icon class="is-loading" :size="28"><Refresh /></el-icon>
        <div>正在通过 {{ senderText }} 发送…</div>
        <div class="muted">可以关闭此窗口，稍后在「发送记录」中查看结果</div>
      </div>
      <template v-else>
        <el-result
          :icon="result.detail.status === 'success' ? 'success' : result.detail.status === 'partial' ? 'warning' : 'error'"
          :title="MAIL_STATUS[result.detail.status].label"
          :sub-title="`共 ${result.detail.total} 个收件人：成功 ${result.detail.successCount}，失败 ${result.detail.failCount}`"
        />
        <el-alert v-if="result.detail.error" type="error" :closable="false" :title="result.detail.error" class="result-error" />
        <el-table v-if="failedRecipients.length" :data="failedRecipients" size="small" max-height="200">
          <el-table-column label="类型" width="70">
            <template #default="{ row }">{{ MAIL_KIND_LABEL[row.kind as MailKind] }}</template>
          </el-table-column>
          <el-table-column prop="email" label="地址" min-width="160" />
          <el-table-column prop="error" label="原因" min-width="180" show-overflow-tooltip />
        </el-table>
      </template>
      <template #footer>
        <el-button v-if="router.hasRoute('mailHistory')" @click="closeResult('history')">查看发送记录</el-button>
        <el-button v-if="!result.test" type="primary" @click="closeResult('new')">写新邮件</el-button>
        <el-button v-else type="primary" @click="closeResult()">继续编辑</el-button>
      </template>
    </el-dialog>
  </div>
</template>

<style scoped>
.compose-card {
  border: none;
}

.head {
  display: flex;
  justify-content: space-between;
  align-items: center;
  margin-bottom: 12px;
}

.title {
  font-size: 15px;
  font-weight: 600;
  display: flex;
  align-items: center;
  gap: 8px;
}

.sender-alert {
  margin-bottom: 12px;
}

.compose-form :deep(.el-form-item) {
  margin-bottom: 12px;
}

.sender {
  display: flex;
  align-items: center;
  gap: 8px;
}

.sender-addr {
  font-weight: 500;
}

.muted {
  font-size: 12px;
  color: var(--el-text-color-secondary);
}

.over {
  color: var(--el-color-danger);
}

.cc-toggles {
  display: flex;
  align-items: center;
  gap: 4px;
  width: 100%;
  margin-top: 2px;
}

.cc-toggles .total {
  margin-left: auto;
}

.field-tip {
  margin-top: 2px;
}

.attachments {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 8px;
}

.file-tag {
  max-width: 320px;
}

.editor-bar {
  display: flex;
  align-items: center;
  gap: 12px;
  margin: 4px 0 8px;
  flex-wrap: wrap;
}

.md-tools {
  display: flex;
  flex-wrap: wrap;
}

.md-tools .el-button + .el-button {
  margin-left: 0;
}

.bytes {
  margin-left: auto;
}

.workspace {
  display: grid;
  grid-template-columns: 1fr 1fr;
  gap: 12px;
  height: calc(100vh - 480px);
  min-height: 420px;
}

.pane {
  display: flex;
  flex-direction: column;
  min-width: 0;
  min-height: 0;
}

.editor,
.editor :deep(.el-textarea__inner) {
  height: 100%;
}

.editor :deep(.el-textarea__inner) {
  font-family: Menlo, Consolas, 'Courier New', monospace;
  font-size: 13px;
  line-height: 1.6;
}

.preview-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  margin-bottom: 6px;
  gap: 8px;
}

.preview-body {
  flex: 1;
  min-height: 0;
}

.text-preview {
  margin: 0;
  padding: 12px;
  overflow: auto;
  white-space: pre-wrap;
  word-break: break-word;
  font-size: 13px;
  border: 1px solid var(--el-border-color-lighter);
  border-radius: 6px;
  background: var(--el-fill-color-lighter);
}

.actions {
  display: flex;
  align-items: center;
  gap: 12px;
  margin-top: 12px;
  flex-wrap: wrap;
}

.actions .el-button + .el-button {
  margin-left: 0;
}

.limit-tip {
  margin-left: auto;
}

.draft-item {
  position: relative;
  padding: 10px 36px 10px 12px;
  border-radius: 6px;
  cursor: pointer;
  margin-bottom: 4px;
}

.draft-item:hover {
  background: var(--el-fill-color-light);
}

.draft-item.active {
  background: var(--el-color-primary-light-9);
}

.draft-title {
  font-weight: 500;
  margin-bottom: 2px;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.draft-del {
  position: absolute;
  right: 8px;
  top: 50%;
  transform: translateY(-50%);
}

.result-sending {
  display: flex;
  flex-direction: column;
  align-items: center;
  gap: 8px;
  padding: 24px 0;
}

.result-error {
  margin-bottom: 8px;
}

@media (max-width: 1200px) {
  .workspace {
    grid-template-columns: 1fr;
    height: auto;
  }

  .pane {
    height: 420px;
  }
}
</style>
