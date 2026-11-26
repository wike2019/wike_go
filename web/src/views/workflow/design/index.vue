<script setup lang="ts">
import { computed, onMounted, ref, useTemplateRef } from 'vue'
import { ElMessage, ElMessageBox } from 'element-plus'
import { Plus, Refresh, Search } from '@element-plus/icons-vue'
import {
  copyDefinition,
  createDefinition,
  deleteDefinition,
  getDefinitions,
  getVersion,
  getVersions,
  setDefinitionEnabled,
} from '@/api/workflow'
import { useButtonAuth } from '@/composables/useButtonAuth'
import { formatDateTime } from '@/types/operationLog'
import { DEFINITION_STATUS, type Definition, type WfGraph, type WfVersion } from '@/types/workflow'
import DesignerDialog from '../components/DesignerDialog.vue'
import FlowViewer from '../components/FlowViewer.vue'

const can = useButtonAuth()
const designerRef = useTemplateRef('designerRef')

const list = ref<Definition[]>([])
const loading = ref(false)
const keyword = ref('')
const category = ref('')

const categories = computed(() => [...new Set(list.value.map((d) => d.category).filter(Boolean))])

async function load() {
  loading.value = true
  try {
    list.value = await getDefinitions({ keyword: keyword.value.trim() || undefined, category: category.value || undefined })
  } finally {
    loading.value = false
  }
}

const createVisible = ref(false)
const creating = ref(false)
const createForm = ref({ name: '', category: '' })

function openCreate() {
  createForm.value = { name: '', category: category.value }
  createVisible.value = true
}

async function create() {
  const name = createForm.value.name.trim()
  if (!name) {
    ElMessage.warning('请填写流程名称')
    return
  }
  creating.value = true
  try {
    const { id } = await createDefinition({ name, category: createForm.value.category, description: '', icon: 'Document', color: '#409eff', sort: 0 })
    createVisible.value = false
    await load()
    designerRef.value?.open(id)
  } finally {
    creating.value = false
  }
}

async function toggle(row: Definition, enabled: boolean) {
  await setDefinitionEnabled(row.id, enabled)
  ElMessage.success(enabled ? '已启用' : '已停用，进行中的申请不受影响')
  load()
}

async function copy(row: Definition) {
  const res = await copyDefinition(row.id)
  ElMessage.success(`已复制为「${res.name}」`)
  await load()
}

async function remove(row: Definition) {
  const ok = await ElMessageBox.confirm(`确定删除流程「${row.name}」吗？`, '删除流程', { type: 'warning', confirmButtonText: '删除' }).then(
    () => true,
    () => false,
  )
  if (!ok) return
  await deleteDefinition(row.id)
  ElMessage.success('删除成功')
  load()
}

const versionVisible = ref(false)
const versionOf = ref<Definition>()
const versions = ref<WfVersion[]>([])
const versionGraph = ref<WfGraph>()
const activeVersion = ref(0)

async function openVersions(row: Definition) {
  versionOf.value = row
  versionVisible.value = true
  versionGraph.value = undefined
  versions.value = await getVersions(row.id)
  if (versions.value[0]) showVersion(versions.value[0].id)
}

async function showVersion(id: number) {
  activeVersion.value = id
  const v = await getVersion(id)
  versionGraph.value = v.graph
}

onMounted(load)
</script>

