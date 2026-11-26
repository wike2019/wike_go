<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, ref, useTemplateRef, watch } from 'vue'
import { ElMessage, ElMessageBox } from 'element-plus'
import { MagicStick } from '@element-plus/icons-vue'
import { getDefinition, getRoleOptions, getUserOptions, publishDefinition, updateDefinition, validateDefinition } from '@/api/workflow'
import { usePermissionStore } from '@/stores/permission'
import { DEFINITION_STATUS, type Definition, type FormSchema, type Problem, type RoleOption, type UserOption, type WfGraph } from '@/types/workflow'
import AssistantPanel from './AssistantPanel.vue'
import FlowDesigner from './FlowDesigner.vue'
import FormDesigner from './FormDesigner.vue'

const props = defineProps<{ canPublish: boolean; categories: string[] }>()
const emit = defineEmits<{ changed: [] }>()

interface BaseInfo {
  name: string
  category: string
  description: string
  icon: string
  color: string
  sort: number
}

const ICONS = ['Calendar', 'Money', 'ShoppingCart', 'Stamp', 'Document', 'Tickets', 'Suitcase', 'Van', 'Present', 'User', 'Box', 'Promotion']
const COLORS = ['#409eff', '#2f7cf6', '#18a058', '#f59e0b', '#f07a24', '#e5484d', '#8b5cf6', '#0e8a9e', '#909399']

const permission = usePermissionStore()
const designerRef = useTemplateRef('designerRef')
const formDesignerRef = useTemplateRef('formDesignerRef')

const visible = ref(false)
const loading = ref(false)
const saving = ref(false)
const publishing = ref(false)
const tab = ref<'flow' | 'form' | 'base'>('flow')
const def = ref<Definition>()
const base = ref<BaseInfo>({ name: '', category: '', description: '', icon: 'Document', color: '#409eff', sort: 0 })
const form = ref<FormSchema>({ fields: [] })
const users = ref<UserOption[]>([])
const roles = ref<RoleOption[]>([])
const dirty = ref(false)
const assistOpen = ref(localStorage.getItem('wf-assistant-open') === '1')
let saved = ''

watch(assistOpen, (on) => localStorage.setItem('wf-assistant-open', on ? '1' : '0'))

const status = computed(() => (def.value ? DEFINITION_STATUS[def.value.status] : undefined))

function snapshot(graph?: WfGraph) {
  return JSON.stringify([base.value, form.value, graph ?? designerRef.value?.getGraph()])
}

function checkDirty() {
  if (visible.value && def.value) dirty.value = snapshot() !== saved
}

function onBeforeUnload(e: BeforeUnloadEvent) {
  checkDirty()
  if (dirty.value) e.preventDefault()
}

async function open(id: number) {
  visible.value = true
  loading.value = true
  tab.value = 'flow'
  def.value = undefined
  try {
    const [d, u, r] = await Promise.all([
      getDefinition(id),
      users.value.length ? Promise.resolve(users.value) : getUserOptions(),
      getRoleOptions(),
    ])
    def.value = d
    users.value = u
    roles.value = r
    base.value = { name: d.name, category: d.category, description: d.description, icon: d.icon || 'Document', color: d.color || '#409eff', sort: d.sort }
    form.value = structuredClone(d.form ?? { fields: [] })
    await nextTick()
    designerRef.value?.load(d.graph ?? { nodes: [], edges: [] })
    await nextTick()
    saved = snapshot()
    dirty.value = false
    window.addEventListener('beforeunload', onBeforeUnload)
    designerRef.value?.focusRoot()
  } catch {
    visible.value = false
  } finally {
    loading.value = false
  }
}

function checkLocal(): boolean {
  if (!base.value.name.trim()) {
    tab.value = 'base'
    ElMessage.warning('请填写流程名称')
    return false
  }
  const err = formDesignerRef.value?.firstError() ?? ''
  if (err) {
    tab.value = 'form'
    ElMessage.warning(err)
    return false
  }
  return true
}

async function save(silent = false): Promise<boolean> {
  if (!def.value || saving.value || !checkLocal()) return false
  saving.value = true
  try {
    const graph = designerRef.value!.getGraph()
    const res = await updateDefinition(def.value.id, { ...base.value, name: base.value.name.trim(), graph, form: form.value })
    def.value = { ...def.value, ...base.value, dirty: res.dirty, updatedAt: res.updatedAt }
    saved = snapshot(graph)
    dirty.value = false
    if (!silent) ElMessage.success(def.value.version ? '草稿已保存，发布后对新申请生效' : '已保存')
    emit('changed')
    return true
  } catch {
    return false
  } finally {
    saving.value = false
  }
}

