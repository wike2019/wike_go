<script setup lang="ts">
import { computed, onBeforeUnmount, ref, useTemplateRef } from 'vue'
import { ElMessage, ElMessageBox, type UploadFile, type UploadInstance } from 'element-plus'
import { UploadFilled, Warning } from '@element-plus/icons-vue'
import {
  confirmKbDraft,
  discardKbDraft,
  getKbDraft,
  getKbDraftChunks,
  getKbDraftFile,
  getKbMetadataOptions,
  rechunkKbDraft,
  redescribeKbImage,
  saveKbDraftMetadata,
  saveKbImage,
  uploadKbFile,
} from '@/api/knowledge'
import {
  KB_DRAFT_STATUS,
  cloneMetadata,
  emptyMetadata,
  type KbChunk,
  type KbChunkOptions,
  type KbDraft,
  type KbDraftItem,
  type KbFileView,
  type KbImageView,
  type KbMetadata,
  type KbMetadataOptions,
  type KnowledgeBase,
} from '@/types/knowledge'
import FilePreview from './FilePreview.vue'
import MetadataForm from './MetadataForm.vue'

const emit = defineEmits<{ confirmed: [] }>()

const POLL_INTERVAL = 1500
const MAX_MD = 10 << 20
const MAX_ZIP = 100 << 20

const visible = ref(false)
const kb = ref<KnowledgeBase>()
/** 上传新版本时的目标文档 */
const target = ref<{ id: number; name: string }>()
const file = ref<File>()
const options = ref<KbChunkOptions>({ maxChars: 800, overlap: 100, splitLevel: 3 })
const note = ref('')
const uploading = ref(false)
const progress = ref(0)
const uploadRef = useTemplateRef<UploadInstance>('uploadRef')

const draft = ref<KbDraft>()
const selectedIds = ref<number[]>([])
const currentId = ref<number>()
const chunks = ref<KbChunk[]>([])
const preview = ref<KbFileView>()
const previewLoading = ref(false)
const detailTab = ref<'preview' | 'metadata'>('preview')
const metadata = ref<KbMetadata>(emptyMetadata())
const metaOptions = ref<KbMetadataOptions>()
const savingMeta = ref(false)
const confirming = ref(false)
const rechunking = ref(false)

let pollTimer: ReturnType<typeof setTimeout> | undefined
let closed = true

const parsing = computed(() => draft.value?.upload.status === 'parsing')
const items = computed(() => draft.value?.items ?? [])
const current = computed(() => items.value.find((i) => i.id === currentId.value))
const okItems = computed(() => items.value.filter((i) => i.status === 'ok'))
const title = computed(() => (target.value ? `上传新版本：${target.value.name}` : `上传文档到「${kb.value?.name ?? ''}」`))

function open(base: KnowledgeBase, doc?: { id: number; name: string }) {
  kb.value = base
  target.value = doc
  file.value = undefined
  note.value = ''
  progress.value = 0
  draft.value = undefined
  selectedIds.value = []
  currentId.value = undefined
  chunks.value = []
  preview.value = undefined
  detailTab.value = 'preview'
  options.value = { maxChars: base.settings.chunkMaxChars, overlap: base.settings.chunkOverlap, splitLevel: base.settings.splitLevel }
  closed = false
  visible.value = true
  getKbMetadataOptions(base.id)
    .then((o) => (metaOptions.value = o))
    .catch(() => undefined)
}

function handleFileChange(f: UploadFile) {
  const raw = f.raw
  if (!raw) return
  const name = raw.name.toLowerCase()
  const isZip = name.endsWith('.zip')
  if (!name.endsWith('.md') && !name.endsWith('.markdown') && !isZip) {
    ElMessage.warning('只支持 .md 文件，或包含 md 和图片的 .zip 压缩包')
    uploadRef.value?.clearFiles()
    return
  }
  if (target.value && isZip) {
    ElMessage.warning('上传新版本只支持单个 md 文件')
    uploadRef.value?.clearFiles()
    return
  }
  if (raw.size > (isZip ? MAX_ZIP : MAX_MD)) {
    ElMessage.warning(isZip ? 'zip 不能超过 100MB' : 'md 文件不能超过 10MB')
    uploadRef.value?.clearFiles()
    return
  }
  file.value = raw
}

