<script setup lang="ts">
import { computed, onBeforeUnmount, ref } from 'vue'
import { ElMessage, ElMessageBox } from 'element-plus'
import { Delete, RefreshRight, Upload } from '@element-plus/icons-vue'
import {
  deleteKbDocument,
  getKbDocument,
  getKbMetadataOptions,
  getKbVersionChunks,
  getKbVersionFile,
  retryKbDocument,
  saveKbDocumentMetadata,
  setKbDocumentEnabled,
} from '@/api/knowledge'
import { formatDateTime } from '@/types/operationLog'
import {
  KB_DOC_STATUS,
  KB_VERSION_STATUS,
  cloneMetadata,
  emptyMetadata,
  type KbChunk,
  type KbDocDetail,
  type KbFileView,
  type KbMetadata,
  type KbMetadataOptions,
  type KnowledgeBase,
} from '@/types/knowledge'
import FilePreview from './FilePreview.vue'
import MetadataForm from './MetadataForm.vue'

const props = defineProps<{ canEdit: boolean; canDelete: boolean }>()
const emit = defineEmits<{ changed: []; uploadVersion: [kb: KnowledgeBase, doc: { id: number; name: string }] }>()

const POLL_INTERVAL = 3000

const visible = ref(false)
const kb = ref<KnowledgeBase>()
const docId = ref(0)
const detail = ref<KbDocDetail>()
const loading = ref(false)
const tab = ref<'preview' | 'metadata' | 'versions'>('preview')
const version = ref(0)
const chunks = ref<KbChunk[]>([])
const file = ref<KbFileView>()
const previewLoading = ref(false)
const metadata = ref<KbMetadata>(emptyMetadata())
const metaOptions = ref<KbMetadataOptions>()
const savingMeta = ref(false)
const toggling = ref(false)

let pollTimer: ReturnType<typeof setTimeout> | undefined

const doc = computed(() => detail.value?.document)
const manage = computed(() => !!kb.value?.canManage)
const building = computed(() => detail.value?.versions.some((v) => v.status === 'building') ?? false)
/** 比当前版本新、建索引失败且可重试的版本；版本按从新到旧排列 */
const failedVersion = computed(() => {
  if (!doc.value || doc.value.buildingVersion) return undefined
  const latest = detail.value?.versions.find((v) => v.version > doc.value!.activeVersion)
  return latest?.status === 'failed' ? latest : undefined
})

function open(base: KnowledgeBase, id: number) {
  kb.value = base
  docId.value = id
  detail.value = undefined
  tab.value = 'preview'
  version.value = 0
  visible.value = true
  load(true)
  getKbMetadataOptions(base.id)
    .then((o) => (metaOptions.value = o))
    .catch(() => undefined)
}

async function load(resetVersion = false) {
  clearTimeout(pollTimer)
  loading.value = !detail.value
  try {
    const d = await getKbDocument(docId.value)
    if (!visible.value) return
    const prevBuilding = building.value
    detail.value = d
    metadata.value = cloneMetadata(d.metadata)
    const target = d.document.activeVersion || d.document.buildingVersion || d.versions[0]?.version || 0
    if (resetVersion || (prevBuilding && !building.value) || !d.versions.some((v) => v.version === version.value)) {
      if (target) selectVersion(target)
    }
    if (prevBuilding && !building.value) emit('changed')
    if (building.value) pollTimer = setTimeout(() => load(), POLL_INTERVAL)
  } finally {
    loading.value = false
  }
}

async function selectVersion(v: number) {
  version.value = v
  chunks.value = []
  file.value = undefined
  previewLoading.value = true
  try {
    const [c, f] = await Promise.all([getKbVersionChunks(docId.value, v), getKbVersionFile(docId.value, v).catch(() => undefined)])
    if (version.value !== v) return
    chunks.value = c
    file.value = f
  } finally {
    previewLoading.value = false
  }
}

async function handleSaveMetadata() {
  savingMeta.value = true
  try {
    await saveKbDocumentMetadata(docId.value, metadata.value)
    ElMessage.success('已生成新版本，建索引完成后生效')
    tab.value = 'versions'
    await load()
    emit('changed')
  } finally {
    savingMeta.value = false
  }
}

async function handleToggle(enabled: boolean) {
  if (!doc.value) return
  toggling.value = true
  try {
    await setKbDocumentEnabled(docId.value, enabled)
    doc.value.enabled = enabled
    ElMessage.success(enabled ? '已启用' : '已停用，问答时不再检索该文档')
    emit('changed')
  } finally {
    toggling.value = false
  }
}

async function handleRetry() {
  await retryKbDocument(docId.value)
  ElMessage.success('已重新开始建索引')
  await load()
  emit('changed')
}

async function handleDelete() {
  if (!doc.value) return
  const ok = await ElMessageBox.confirm(`确定删除文档「${doc.value.name}」及其全部版本吗？删除后不可恢复。`, '提示', {
    type: 'warning',
    confirmButtonText: '删除',
    cancelButtonText: '取消',
  })
    .then(() => true)
    .catch(() => false)
  if (!ok) return
  await deleteKbDocument(docId.value)
  ElMessage.success('删除成功')
  visible.value = false
  emit('changed')
}

function handleUploadVersion() {
  if (!kb.value || !doc.value) return
  emit('uploadVersion', kb.value, { id: doc.value.id, name: doc.value.name })
}

function handleClosed() {
  clearTimeout(pollTimer)
  detail.value = undefined
}

onBeforeUnmount(() => clearTimeout(pollTimer))

defineExpose({ open, reload: () => load() })
</script>