<template>
  <el-card shadow="never" class="page">
    <el-form inline class="filter" @submit.prevent="load">
      <el-form-item>
        <el-input v-model="keyword" placeholder="流程名称" clearable style="width: 200px" />
      </el-form-item>
      <el-form-item>
        <el-select v-model="category" placeholder="分类" clearable style="width: 140px" @change="load">
          <el-option v-for="c in categories" :key="c" :value="c" :label="c" />
        </el-select>
      </el-form-item>
      <el-form-item>
        <el-button type="primary" :icon="Search" native-type="submit">查询</el-button>
        <el-button :icon="Refresh" @click="(keyword = ''), (category = ''), load()">重置</el-button>
      </el-form-item>
      <el-form-item class="right">
        <el-button v-if="can('add')" type="primary" :icon="Plus" @click="openCreate">新建流程</el-button>
      </el-form-item>
    </el-form>

    <el-table v-loading="loading" :data="list" row-key="id">
      <el-table-column label="流程" min-width="240">
        <template #default="{ row }">
          <div class="name-cell">
            <span class="icon" :style="{ background: row.color || '#409eff' }"><el-icon><component :is="row.icon || 'Document'" /></el-icon></span>
            <div>
              <el-link type="primary" underline="never" :disabled="!can('edit')" @click="designerRef?.open(row.id)">{{ row.name }}</el-link>
              <div class="sub">{{ row.description || '—' }}</div>
            </div>
          </div>
        </template>
      </el-table-column>
      <el-table-column label="分类" prop="category" width="100" />
      <el-table-column label="状态" width="170">
        <template #default="{ row }">
          <el-tag :type="DEFINITION_STATUS[row.status as Definition['status']].type" size="small" disable-transitions>
            {{ DEFINITION_STATUS[row.status as Definition['status']].label }}
          </el-tag>
          <el-tag v-if="row.version" size="small" type="info" class="gap" disable-transitions>v{{ row.version }}</el-tag>
          <el-tooltip v-if="row.dirty && row.version" content="草稿在发布后又有修改，发布后生效" placement="top">
            <el-tag size="small" type="warning" class="gap" disable-transitions>待发布</el-tag>
          </el-tooltip>
        </template>
      </el-table-column>
      <el-table-column label="申请数" width="110">
        <template #default="{ row }">
          <span>{{ row.total }}</span>
          <span v-if="row.running" class="sub"> · 进行中 {{ row.running }}</span>
        </template>
      </el-table-column>
      <el-table-column label="启用" width="80">
        <template #default="{ row }">
          <el-switch
            :model-value="row.enabled"
            :disabled="!row.version || !can('edit')"
            size="small"
            @update:model-value="(v: string | number | boolean) => toggle(row, !!v)"
          />
        </template>
      </el-table-column>
      <el-table-column label="更新时间" width="170">
        <template #default="{ row }">{{ formatDateTime(row.updatedAt) }}</template>
      </el-table-column>
      <el-table-column label="操作" width="230" fixed="right">
        <template #default="{ row }">
          <el-button v-if="can('edit')" link type="primary" @click="designerRef?.open(row.id)">设计</el-button>
          <el-button v-if="can('edit')" link type="primary" @click="copy(row)">复制</el-button>
          <el-button link type="primary" :disabled="!row.version" @click="openVersions(row)">版本</el-button>
          <el-tooltip :disabled="!row.total" content="已有申请使用该流程，不能删除，可以停用" placement="top">
            <span class="gap-l">
              <el-button v-if="can('delete')" link type="danger" :disabled="row.total > 0" @click="remove(row)">删除</el-button>
            </span>
          </el-tooltip>
        </template>
      </el-table-column>
    </el-table>

    <el-dialog v-model="createVisible" title="新建流程" width="420px">
      <el-form label-width="80px" @submit.prevent="create">
        <el-form-item label="流程名称" required>
          <el-input v-model="createForm.name" maxlength="32" placeholder="如：出差申请" />
        </el-form-item>
        <el-form-item label="分类">
          <el-select v-model="createForm.category" filterable allow-create clearable default-first-option class="full">
            <el-option v-for="c in categories" :key="c" :value="c" :label="c" />
          </el-select>
        </el-form-item>
      </el-form>
      <template #footer>
        <el-button @click="createVisible = false">取 消</el-button>
        <el-button type="primary" :loading="creating" @click="create">创建并设计</el-button>
      </template>
    </el-dialog>

    <el-dialog v-model="versionVisible" :title="`版本记录 · ${versionOf?.name ?? ''}`" width="960px" destroy-on-close>
      <div class="versions">
        <ul>
          <li v-for="v in versions" :key="v.id" :class="{ on: v.id === activeVersion }" @click="showVersion(v.id)">
            <div><b>v{{ v.version }}</b><el-tag v-if="v.id === versionOf?.versionId" size="small" type="success" class="gap">当前</el-tag></div>
            <div class="sub">{{ v.creator || '-' }} · {{ formatDateTime(v.createdAt) }}</div>
            <div v-if="v.remark" class="remark">{{ v.remark }}</div>
          </li>
        </ul>
        <div class="version-flow">
          <FlowViewer v-if="versionGraph" :key="activeVersion" :graph="versionGraph" />
        </div>
      </div>
    </el-dialog>

    <DesignerDialog ref="designerRef" :can-publish="can('publish')" :categories="categories" @changed="load" />
  </el-card>
</template>

<style scoped>
.page {
  border: none;
}

.filter :deep(.el-form-item) {
  margin-bottom: 12px;
}

.filter .right {
  float: right;
  margin-right: 0;
}

.name-cell {
  display: flex;
  align-items: center;
  gap: 10px;
}

.icon {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  width: 32px;
  height: 32px;
  border-radius: 8px;
  color: #fff;
  font-size: 16px;
  flex-shrink: 0;
}

.sub {
  font-size: 12px;
  color: var(--el-text-color-secondary);
}

.gap {
  margin-left: 4px;
}

.gap-l {
  margin-left: 12px;
}

.full {
  width: 100%;
}

.versions {
  display: flex;
  gap: 16px;
  height: 480px;
}

.versions ul {
  width: 220px;
  margin: 0;
  padding: 0;
  overflow-y: auto;
  list-style: none;
}

.versions li {
  padding: 8px 10px;
  border-radius: 6px;
  cursor: pointer;
}

.versions li:hover {
  background: var(--el-fill-color-light);
}

.versions li.on {
  background: var(--el-color-primary-light-9);
}

.remark {
  margin-top: 2px;
  font-size: 12px;
  color: var(--el-text-color-regular);
}

.version-flow {
  flex: 1;
  min-width: 0;
}
</style>