async function validate(): Promise<boolean> {
  if (!checkLocal()) return false
  const problems = await validateDefinition({ graph: designerRef.value!.getGraph(), form: form.value })
  if (problems.length) {
    tab.value = 'flow'
    await nextTick()
    designerRef.value?.showProblems(problems)
    ElMessage.error(`流程有 ${problems.length} 个问题，请按提示修改`)
    return false
  }
  designerRef.value?.clearProblems()
  return true
}

async function onValidate() {
  if (await validate().catch(() => false)) ElMessage.success('校验通过')
}

async function publish() {
  if (!def.value) return
  publishing.value = true
  try {
    if (!(await validate())) return
    checkDirty()
    if (dirty.value && !(await save(true))) return
    const remark = await ElMessageBox.prompt(
      `发布后生成 v${def.value.version + 1}，新申请按新版本流转，进行中的申请仍按原版本。`,
      '发布流程',
      { inputPlaceholder: '版本说明（可选）', confirmButtonText: '发布', inputValidator: (v) => (v ?? '').length <= 200 || '不能超过200个字符' },
    ).then((r) => r.value ?? '', () => undefined)
    if (remark === undefined) return
    const ver = await publishDefinition(def.value.id, remark)
    def.value = { ...def.value, version: ver.version, versionId: ver.id, dirty: false, enabled: true, status: 'published' }
    ElMessage.success(`已发布 v${ver.version}`)
    emit('changed')
  } catch {
    // 错误已提示
  } finally {
    publishing.value = false
  }
}

function close() {
  window.removeEventListener('beforeunload', onBeforeUnload)
  visible.value = false
}

function beforeClose(done?: () => void) {
  checkDirty()
  const finish = () => {
    close()
    done?.()
  }
  if (!dirty.value) return finish()
  ElMessageBox.confirm('流程有未保存的修改，是否保存？', '未保存的修改', {
    type: 'warning',
    distinguishCancelAndClose: true,
    confirmButtonText: '保存并关闭',
    cancelButtonText: '放弃修改',
  })
    .then(async () => {
      if (await save(true)) finish()
    })
    .catch((action: string) => {
      if (action === 'cancel') finish()
    })
}

function currentDesign(): { graph: WfGraph; form: FormSchema } {
  return { graph: designerRef.value?.getGraph() ?? { nodes: [], edges: [] }, form: JSON.parse(JSON.stringify(form.value)) as FormSchema }
}

/** 载入 AI 方案（或撤销时的原流程），与手动编辑共用同一份流程图和表单，之后照常保存草稿 */
function applyAssist(data: { graph: WfGraph; form: FormSchema; problems: Problem[] }) {
  form.value = data.form
  designerRef.value?.replace(data.graph)
  if (data.problems.length) designerRef.value?.showProblems(data.problems)
  checkDirty()
}

function toggleAssist() {
  assistOpen.value = !assistOpen.value
  if (assistOpen.value && tab.value !== 'flow') switchTab('flow')
}

function switchTab(name: string | number) {
  tab.value = name as typeof tab.value
  if (name === 'flow') nextTick(() => designerRef.value?.focusRoot())
  checkDirty()
}

onBeforeUnmount(() => window.removeEventListener('beforeunload', onBeforeUnload))

defineExpose({ open })
</script>

