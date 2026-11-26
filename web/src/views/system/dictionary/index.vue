<script setup lang="ts">
import { computed, onMounted, ref, useTemplateRef } from 'vue'
import { ElMessage, ElMessageBox } from 'element-plus'
import { Delete, Download, Edit, Plus, Search, Upload } from '@element-plus/icons-vue'
import {
  deleteDictionary,
  deleteDictionaryDetail,
  exportDictionary,
  getDictionaries,
  getDictionaryDetails,
  importDictionary,
} from '@/api/dictionary'
import { useButtonAuth } from '@/composables/useButtonAuth'
import type { Dictionary, DictionaryDetail, DictionaryExport } from '@/types/dictionary'
import { clearDictionaryCache } from '@/utils/dictionary'
import DetailDialog from './components/DetailDialog.vue'
import DictionaryDialog from './components/DictionaryDialog.vue'

const can = useButtonAuth()
const dictDialogRef = useTemplateRef('dictDialogRef')
const detailDialogRef = useTemplateRef('detailDialogRef')
const fileRef = useTemplateRef('fileRef')

const dictLoading = ref(false)
const dicts = ref<Dictionary[]>([])
const current = ref<Dictionary>()
const showSearch = ref(false)
const dictKeyword = ref('')

const detailLoading = ref(false)
const details = ref<DictionaryDetail[]>([])
const detailKeyword = ref('')

/** 按展示值或字典值过滤 */
const visibleDetails = computed(() => {
  const keyword = detailKeyword.value.trim()
  if (!keyword) return details.value
  return details.value.filter((item) => item.label.includes(keyword) || item.value.includes(keyword))
})

async function loadDicts() {
  dictLoading.value = true
  try {
    dicts.value = await getDictionaries(dictKeyword.value.trim() || undefined)
  } finally {
    dictLoading.value = false
  }
  const exists = current.value && dicts.value.find((d) => d.id === current.value!.id)
  if (exists) {
    current.value = exists
  } else if (dicts.value[0]) {
    await selectDict(dicts.value[0])
  } else {
    current.value = undefined
    details.value = []
  }
}

async function selectDict(dict: Dictionary) {
  if (current.value?.id === dict.id) return
  current.value = dict
  detailKeyword.value = ''
  await loadDetails()
}

async function loadDetails() {
  if (!current.value) return
  const id = current.value.id
  detailLoading.value = true
  try {
    const list = await getDictionaryDetails(id)
    if (current.value?.id === id) details.value = list
  } finally {
    detailLoading.value = false
  }
}

function toggleSearch() {
  showSearch.value = !showSearch.value
  if (!showSearch.value && dictKeyword.value) {
    dictKeyword.value = ''
    loadDicts()
  }
}

async function handleDictSaved() {
  clearDictionaryCache()
  await loadDicts()
}

async function handleDetailSaved() {
  clearDictionaryCache()
  await loadDetails()
}

async function confirm(message: string) {
  return ElMessageBox.confirm(message, '提示', {
    type: 'warning',
    confirmButtonText: '删除',
    cancelButtonText: '取消',
  })
    .then(() => true)
    .catch(() => false)
}

async function handleDeleteDict(dict: Dictionary) {
  if (!(await confirm(`确定要删除字典「${dict.name}」吗？字典下的所有字典项会一并删除。`))) return
  await deleteDictionary(dict.id)
  ElMessage.success('删除成功')
  if (current.value?.id === dict.id) current.value = undefined
  await handleDictSaved()
}

async function handleDeleteDetail(detail: DictionaryDetail) {
  if (!(await confirm(`确定要删除字典项「${detail.label}」吗？`))) return
  await deleteDictionaryDetail(detail.id)
  ElMessage.success('删除成功')
  await handleDetailSaved()
}

async function handleExport(dict: Dictionary) {
  const data = await exportDictionary(dict.id)
  const blob = new Blob([JSON.stringify(data, null, 2)], { type: 'application/json' })
  const url = URL.createObjectURL(blob)
  const link = document.createElement('a')
  link.href = url
  link.download = `dictionary_${dict.type}.json`
  link.click()
  URL.revokeObjectURL(url)
}

async function handleImportFile(event: Event) {
  const input = event.target as HTMLInputElement
  const file = input.files?.[0]
  input.value = ''
  if (!file) return
  let data: DictionaryExport
  try {
    data = JSON.parse(await file.text())
  } catch {
    ElMessage.error('文件不是有效的 JSON')
    return
  }
  await importDictionary(data)
  ElMessage.success('导入成功')
  await handleDictSaved()
}

onMounted(loadDicts)
</script>

