<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref, useTemplateRef } from 'vue'
import { ElMessage, ElMessageBox } from 'element-plus'
import { Delete, Edit, Plus, Refresh, Search, Upload } from '@element-plus/icons-vue'
import { deleteKbDocument, deleteKnowledgeBase, getKbDocuments, getKbMetadataOptions, getKnowledgeBases, setKbDocumentEnabled } from '@/api/knowledge'
import { useButtonAuth } from '@/composables/useButtonAuth'
import { formatDateTime } from '@/types/operationLog'
import { KB_DOC_STATUS, type KbDocQuery, type KbDocument, type KbMetadataOptions, type KnowledgeBase } from '@/types/knowledge'
import BaseDialog from './components/BaseDialog.vue'
import DocumentDrawer from './components/DocumentDrawer.vue'
import SearchTest from './components/SearchTest.vue'
import TaskList from './components/TaskList.vue'
import UploadDialog from './components/UploadDialog.vue'

const POLL_INTERVAL = 3000

const can = useButtonAuth()
const baseDialogRef = useTemplateRef('baseDialogRef')
const uploadDialogRef = useTemplateRef('uploadDialogRef')
const drawerRef = useTemplateRef('drawerRef')

const bases = ref<KnowledgeBase[]>([])
const basesLoading = ref(false)
const currentId = ref<number>()
const tab = ref<'docs' | 'search' | 'tasks'>('docs')

const current = computed(() => bases.value.find((b) => b.id === currentId.value))
const manage = computed(() => !!current.value?.canManage)

const docs = ref<KbDocument[]>([])
const total = ref(0)
const docsLoading = ref(false)
const query = ref<KbDocQuery>({ page: 1, count: 20 })
const options = ref<KbMetadataOptions>()
let pollTimer: ReturnType<typeof setTimeout> | undefined

async function loadBases(selectId?: number) {
  basesLoading.value = true
  try {
    bases.value = await getKnowledgeBases()
    const id = selectId ?? currentId.value
    selectBase(bases.value.some((b) => b.id === id) ? id : bases.value[0]?.id)
  } finally {
    basesLoading.value = false
  }
}

function selectBase(id?: number) {
  const changed = id !== currentId.value
  currentId.value = id
  if (!changed) return
  query.value = { page: 1, count: query.value.count }
  docs.value = []
  total.value = 0
  if (id) {
    loadDocs()
    loadOptions()
  }
}

function loadOptions() {
  if (!currentId.value) return
  getKbMetadataOptions(currentId.value)
    .then((o) => (options.value = o))
    .catch(() => undefined)
}

async function loadDocs(silent = false) {
  clearTimeout(pollTimer)
  const id = currentId.value
  if (!id) return
  docsLoading.value = !silent
  try {
    const res = await getKbDocuments(id, query.value)
    if (id !== currentId.value) return
    docs.value = res.data ?? []
    total.value = res.page?.sumCount ?? 0
    if (docs.value.some((d) => d.status === 'building' || d.buildingVersion)) pollTimer = setTimeout(() => loadDocs(true), POLL_INTERVAL)
  } finally {
    docsLoading.value = false
  }
}

function handleSearch() {
  query.value.page = 1
  loadDocs()
}

function handleReset() {
  query.value = { page: 1, count: query.value.count }
  loadDocs()
}

async function handleDeleteBase(kb: KnowledgeBase) {
  const { value } = await ElMessageBox.prompt(
    `删除后知识库中的 ${kb.docCount} 篇文档、切片和图片将全部清除且不可恢复。请输入知识库名称确认：`,
    '删除知识库',
    { type: 'warning', confirmButtonText: '删除', cancelButtonText: '取消', inputPlaceholder: kb.name },
  ).catch(() => ({ value: undefined }))
  if (value === undefined) return
  if (value.trim() !== kb.name) {
    ElMessage.warning('名称不一致，未删除')
    return
  }
  await deleteKnowledgeBase(kb.id)
  ElMessage.success('删除成功')
  await loadBases()
}

function afterSaved(kb: KnowledgeBase) {
  loadBases(kb.id)
}

async function handleToggle(doc: KbDocument, enabled: boolean) {
  await setKbDocumentEnabled(doc.id, enabled)
  doc.enabled = enabled
  ElMessage.success(enabled ? '已启用' : '已停用，问答时不再检索该文档')
}

async function handleDeleteDoc(doc: KbDocument) {
  const ok = await ElMessageBox.confirm(`确定删除文档「${doc.name}」及其全部版本吗？`, '提示', {
    type: 'warning',
    confirmButtonText: '删除',
    cancelButtonText: '取消',
  })
    .then(() => true)
    .catch(() => false)
  if (!ok) return
  await deleteKbDocument(doc.id)
  ElMessage.success('删除成功')
  refreshAll()
}

function refreshAll() {
  loadDocs(true)
  loadOptions()
  getKnowledgeBases()
    .then((list) => (bases.value = list))
    .catch(() => undefined)
}

function openDoc(id: number) {
  if (current.value) drawerRef.value?.open(current.value, id)
}