<template>
  <el-dialog
    v-model="visible"
    fullscreen
    :show-close="false"
    :close-on-press-escape="false"
    :before-close="beforeClose"
    class="wf-designer-dialog"
    append-to-body
  >
    <template #header>
      <div class="head">
        <span class="icon" :style="{ background: base.color }"><el-icon><component :is="base.icon" /></el-icon></span>
        <div class="title">
          <div class="name">
            {{ base.name || '未命名流程' }}
            <el-tag v-if="status" :type="status.type" size="small" disable-transitions>{{ status.label }}</el-tag>
            <el-tag v-if="def?.version" size="small" type="info" disable-transitions>v{{ def.version }}</el-tag>
            <el-tag v-if="def?.dirty && def.version" size="small" type="warning" disable-transitions>有未发布的修改</el-tag>
            <span v-if="dirty" class="unsaved">● 未保存</span>
          </div>
        </div>
        <el-tabs :model-value="tab" class="tabs" @tab-change="switchTab">
          <el-tab-pane label="流程设计" name="flow" />
          <el-tab-pane :label="`表单设计（${form.fields.length}）`" name="form" />
          <el-tab-pane label="基础信息" name="base" />
        </el-tabs>
        <div class="actions">
          <el-button :type="assistOpen ? 'primary' : 'default'" plain :icon="MagicStick" @click="toggleAssist">AI 助手</el-button>
          <el-button @click="onValidate">校验</el-button>
          <el-button :loading="saving" @click="save()">保存草稿</el-button>
          <el-button v-if="canPublish" type="primary" :loading="publishing" @click="publish">发布</el-button>
          <el-button @click="beforeClose()">关闭</el-button>
        </div>
      </div>
    </template>
    <div v-loading="loading" class="body">
      <div v-show="tab === 'flow'" class="pane flow">
        <div class="canvas">
          <FlowDesigner
            ref="designerRef"
            :name="base.name"
            :fields="form.fields"
            :users="users"
            :roles="roles"
            :can-http="permission.isSuperAdmin"
            :saving="saving"
            @save="save()"
            @change="checkDirty"
          />
        </div>
        <AssistantPanel
          v-show="assistOpen"
          class="assist"
          :definition-id="def?.id"
          :name="base.name"
          :current="currentDesign"
          @apply="applyAssist"
        />
      </div>
      <div v-show="tab === 'form'" class="pane">
        <FormDesigner ref="formDesignerRef" v-model="form" />
      </div>
      <div v-if="tab === 'base'" class="pane base">
        <el-form label-width="96px" class="base-form" @submit.prevent>
          <el-form-item label="流程名称" required>
            <el-input v-model="base.name" maxlength="32" show-word-limit />
          </el-form-item>
          <el-form-item label="分类">
            <el-select v-model="base.category" filterable allow-create clearable default-first-option placeholder="选择或输入分类" class="full">
              <el-option v-for="c in props.categories" :key="c" :value="c" :label="c" />
            </el-select>
          </el-form-item>
          <el-form-item label="说明">
            <el-input v-model="base.description" type="textarea" :rows="3" maxlength="200" show-word-limit />
          </el-form-item>
          <el-form-item label="图标">
            <div class="icons">
              <span v-for="i in ICONS" :key="i" class="icon-pick" :class="{ on: base.icon === i }" @click="base.icon = i">
                <el-icon><component :is="i" /></el-icon>
              </span>
            </div>
          </el-form-item>
          <el-form-item label="颜色">
            <div class="icons">
              <span
                v-for="c in COLORS"
                :key="c"
                class="color-pick"
                :class="{ on: base.color === c }"
                :style="{ background: c }"
                @click="base.color = c"
              />
            </div>
          </el-form-item>
          <el-form-item label="排序">
            <el-input-number v-model="base.sort" :min="0" :max="9999" controls-position="right" />
            <span class="tip">在「发起申请」中按从小到大排列</span>
          </el-form-item>
        </el-form>
      </div>
    </div>
  </el-dialog>
</template>

<style scoped>
.head {
  display: flex;
  align-items: center;
  gap: 14px;
  padding-right: 4px;
}

.icon {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  width: 34px;
  height: 34px;
  border-radius: 8px;
  color: #fff;
  font-size: 18px;
  flex-shrink: 0;
}

.title {
  min-width: 220px;
}

.name {
  display: flex;
  align-items: center;
  gap: 6px;
  font-size: 16px;
  font-weight: 600;
}

.unsaved {
  font-size: 12px;
  font-weight: normal;
  color: var(--el-color-warning);
}

.tabs {
  flex: 1;
  display: flex;
  justify-content: center;
}

.tabs :deep(.el-tabs__header) {
  margin: 0;
}

.tabs :deep(.el-tabs__nav-wrap::after) {
  display: none;
}

.actions {
  display: flex;
  gap: 0;
}

.body {
  height: calc(100vh - 86px);
}

.pane {
  height: 100%;
}

.flow {
  display: flex;
  gap: 10px;
}

.canvas {
  flex: 1;
  min-width: 0;
}

.assist {
  width: 380px;
  flex-shrink: 0;
}

.base {
  overflow-y: auto;
}

.base-form {
  max-width: 620px;
  margin: 24px auto;
}

.full {
  width: 100%;
}

.icons {
  display: flex;
  flex-wrap: wrap;
  gap: 8px;
}

.icon-pick,
.color-pick {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  width: 32px;
  height: 32px;
  border: 1px solid var(--el-border-color);
  border-radius: 6px;
  font-size: 16px;
  cursor: pointer;
}

.icon-pick.on {
  border-color: var(--el-color-primary);
  background: var(--el-color-primary-light-9);
  color: var(--el-color-primary);
}

.color-pick {
  border: 2px solid transparent;
}

.color-pick.on {
  box-shadow: 0 0 0 2px #fff inset;
  border-color: var(--el-text-color-primary);
}

.tip {
  margin-left: 10px;
  font-size: 12px;
  color: var(--el-text-color-secondary);
}
</style>

<style>
.wf-designer-dialog .el-dialog__header {
  padding-bottom: 8px;
}

.wf-designer-dialog .el-dialog__body {
  padding-top: 0;
}
</style>