async function handleUpload() {
  if (!kb.value || !file.value) {
    ElMessage.warning('请选择文件')
    return
  }
  uploading.value = true
  progress.value = 0
  try {
    const t = target.value ? { docId: target.value.id } : { kbId: kb.value.id }
    const up = await uploadKbFile(t, { file: file.value, options: options.value, note: note.value }, (p) => (progress.value = p))
    draft.value = { upload: up, items: [] }
    poll()
  } finally {
    uploading.value = false
  }
}

function stopPoll() {
  clearTimeout(pollTimer)
  pollTimer = undefined
}

async function poll() {
  stopPoll()
  if (!draft.value || closed) return
  try {
    const d = await getKbDraft(draft.value.upload.id)
    if (closed) return
    const wasParsing = parsing.value
    draft.value = d
    if (d.upload.status === 'parsing') {
      pollTimer = setTimeout(poll, POLL_INTERVAL)
      return
    }
    if (wasParsing) onParsed()
  } catch {
    if (!closed) pollTimer = setTimeout(poll, POLL_INTERVAL * 3)
  }
}

function onParsed() {
  options.value = { ...draft.value!.upload.options }
  selectedIds.value = okItems.value.map((i) => i.id)
  const keep = items.value.find((i) => i.id === currentId.value) ?? items.value[0]
  if (keep) selectItem(keep)
}

async function selectItem(item: KbDraftItem) {
  if (!draft.value) return
  currentId.value = item.id
  metadata.value = cloneMetadata(item.metadata)
  chunks.value = []
  preview.value = undefined
  if (!item.chunkCount && item.status === 'failed') return
  previewLoading.value = true
  const uploadId = draft.value.upload.id
  try {
    const [c, f] = await Promise.all([getKbDraftChunks(uploadId, item.id), getKbDraftFile(uploadId, item.id).catch(() => undefined)])
    if (currentId.value !== item.id) return
    chunks.value = c
    preview.value = f
  } finally {
    previewLoading.value = false
  }
}

async function handleSaveMetadata() {
  if (!draft.value || !current.value) return
  savingMeta.value = true
  try {
    const updated = await saveKbDraftMetadata(draft.value.upload.id, current.value.id, metadata.value)
    const idx = draft.value.items.findIndex((i) => i.id === updated.id)
    if (idx >= 0) draft.value.items[idx] = { ...draft.value.items[idx], ...updated }
    if (updated.metaErrors && Object.keys(updated.metaErrors).length) {
      ElMessage.warning('元数据有误，请按提示修改')
      return
    }
    if (updated.status === 'ok' && !selectedIds.value.includes(updated.id)) selectedIds.value.push(updated.id)
    ElMessage.success('已保存')
    chunks.value = await getKbDraftChunks(draft.value.upload.id, updated.id)
  } finally {
    savingMeta.value = false
  }
}

async function handleRechunk() {
  if (!draft.value) return
  if (options.value.overlap >= options.value.maxChars / 2) {
    ElMessage.warning('重叠长度需小于切片长度的一半')
    return
  }
  rechunking.value = true
  try {
    await rechunkKbDraft(draft.value.upload.id, options.value)
    draft.value.upload.status = 'parsing'
    poll()
  } finally {
    rechunking.value = false
  }
}

const imageDialog = ref(false)
const imageForm = ref({ id: 0, summary: '', description: '' })
const savingImage = ref(false)

function handleEditImage(img: KbImageView) {
  imageForm.value = { id: img.imageId, summary: img.summary ?? '', description: img.description ?? '' }
  imageDialog.value = true
}

async function handleSaveImage() {
  if (!draft.value) return
  if (!imageForm.value.description.trim()) {
    ElMessage.warning('请填写图片描述')
    return
  }
  savingImage.value = true
  try {
    await saveKbImage(imageForm.value.id, { ...imageForm.value, uploadId: draft.value.upload.id })
    imageDialog.value = false
    ElMessage.success('已保存，正在重新切片')
    draft.value.upload.status = 'parsing'
    poll()
  } finally {
    savingImage.value = false
  }
}

async function handleRedescribe(img: KbImageView) {
  if (!draft.value) return
  await redescribeKbImage(img.imageId, draft.value.upload.id)
  ElMessage.success('已开始重新识别')
  draft.value.upload.status = 'parsing'
  poll()
}