function openUpload(doc?: { id: number; name: string }) {
  if (current.value) uploadDialogRef.value?.open(current.value, doc)
}

function formatSize(n: number) {
  if (n < 1024) return `${n} B`
  if (n < 1 << 20) return `${(n / 1024).toFixed(1)} KB`
  return `${(n / (1 << 20)).toFixed(1)} MB`
}

onMounted(() => loadBases())
onBeforeUnmount(() => clearTimeout(pollTimer))
</script>

<template>
  <div class="kb-page">
    <el-card shadow="never" class="base-card">
      <div class="base-toolbar">
        <span class="base-title">知识库</span>
        <el-button v-if="can('add')" type="primary" size="small" :icon="Plus" @click="baseDialogRef?.open()">新建</el-button>
      </div>
      <el-scrollbar v-loading="basesLoading" class="base-list">
        <el-empty v-if="!bases.length && !basesLoading" description="还没有知识库" :image-size="60" />
        <div v-for="kb in bases" :key="kb.id" class="base-item" :class="{ active: kb.id === currentId }" @click="selectBase(kb.id)">
          <div class="base-name">
            <span :title="kb.name">{{ kb.name }}</span>
            <el-tag v-if="kb.visibility === 'public'" size="small" type="success" disable-transitions>公开</el-tag>
          </div>
          <div class="base-meta">{{ kb.docCount }} 篇文档<template v-if="kb.embeddingModel"> · {{ kb.embeddingModel }}</template></div>
          <div v-if="kb.description" class="base-desc" :title="kb.description">{{ kb.description }}</div>
        </div>
      </el-scrollbar>
    </el-card>

    <el-card v-if="current" shadow="never" class="main-card">
      <div class="main-head">
        <div>
          <div class="main-title">{{ current.name }}</div>
          <div class="main-sub">
            {{ current.visibility === 'public' ? '所有用户可问答' : '仅创建人和超级管理员可见' }}
            <template v-if="current.embeddingModel"> · 嵌入模型 {{ current.embeddingModel }}（{{ current.dimension }} 维）</template>
            · {{ current.settings.strictMode ? '严格模式' : '宽松模式' }}
          </div>
        </div>
        <div v-if="manage">
          <el-button v-if="can('edit')" :icon="Edit" @click="baseDialogRef?.open(current)">设置</el-button>
          <el-button v-if="can('delete')" type="danger" plain :icon="Delete" @click="handleDeleteBase(current)">删除</el-button>
        </div>
      </div>

      <el-tabs v-model="tab">
        <el-tab-pane label="文档" name="docs">
          <el-form inline class="doc-filter" @submit.prevent="handleSearch">
            <el-form-item>
              <el-input v-model="query.keyword" placeholder="文件名或标题" clearable style="width: 200px" />
            </el-form-item>
            <el-form-item>
              <el-select v-model="query.tag" placeholder="标签" clearable filterable style="width: 140px">
                <el-option v-for="t in options?.tags ?? []" :key="t" :value="t" :label="t" />
              </el-select>
            </el-form-item>
            <el-form-item>
              <el-select v-model="query.category" placeholder="分类" clearable filterable style="width: 140px">
                <el-option v-for="c in options?.categories ?? []" :key="c" :value="c" :label="c" />
              </el-select>
            </el-form-item>
            <el-form-item>
              <el-select v-model="query.status" placeholder="状态" clearable style="width: 120px">
                <el-option v-for="(s, key) in KB_DOC_STATUS" :key="key" :value="key" :label="s.label" />
              </el-select>
            </el-form-item>
            <el-form-item>
              <el-button type="primary" :icon="Search" native-type="submit">查询</el-button>
              <el-button :icon="Refresh" @click="handleReset">重置</el-button>
              <el-button v-if="manage && can('add')" type="success" :icon="Upload" @click="openUpload()">上传文档</el-button>
            </el-form-item>
          </el-form>

          <el-table v-loading="docsLoading" :data="docs" row-key="id" @row-dblclick="(row: KbDocument) => openDoc(row.id)">
            <el-table-column label="文档" min-width="180">
              <template #default="{ row }">
                <el-link type="primary" underline="never" @click="openDoc(row.id)">{{ row.title || row.name }}</el-link>
                <div v-if="row.title && row.title !== row.name" class="sub">{{ row.name }}</div>
              </template>
            </el-table-column>
            <el-table-column label="标签 / 分类" min-width="150">
              <template #default="{ row }">
                <el-tag v-if="row.category" size="small" type="primary" disable-transitions class="tag">{{ row.category }}</el-tag>
                <el-tag v-for="t in row.tags ?? []" :key="t" size="small" type="info" disable-transitions class="tag">{{ t }}</el-tag>
              </template>
            </el-table-column>
            <el-table-column label="适用 / 生效" width="130">
              <template #default="{ row }">
                <div>{{ row.appliesTo || '—' }}</div>
                <div class="sub">{{ row.effectiveDate }}</div>
              </template>
            </el-table-column>
            <el-table-column label="状态" width="110">
              <template #default="{ row }">
                <el-tooltip :disabled="!row.error" :content="row.error" placement="top">
                  <el-tag :type="KB_DOC_STATUS[row.status as keyof typeof KB_DOC_STATUS].type" size="small" disable-transitions>
                    {{ KB_DOC_STATUS[row.status as keyof typeof KB_DOC_STATUS].label }}
                  </el-tag>
                </el-tooltip>
                <div v-if="row.buildingVersion && row.status === 'active'" class="sub warn">v{{ row.buildingVersion }} 建索引中</div>
                <div v-else-if="row.error && row.status === 'active'" class="sub danger">新版本失败</div>
              </template>
            </el-table-column>
            <el-table-column label="版本" width="70">
              <template #default="{ row }">v{{ row.activeVersion || row.buildingVersion }}</template>
            </el-table-column>
            <el-table-column label="切片 / 图片" width="100">
              <template #default="{ row }">{{ row.chunkCount }} / {{ row.imageCount }}</template>
            </el-table-column>
            <el-table-column label="大小" width="80">
              <template #default="{ row }">{{ formatSize(row.size) }}</template>
            </el-table-column>
            <el-table-column label="启用" width="64">
              <template #default="{ row }">
                <el-switch
                  :model-value="row.enabled"
                  size="small"
                  :disabled="!manage || !can('edit')"
                  @change="(v: string | number | boolean) => handleToggle(row, v === true)"
                />
              </template>
            </el-table-column>
            <el-table-column label="更新时间" width="160">
              <template #default="{ row }">{{ formatDateTime(row.updatedAt) }}</template>
            </el-table-column>
            <el-table-column v-if="manage" label="操作" width="150" fixed="right">
              <template #default="{ row }">
                <el-button v-if="can('edit')" link type="primary" :disabled="!!row.buildingVersion" @click="openUpload({ id: row.id, name: row.name })">
                  新版本
                </el-button>
                <el-button link type="primary" @click="openDoc(row.id)">详情</el-button>
                <el-button v-if="can('delete')" link type="danger" @click="handleDeleteDoc(row)">删除</el-button>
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
            @current-change="() => loadDocs()"
            @size-change="handleSearch"
          />
        </el-tab-pane>
        <el-tab-pane label="命中测试" name="search" lazy>
          <SearchTest :kb="current" @open-doc="openDoc" />
        </el-tab-pane>
        <el-tab-pane v-if="manage" label="后台任务" name="tasks" lazy>
          <TaskList v-if="tab === 'tasks'" :kb-id="current.id" />
        </el-tab-pane>
      </el-tabs>
    </el-card>
    <el-card v-else shadow="never" class="main-card">
      <el-empty :description="bases.length ? '选择左侧知识库' : '新建一个知识库，上传 md 文档后即可在 AI 对话中使用'" />
    </el-card>

    <BaseDialog ref="baseDialogRef" @saved="afterSaved" />
    <UploadDialog ref="uploadDialogRef" @confirmed="refreshAll" />
    <DocumentDrawer
      ref="drawerRef"
      :can-edit="can('edit')"
      :can-delete="can('delete')"
      @changed="refreshAll"
      @upload-version="(_kb, doc) => openUpload(doc)"
    />
  </div>