<template>
  <el-drawer v-model="visible" size="85%" :title="doc?.name ?? '文档详情'" destroy-on-close @closed="handleClosed">
    <div v-loading="loading" class="doc-drawer">
      <template v-if="doc && detail">
        <div class="doc-head">
          <el-tag :type="KB_DOC_STATUS[doc.status].type" disable-transitions>{{ KB_DOC_STATUS[doc.status].label }}</el-tag>
          <el-tag v-if="building" type="warning" disable-transitions>v{{ doc.buildingVersion }} 建索引中…</el-tag>
          <span class="head-meta">当前版本 v{{ doc.activeVersion || '-' }} · {{ doc.chunkCount }} 个切片 · {{ doc.imageCount }} 张图片</span>
          <span class="head-meta">更新于 {{ formatDateTime(doc.updatedAt) }}</span>
          <span class="spacer" />
          <template v-if="manage">
            <el-switch
              v-if="props.canEdit"
              :model-value="doc.enabled"
              :loading="toggling"
              inline-prompt
              active-text="启用"
              inactive-text="停用"
              @change="(v: string | number | boolean) => handleToggle(v === true)"
            />
            <el-button v-if="props.canEdit" :icon="Upload" :disabled="building" @click="handleUploadVersion">上传新版本</el-button>
            <el-button v-if="props.canEdit && failedVersion" type="warning" :icon="RefreshRight" @click="handleRetry">重试建索引</el-button>
            <el-button v-if="props.canDelete" type="danger" plain :icon="Delete" @click="handleDelete">删除</el-button>
          </template>
        </div>
        <el-alert v-if="failedVersion" type="error" :closable="false" show-icon :title="`v${failedVersion.version} 建索引失败：${failedVersion.error || doc.error}`" />

        <el-tabs v-model="tab" class="doc-tabs">
          <el-tab-pane label="切片与原文" name="preview" />
          <el-tab-pane label="元数据" name="metadata" />
          <el-tab-pane :label="`版本（${detail.versions.length}）`" name="versions" />
        </el-tabs>

        <div v-show="tab === 'preview'" class="preview-wrap">
          <div class="version-bar">
            <span class="head-meta">查看版本</span>
            <el-select :model-value="version" style="width: 220px" @change="selectVersion">
              <el-option
                v-for="v in detail.versions"
                :key="v.version"
                :value="v.version"
                :label="`v${v.version} · ${KB_VERSION_STATUS[v.status].label}`"
              />
            </el-select>
            <span v-if="version && version !== doc.activeVersion" class="head-meta warn">非当前版本，不会被检索</span>
          </div>
          <FilePreview :chunks="chunks" :file="file" :loading="previewLoading" class="preview" />
        </div>

        <el-scrollbar v-show="tab === 'metadata'" class="meta-pane">
          <MetadataForm v-model="metadata" :options="metaOptions" :disabled="!manage || !props.canEdit || building" />
          <div v-if="manage && props.canEdit" class="meta-actions">
            <el-button type="primary" :loading="savingMeta" :disabled="building" @click="handleSaveMetadata">保存（生成新版本）</el-button>
            <el-text type="info" size="small" class="meta-tip">修改元数据会基于当前正文生成新版本并重建索引，完成后自动切换</el-text>
          </div>
        </el-scrollbar>

        <el-table v-show="tab === 'versions'" :data="detail.versions" row-key="id" class="version-table">
          <el-table-column label="版本" width="80">
            <template #default="{ row }">v{{ row.version }}</template>
          </el-table-column>
          <el-table-column label="状态" width="110">
            <template #default="{ row }">
              <el-tag :type="KB_VERSION_STATUS[row.status as keyof typeof KB_VERSION_STATUS].type" size="small" disable-transitions>
                {{ KB_VERSION_STATUS[row.status as keyof typeof KB_VERSION_STATUS].label }}
              </el-tag>
            </template>
          </el-table-column>
          <el-table-column label="来源" width="110">
            <template #default="{ row }">{{ row.source === 'metadata' ? '修改元数据' : '上传' }}</template>
          </el-table-column>
          <el-table-column prop="fileName" label="文件名" min-width="160" show-overflow-tooltip />
          <el-table-column label="标题" min-width="160" show-overflow-tooltip>
            <template #default="{ row }">{{ row.metadata?.title }}</template>
          </el-table-column>
          <el-table-column prop="chunkCount" label="切片" width="70" />
          <el-table-column label="创建时间" width="170">
            <template #default="{ row }">{{ formatDateTime(row.createdAt) }}</template>
          </el-table-column>
          <el-table-column label="生效时间" width="170">
            <template #default="{ row }">{{ row.activatedAt ? formatDateTime(row.activatedAt) : '—' }}</template>
          </el-table-column>
          <el-table-column prop="error" label="错误" min-width="160" show-overflow-tooltip />
          <el-table-column label="操作" width="90" fixed="right">
            <template #default="{ row }">
              <el-button
                link
                type="primary"
                @click="
                  () => {
                    tab = 'preview'
                    selectVersion(row.version)
                  }
                "
              >
                查看
              </el-button>
            </template>
          </el-table-column>
        </el-table>
      </template>
    </div>
  </el-drawer>
</template>

<style scoped>
.doc-drawer {
  display: flex;
  flex-direction: column;
  gap: 8px;
  height: 100%;
}

.doc-head,
.version-bar {
  display: flex;
  align-items: center;
  gap: 10px;
  flex-wrap: wrap;
}

.head-meta {
  color: var(--el-text-color-secondary);
  font-size: 13px;
}

.head-meta.warn {
  color: var(--el-color-warning);
}

.spacer {
  flex: 1;
}

.doc-tabs :deep(.el-tabs__header) {
  margin-bottom: 4px;
}

.preview-wrap {
  display: flex;
  flex-direction: column;
  gap: 8px;
  flex: 1;
  min-height: 0;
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

.meta-tip {
  margin-left: 12px;
}
</style>