async function handleConfirm() {
  if (!draft.value) return
  const ids = selectedIds.value.filter((id) => okItems.value.some((i) => i.id === id))
  if (!ids.length) {
    ElMessage.warning('请选择可入库的文件')
    return
  }
  confirming.value = true
  try {
    const results = await confirmKbDraft(draft.value.upload.id, ids)
    const failed = results.filter((r) => !r.ok)
    const okCount = results.length - failed.length
    if (failed.length) {
      await ElMessageBox.alert(
        failed.map((r) => `${r.path}：${r.error}`).join('\n'),
        `${okCount} 个文件已入库，${failed.length} 个失败`,
        { type: 'warning', customStyle: { whiteSpace: 'pre-wrap' } },
      ).catch(() => undefined)
    } else {
      ElMessage.success(`${okCount} 个文件已入库，建索引完成后可检索`)
    }
    if (okCount) {
      draft.value = undefined
      visible.value = false
      emit('confirmed')
    }
  } finally {
    confirming.value = false
  }
}

async function beforeClose(done: () => void) {
  if (uploading.value) {
    ElMessage.warning('正在上传，请稍候')
    return
  }
  if (draft.value && draft.value.upload.status !== 'confirmed') {
    const ok = await ElMessageBox.confirm('关闭后本次上传的解析结果将被丢弃，确定关闭吗？', '提示', {
      type: 'warning',
      confirmButtonText: '丢弃',
      cancelButtonText: '继续编辑',
    })
      .then(() => true)
      .catch(() => false)
    if (!ok) return
  }
  done()
}

function handleClosed() {
  closed = true
  stopPoll()
  const d = draft.value
  draft.value = undefined
  if (d && d.upload.status !== 'confirmed' && d.upload.status !== 'parsing') {
    discardKbDraft(d.upload.id).catch(() => undefined)
  }
}

function toggleItem(id: number, checked: boolean) {
  selectedIds.value = checked ? [...selectedIds.value, id] : selectedIds.value.filter((x) => x !== id)
}

onBeforeUnmount(() => {
  closed = true
  stopPoll()
})

defineExpose({ open })
</script>