</template>

<style scoped>
.kb-page {
  display: flex;
  gap: 12px;
  align-items: flex-start;
}

.base-card,
.main-card {
  border: none;
}

.base-card {
  width: 260px;
  flex-shrink: 0;
}

.main-card {
  flex: 1;
  min-width: 0;
}

.base-toolbar {
  display: flex;
  justify-content: space-between;
  align-items: center;
  margin-bottom: 8px;
}

.base-title,
.main-title {
  font-weight: 600;
  font-size: 15px;
}

.base-list {
  max-height: calc(100vh - 200px);
}

.base-item {
  padding: 8px 10px;
  border-radius: 6px;
  cursor: pointer;
  margin-bottom: 4px;
}

.base-item:hover {
  background: var(--el-fill-color-light);
}

.base-item.active {
  background: var(--el-color-primary-light-9);
}

.base-name {
  display: flex;
  align-items: center;
  gap: 6px;
  font-weight: 500;
}

.base-name span {
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.base-meta,
.base-desc,
.main-sub,
.sub {
  font-size: 12px;
  color: var(--el-text-color-secondary);
}

.base-desc {
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.sub.warn {
  color: var(--el-color-warning);
}

.sub.danger {
  color: var(--el-color-danger);
}

.main-head {
  display: flex;
  justify-content: space-between;
  align-items: flex-start;
}

.main-sub {
  margin-top: 4px;
}

.doc-filter :deep(.el-form-item) {
  margin-bottom: 12px;
}

.tag {
  margin: 2px 4px 2px 0;
}

.pagination {
  margin-top: 12px;
  justify-content: flex-end;
}

@media (max-width: 1200px) {
  .kb-page {
    flex-direction: column;
    align-items: stretch;
  }

  .base-card {
    width: auto;
  }

  .base-list {
    max-height: 220px;
  }

  .main-head {
    flex-wrap: wrap;
    gap: 8px;
  }
}
</style>