<template>
  <div class="dict-page">
    <el-card shadow="never" class="dict-card">
      <div class="card-header">
        <span class="title">字典列表</span>
        <span class="header-actions">
          <el-button circle :icon="Search" title="搜索" @click="toggleSearch" />
          <el-button v-if="can('import')" circle :icon="Upload" title="导入字典" @click="fileRef?.click()" />
          <el-button v-if="can('add')" circle type="primary" :icon="Plus" title="新增字典" @click="dictDialogRef?.open()" />
        </span>
      </div>
      <el-input
        v-if="showSearch"
        v-model="dictKeyword"
        class="dict-search"
        placeholder="名称或类型，回车搜索"
        clearable
        @change="loadDicts"
      />
      <input ref="fileRef" type="file" accept=".json,application/json" hidden @change="handleImportFile" />

      <div v-loading="dictLoading" class="dict-list">
        <div
          v-for="dict in dicts"
          :key="dict.id"
          class="dict-item"
          :class="{ active: current?.id === dict.id }"
          @click="selectDict(dict)"
        >
          <span class="dict-name" :title="`${dict.name}（${dict.type}）`">
            {{ dict.name }}<span class="dict-type">（{{ dict.type }}）</span>
          </span>
          <el-tag v-if="!dict.enabled" size="small" type="info">禁用</el-tag>
          <span class="dict-actions" @click.stop>
            <el-button v-if="can('export')" link type="success" :icon="Download" title="导出" @click="handleExport(dict)" />
            <el-button v-if="can('edit')" link type="primary" :icon="Edit" title="编辑" @click="dictDialogRef?.open(dict)" />
            <el-button v-if="can('delete')" link type="danger" :icon="Delete" title="删除" @click="handleDeleteDict(dict)" />
          </span>
        </div>
        <el-empty v-if="!dictLoading && !dicts.length" description="暂无字典" :image-size="80" />
      </div>
    </el-card>

    <el-card shadow="never" class="detail-card">
      <template v-if="current">
        <div class="card-header">
          <span class="title">
            字典详细内容
            <span class="sub-title">{{ current.name }}（{{ current.type }}）</span>
          </span>
          <span class="header-actions">
            <el-input
              v-model="detailKeyword"
              class="detail-search"
              :prefix-icon="Search"
              placeholder="搜索展示值或字典值"
              clearable
            />
            <el-button
              v-if="can('addDetail')"
              type="primary"
              :icon="Plus"
              @click="detailDialogRef?.open({ dictionaryId: current.id })"
            >
              新增字典项
            </el-button>
          </span>
        </div>

        <el-table :key="current.id" v-loading="detailLoading" :data="visibleDetails" row-key="id">
          <el-table-column prop="label" label="展示值" min-width="160" show-overflow-tooltip />
          <el-table-column prop="value" label="字典值" min-width="120" show-overflow-tooltip />
          <el-table-column prop="extend1" label="扩展值1" min-width="120" show-overflow-tooltip />
          <el-table-column prop="extend2" label="扩展值2" min-width="120" show-overflow-tooltip />
          <el-table-column label="启用状态" width="90" align="center">
            <template #default="{ row }">
              <el-tag :type="row.enabled ? 'success' : 'info'" size="small">{{ row.enabled ? '是' : '否' }}</el-tag>
            </template>
          </el-table-column>
          <el-table-column prop="sort" label="排序" width="70" align="center" />
          <el-table-column label="操作" width="150" fixed="right">
            <template #default="{ row }">
              <el-button
                v-if="can('editDetail')"
                type="primary"
                link
                :icon="Edit"
                @click="detailDialogRef?.open({ dictionaryId: current.id, detail: row })"
              >
                编辑
              </el-button>
              <el-button v-if="can('deleteDetail')" type="danger" link :icon="Delete" @click="handleDeleteDetail(row)">
                删除
              </el-button>
            </template>
          </el-table-column>
        </el-table>
      </template>
      <el-empty v-else description="请先在左侧选择或新增字典" />
    </el-card>

    <DictionaryDialog ref="dictDialogRef" @saved="handleDictSaved" />
    <DetailDialog ref="detailDialogRef" @saved="handleDetailSaved" />
  </div>
</template>

<style scoped>
.dict-page {
  display: flex;
  gap: 12px;
  align-items: flex-start;
}

.dict-card,
.detail-card {
  border: none;
}

.dict-card {
  width: 300px;
  flex-shrink: 0;
}

.detail-card {
  flex: 1;
  min-width: 0;
}

.card-header {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
  margin-bottom: 16px;
}

.title {
  font-weight: 600;
  white-space: nowrap;
}

.sub-title {
  margin-left: 8px;
  font-weight: normal;
  font-size: 13px;
  color: var(--el-text-color-secondary);
}

.header-actions {
  display: inline-flex;
  align-items: center;
  gap: 8px;
}

.header-actions .el-button + .el-button {
  margin-left: 0;
}

.dict-search {
  margin-bottom: 12px;
}

.detail-search {
  width: 220px;
}

.dict-list {
  min-height: 120px;
}

.dict-item {
  display: flex;
  align-items: center;
  gap: 6px;
  height: 40px;
  padding: 0 10px;
  margin-bottom: 6px;
  border-radius: 4px;
  cursor: pointer;
  background: var(--el-fill-color-lighter);
}

.dict-item:hover {
  background: var(--el-fill-color-light);
}

.dict-item.active {
  color: var(--el-color-primary);
  background: var(--el-color-primary-light-9);
}

.dict-name {
  flex: 1;
  min-width: 0;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.dict-type {
  color: var(--el-text-color-secondary);
}

.dict-item.active .dict-type {
  color: inherit;
}

.dict-actions {
  display: none;
  flex-shrink: 0;
}

.dict-item:hover .dict-actions,
.dict-item.active .dict-actions {
  display: inline-flex;
}

.dict-actions .el-button + .el-button {
  margin-left: 4px;
}
</style>