<template>
  <el-dialog
    v-model="visible"
    :title="title"
    width="92%"
    top="3vh"
    class="kb-upload-dialog"
    :close-on-click-modal="false"
    :before-close="beforeClose"
    destroy-on-close
    @closed="handleClosed"
  >
    <!-- 选择文件 -->
    <div v-if="!draft" class="select-step">
      <el-upload
        ref="uploadRef"
        drag
        :auto-upload="false"
        :limit="1"
        :accept="target ? '.md,.markdown' : '.md,.markdown,.zip'"
        :on-change="handleFileChange"
        :on-remove="() => (file = undefined)"
        :on-exceed="() => ElMessage.warning('一次只能上传一个文件，多个文档请打包成 zip')"
      >
        <el-icon class="el-icon--upload"><UploadFilled /></el-icon>
        <div class="el-upload__text">拖拽文件到此处，或<em>点击选择</em></div>
        <template #tip>
          <div class="upload-tip">
            <template v-if="target">上传 md 文件作为「{{ target.name }}」的新版本，入库后旧版本自动归档，不再被检索。</template>
            <template v-else>
              支持单个 .md（≤10MB），或包含多个 md 及其引用图片的 .zip（≤100MB）。md 中可用 front matter 填写元数据；
              与已有文档同名的请使用「上传新版本」。
            </template>
          </div>
        </template>
      </el-upload>
      <el-form label-width="100px" class="options-form">
        <el-form-item label="切片长度">
          <el-input-number v-model="options.maxChars" :min="200" :max="4000" :step="100" />
          <span class="unit">字符</span>
          <span class="label-gap">重叠</span>
          <el-input-number v-model="options.overlap" :min="0" :max="1999" :step="50" />
          <span class="label-gap">按</span>
          <el-select v-model="options.splitLevel" style="width: 150px">
            <el-option v-for="n in 6" :key="n" :value="n" :label="`${n} 级及以上标题`" />
          </el-select>
          <span class="unit">切分</span>
        </el-form-item>
        <el-form-item v-if="target" label="版本说明">
          <el-input v-model="note" maxlength="200" placeholder="选填，如：更新退款时效" />
        </el-form-item>
        <el-form-item>
          <el-button type="primary" :loading="uploading" :disabled="!file" @click="handleUpload">上传并解析</el-button>
          <el-progress v-if="uploading" :percentage="progress" class="progress" />
        </el-form-item>
      </el-form>
    </div>

    <!-- 解析结果 -->
    <div v-else class="draft-step">
      <div class="draft-bar">
        <span class="file-name">{{ draft.upload.fileName }}</span>
        <el-tag v-if="parsing" type="warning" disable-transitions>解析中…</el-tag>
        <el-tag v-else-if="draft.upload.status === 'failed'" type="danger" disable-transitions>解析失败</el-tag>
        <el-tag v-else type="success" disable-transitions>{{ items.length }} 个文件，{{ okItems.length }} 个可入库</el-tag>
        <span class="spacer" />
        <span class="unit">切片长度</span>
        <el-input-number v-model="options.maxChars" size="small" :min="200" :max="4000" :step="100" :disabled="parsing" />
        <span class="unit">重叠</span>
        <el-input-number v-model="options.overlap" size="small" :min="0" :max="1999" :step="50" :disabled="parsing" />
        <el-select v-model="options.splitLevel" size="small" style="width: 130px" :disabled="parsing">
          <el-option v-for="n in 6" :key="n" :value="n" :label="`${n} 级及以上标题`" />
        </el-select>
        <el-button size="small" :loading="rechunking" :disabled="parsing" @click="handleRechunk">重新切片</el-button>
      </div>
      <el-alert v-if="draft.upload.status === 'failed'" type="error" :title="draft.upload.error || '解析失败'" :closable="false" show-icon />

      <div v-loading="parsing && !items.length" element-loading-text="正在解析文档和识别图片…" class="draft-body">
        <el-scrollbar class="item-list">
          <div v-for="it in items" :key="it.id" class="item" :class="{ active: it.id === currentId }" @click="selectItem(it)">
            <el-checkbox
              :model-value="selectedIds.includes(it.id)"
              :disabled="it.status !== 'ok' || parsing"
              @click.stop
              @change="(v: unknown) => toggleItem(it.id, v === true)"
            />
            <div class="item-main">
              <div class="item-path" :title="it.path">{{ it.path }}</div>
              <div class="item-meta">
                <el-tag size="small" :type="KB_DRAFT_STATUS[it.status].type" disable-transitions>{{ KB_DRAFT_STATUS[it.status].label }}</el-tag>
                <span>{{ it.chunkCount }} 个切片</span>
                <el-tooltip v-if="it.warnings?.length" placement="top" :content="it.warnings.join('\n')" popper-class="kb-pre-tooltip">
                  <span class="warn"><el-icon><Warning /></el-icon>{{ it.warnings.length }}</span>
                </el-tooltip>
              </div>
              <div v-if="it.message && it.status !== 'ok'" class="item-msg">{{ it.message }}</div>
            </div>
          </div>
        </el-scrollbar>

        <div class="item-detail">
          <template v-if="current">
            <el-tabs v-model="detailTab" class="detail-tabs">
              <el-tab-pane label="切片与原文" name="preview" />
              <el-tab-pane name="metadata">
                <template #label>
                  元数据
                  <el-badge v-if="current.metaErrors && Object.keys(current.metaErrors).length" is-dot type="danger" />
                </template>
              </el-tab-pane>
            </el-tabs>
            <div v-if="current.warnings?.length && detailTab === 'preview'" class="warnings">
              <div v-for="w in current.warnings" :key="w">· {{ w }}</div>
            </div>
            <FilePreview
              v-show="detailTab === 'preview'"
              :chunks="chunks"
              :file="preview"
              :loading="previewLoading"
              :editable-images="!parsing"
              class="preview"
              @edit-image="handleEditImage"
              @redescribe-image="handleRedescribe"
            />
            <el-scrollbar v-show="detailTab === 'metadata'" class="meta-pane">
              <MetadataForm v-model="metadata" :options="metaOptions" :errors="current.metaErrors" :disabled="parsing || current.status === 'failed'" />
              <div class="meta-actions">
                <el-button type="primary" :loading="savingMeta" :disabled="parsing || current.status === 'failed'" @click="handleSaveMetadata">
                  保存元数据
                </el-button>
              </div>
            </el-scrollbar>
          </template>
          <el-empty v-else-if="!parsing" description="选择左侧文件查看解析结果" />
        </div>
      </div>
    </div>

    <template #footer>
      <template v-if="draft">
        <span class="footer-tip">已选 {{ selectedIds.length }} 个文件</span>
        <el-button @click="visible = false">取消</el-button>
        <el-button type="primary" :loading="confirming" :disabled="parsing || !selectedIds.length" @click="handleConfirm">确认入库</el-button>
      </template>
    </template>

    <el-dialog v-model="imageDialog" title="修改图片描述" width="560px" append-to-body>
      <el-form label-width="70px">
        <el-form-item label="概要">
          <el-input v-model="imageForm.summary" maxlength="60" show-word-limit placeholder="一句话概括，显示在正文切片中" />
        </el-form-item>
        <el-form-item label="描述">
          <el-input v-model="imageForm.description" type="textarea" :rows="8" maxlength="4000" show-word-limit />
        </el-form-item>
        <el-form-item>
          <el-text type="info" size="small">同一知识库中引用这张图片的文档共用此描述；保存后会重新切片</el-text>
        </el-form-item>
      </el-form>
      <template #footer>
        <el-button @click="imageDialog = false">取消</el-button>
        <el-button type="primary" :loading="savingImage" @click="handleSaveImage">保存</el-button>
      </template>
    </el-dialog>
  </el-dialog>
</template>

<style scoped>
.select-step {
  max-width: 760px;
  margin: 0 auto;
}

.upload-tip {
  color: var(--el-text-color-secondary);
  font-size: 12px;
  line-height: 1.6;
  margin-top: 6px;
}

.options-form {
  margin-top: 16px;
}

.unit,
.label-gap {
  margin: 0 8px;
  color: var(--el-text-color-secondary);
  font-size: 12px;
}

.progress {
  width: 240px;
  margin-left: 12px;
}

.draft-step {
  display: flex;
  flex-direction: column;
  gap: 8px;
  height: 76vh;
}

.draft-bar {
  display: flex;
  align-items: center;
  gap: 8px;
  flex-wrap: wrap;
}

.file-name {
  font-weight: 600;
}

.spacer {
  flex: 1;
}

.draft-body {
  display: flex;
  gap: 12px;
  flex: 1;
  min-height: 0;
}

.item-list {
  width: 300px;
  flex-shrink: 0;
  border: 1px solid var(--el-border-color-lighter);
  border-radius: 6px;
}

.item {
  display: flex;
  gap: 8px;
  padding: 8px 10px;
  border-bottom: 1px solid var(--el-border-color-lighter);
  cursor: pointer;
}

.item:hover {
  background: var(--el-fill-color-light);
}

.item.active {
  background: var(--el-color-primary-light-9);
}

.item-main {
  flex: 1;
  min-width: 0;
}

.item-path {
  font-size: 13px;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.item-meta {
  display: flex;
  align-items: center;
  gap: 6px;
  margin-top: 4px;
  font-size: 12px;
  color: var(--el-text-color-secondary);
}

.warn {
  display: inline-flex;
  align-items: center;
  gap: 2px;
  color: var(--el-color-warning);
}

.item-msg {
  margin-top: 4px;
  font-size: 12px;
  color: var(--el-color-danger);
  line-height: 1.5;
}

.item-detail {
  flex: 1;
  min-width: 0;
  display: flex;
  flex-direction: column;
}

.detail-tabs :deep(.el-tabs__header) {
  margin-bottom: 8px;
}

.warnings {
  font-size: 12px;
  color: var(--el-color-warning-dark-2);
  background: var(--el-color-warning-light-9);
  border-radius: 4px;
  padding: 6px 10px;
  margin-bottom: 8px;
  max-height: 80px;
  overflow: auto;
}

.preview {
  flex: 1;
  min-height: 0;
}

.meta-pane {
  flex: 1;
  min-height: 0;
  max-width: 720px;
}

.meta-actions {
  padding-left: 90px;
  padding-bottom: 12px;
}

.footer-tip {
  margin-right: 12px;
  color: var(--el-text-color-secondary);
  font-size: 13px;
}
</style>

<style>
.kb-pre-tooltip {
  white-space: pre-wrap;
  max-width: 480px;
}
</style>
