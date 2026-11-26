<script setup lang="ts">
import { computed, ref, useTemplateRef } from 'vue'
import { ElMessage, ElMessageBox } from 'element-plus'
import { Refresh, WarningFilled } from '@element-plus/icons-vue'
import {
  actTask,
  cancelInstance,
  forceCancelInstance,
  getInstance,
  getMonitorInstance,
  getUserOptions,
  resubmitInstance,
  retryInstance,
  withdrawInstance,
} from '@/api/workflow'
import { useWorkflowStore } from '@/stores/workflow'
import { formatDateTime } from '@/types/operationLog'
import {
  ACTION_META,
  INSTANCE_STATUS,
  TASK_STATUS,
  type ActInput,
  type InstanceDetail,
  type MyTask,
  type UserOption,
} from '@/types/workflow'
import { formatDuration } from '@/utils/workflow'
import FlowViewer from './FlowViewer.vue'
import FormRenderer from './FormRenderer.vue'
import FormView from './FormView.vue'

const props = defineProps<{
  /** 流程监控：按数据权限查看，可强制作废和重试 */
  monitor?: boolean
  canForceCancel?: boolean
  canRetry?: boolean
}>()

const emit = defineEmits<{ changed: [] }>()

const workflow = useWorkflowStore()
const editRef = useTemplateRef('editRef')

const visible = ref(false)
const loading = ref(false)
const busy = ref('')
const detail = ref<InstanceDetail>()
const tab = ref<'form' | 'flow'>('form')
const instanceId = ref(0)

const taskId = ref(0)
const comment = ref('')
const returnTarget = ref('')
const pickUser = ref<number>()
const users = ref<UserOption[]>([])
const editing = ref(false)
const editForm = ref<Record<string, unknown>>({})
const editAssignees = ref<Record<string, number[]>>({})

const inst = computed(() => detail.value?.instance)
const status = computed(() => (inst.value ? INSTANCE_STATUS[inst.value.status] : undefined))
const task = computed<MyTask | undefined>(() => detail.value?.myTasks.find((t) => t.taskId === taskId.value))
const pendingTasks = computed(() => (detail.value?.tasks ?? []).filter((t) => t.status === 'pending'))
const actions = computed(() => [...(detail.value?.actions ?? [])].reverse())
const allNames = computed(() => ({ ...(detail.value?.userNames ?? {}) }))
/** 退回到「发起人本人」节点的待办，由发起人修改表单后提交 */
const resubmitTask = computed(() => !!task.value?.resubmit)

async function open(id: number, preferTask?: number) {
  instanceId.value = id
  visible.value = true
  tab.value = 'form'
  editing.value = false
  detail.value = undefined
  await load(preferTask)
}

async function load(preferTask?: number, keepInput = false) {
  loading.value = true
  try {
    const d = await (props.monitor ? getMonitorInstance(instanceId.value) : getInstance(instanceId.value))
    detail.value = d
    const keep = d.myTasks.find((t) => t.taskId === (preferTask ?? taskId.value))
    taskId.value = keep?.taskId ?? d.myTasks[0]?.taskId ?? 0
    if (keepInput && (keep || (editing.value && d.canResubmit))) return
    comment.value = ''
    returnTarget.value = ''
    pickUser.value = undefined
    if (task.value?.resubmit) startEdit()
    else editing.value = false
  } catch {
    if (!detail.value) visible.value = false
  } finally {
    loading.value = false
  }
}

function startEdit() {
  if (!detail.value) return
  editForm.value = structuredClone(detail.value.data ?? {})
  const assignees: Record<string, number[]> = {}
  for (const s of detail.value.select) assignees[s.nodeId] = [...(detail.value.assignees?.[s.nodeId] ?? [])]
  editAssignees.value = assignees
  editing.value = true
}

async function ensureUsers() {
  if (!users.value.length) users.value = await getUserOptions().catch(() => [])
}

async function run(key: string, fn: () => Promise<unknown>, success: string) {
  busy.value = key
  try {
    try {
      await fn()
    } catch {
      // 错误已由请求拦截器提示；流程可能已被他人推进，刷新到最新状态
      await load(undefined, true)
      return
    }
    ElMessage.success(success)
    emit('changed')
    workflow.refreshTodo()
    await load()
  } finally {
    busy.value = ''
  }
}

function act(input: ActInput, success: string) {
  if (!task.value) return
  const id = task.value.taskId
  return run(input.action, () => actTask(id, { ...input, comment: comment.value.trim() }), success)
}

async function approve() {
  if (resubmitTask.value) {
    if (!(await editRef.value?.validate())) return
    return act({ action: 'approve', form: editForm.value }, '已提交')
  }
  return act({ action: 'approve' }, '已同意')
}

function needComment(label: string) {
  if (comment.value.trim()) return true
  ElMessage.warning(`${label}时请填写审批意见`)
  return false
}

async function reject() {
  if (!needComment('驳回')) return
  const ok = await ElMessageBox.confirm('驳回后流程将结束，发起人需要重新发起申请。', '确认驳回', {
    type: 'warning',
    confirmButtonText: '驳回',
  }).then(() => true, () => false)
  if (ok) return act({ action: 'reject' }, '已驳回')
}

/** 取消输入框时返回 undefined */
function prompt(message: string, title: string, confirmButtonText: string, placeholder: string) {
  return ElMessageBox.prompt(message, title, {
    inputPlaceholder: placeholder,
    confirmButtonText,
    inputValidator: (v) => (v ?? '').length <= 500 || '不能超过500个字符',
  }).then((r) => r.value ?? '', () => undefined)
}

function doReturn() {
  if (!returnTarget.value) {
    ElMessage.warning('请选择退回到的节点')
    return
  }
  if (!needComment('退回')) return
  return act({ action: 'return', target: returnTarget.value }, '已退回')
}

function transfer(kind: 'transfer' | 'addSign') {
  if (!pickUser.value) {
    ElMessage.warning(kind === 'transfer' ? '请选择转交给谁' : '请选择加签人员')
    return
  }
  return act({ action: kind, userId: pickUser.value }, kind === 'transfer' ? '已转交' : '已加签')
}

async function withdraw() {
  const value = await prompt('撤回后流程结束，可以修改后重新发起。', '撤回申请', '撤回', '撤回原因（可选）')
  if (value !== undefined) return run('withdraw', () => withdrawInstance(instanceId.value, value), '已撤回')
}

async function cancel(force: boolean) {
  const value = await prompt(
    force ? '将以管理员身份作废该申请，所有待办会被取消。' : '作废后流程结束，所有待办会被取消。',
    force ? '强制作废' : '作废申请',
    '作废',
    '作废原因（可选）',
  )
  if (value !== undefined) return run('cancel', () => (force ? forceCancelInstance : cancelInstance)(instanceId.value, value), '已作废')
}

function retry() {
  return run('retry', () => retryInstance(instanceId.value), '已重新执行')
}

async function resubmit() {
  if (!(await editRef.value?.validate())) return
  for (const s of detail.value?.select ?? []) {
    if (!editAssignees.value[s.nodeId]?.length) {
      ElMessage.warning(`请为「${s.name}」选择审批人`)
      return
    }
  }
  return run(
    'resubmit',
    () => resubmitInstance(instanceId.value, { form: editForm.value, assignees: editAssignees.value, comment: comment.value.trim() }),
    '已重新提交',
  )
}

const userLabel = (u: UserOption) => (u.nickname ? `${u.nickname}（${u.username}）` : u.username)

defineExpose({ open })
</script>

<template>
  <el-drawer v-model="visible" size="min(1180px, 96vw)" :with-header="false" class="wf-instance-drawer" destroy-on-close>
    <div v-loading="loading && !detail" class="wrap">
      <template v-if="detail && inst">
        <header class="header">
          <div class="title-line">
            <h3>{{ inst.title }}</h3>
            <el-tag v-if="status" :type="status.type" disable-transitions>{{ status.label }}</el-tag>
            <el-button class="refresh" link :icon="Refresh" :loading="loading" @click="load()">刷新</el-button>
          </div>
          <div class="meta">
            <span>编号 {{ inst.id }}</span>
            <span>{{ inst.name }} · v{{ inst.version }}</span>
            <span>发起人 {{ inst.initiator || '-' }}{{ inst.deptName ? `（${inst.deptName}）` : '' }}</span>
            <span>发起于 {{ formatDateTime(inst.createdAt) }}</span>
            <span v-if="inst.finishedAt">结束于 {{ formatDateTime(inst.finishedAt) }} · 用时 {{ formatDuration(inst.createdAt, inst.finishedAt) }}</span>
            <span v-else-if="inst.current">当前 <b>{{ inst.current }}</b></span>
          </div>
          <el-alert v-if="inst.status === 'error'" type="error" :closable="false" show-icon :title="inst.error || '节点执行异常'" class="alert" />
          <el-alert
            v-else-if="inst.status === 'returned'"
            type="warning"
            :closable="false"
            show-icon
            title="申请已退回给发起人，修改后可重新提交"
            class="alert"
          />
        </header>

        <div class="main">
          <section class="left">
            <el-tabs v-model="tab">
              <el-tab-pane label="申请内容" name="form">
                <template v-if="editing">
                  <div class="edit-tip">修改申请内容后提交</div>
                  <FormRenderer ref="editRef" v-model="editForm" :schema="detail.form" :user-names="allNames" />
                  <template v-if="!resubmitTask">
                    <el-form label-position="top">
                      <el-form-item v-for="s in detail.select" :key="s.nodeId" :label="`${s.name} 审批人`" required>
                        <el-select v-model="editAssignees[s.nodeId]" multiple filterable class="full" @visible-change="ensureUsers">
                          <el-option v-for="u in users" :key="u.id" :value="u.id" :label="userLabel(u)" />
                          <el-option
                            v-for="id in (editAssignees[s.nodeId] ?? []).filter((x) => !users.some((u) => u.id === x))"
                            :key="`k${id}`"
                            :value="id"
                            :label="allNames[id] ?? `用户${id}`"
                          />
                        </el-select>
                      </el-form-item>
                    </el-form>
                  </template>
                </template>
                <FormView v-else :schema="detail.form" :data="detail.data" :user-names="allNames" />
                <div v-if="Object.keys(detail.vars ?? {}).length" class="vars">
                  <div class="section-title">流程变量</div>
                  <el-descriptions :column="2" border size="small">
                    <el-descriptions-item v-for="(v, k) in detail.vars" :key="k" :label="String(k)">
                      <code>{{ typeof v === 'object' ? JSON.stringify(v) : String(v) }}</code>
                    </el-descriptions-item>
                  </el-descriptions>
                </div>
              </el-tab-pane>
              <el-tab-pane label="流程图" name="flow" lazy>
                <div class="flow">
                  <FlowViewer :graph="detail.graph" :node-states="detail.nodeStates" :done-edges="detail.doneEdges" />
                </div>
              </el-tab-pane>
            </el-tabs>
          </section>

          <section class="right">
            <div class="section-title">审批进度</div>
            <div v-if="pendingTasks.length" class="pending">
              <div v-for="t in pendingTasks" :key="t.id" class="pending-item">
                <span class="dot" />
                <span class="who">{{ t.assignee || `用户${t.assigneeId}` }}</span>
                <span class="where">{{ t.nodeName }}</span>
                <span class="wait">已等待 {{ formatDuration(t.createdAt) }}</span>
                <el-tag v-if="t.dueAt && new Date(t.dueAt) < new Date()" size="small" type="danger" disable-transitions>超时</el-tag>
              </div>
            </div>
            <el-timeline class="timeline">
              <el-timeline-item
                v-for="a in actions"
                :key="a.id"
                :color="ACTION_META[a.action]?.color"
                :timestamp="formatDateTime(a.createdAt)"
                placement="top"
              >
                <div class="act">
                  <b>{{ a.userName || '系统' }}</b>
                  <span class="act-label" :style="{ color: ACTION_META[a.action]?.color }">{{ ACTION_META[a.action]?.label ?? a.action }}</span>
                  <span v-if="a.nodeName" class="act-node">{{ a.nodeName }}</span>
                  <span v-if="a.toNode" class="act-node">→ {{ a.toNode }}</span>
                </div>
                <div v-if="a.comment" class="act-comment">{{ a.comment }}</div>
                <div v-if="a.detail" class="act-detail">{{ a.detail }}</div>
              </el-timeline-item>
            </el-timeline>
            <details v-if="detail.tasks.some((t) => t.status !== 'pending')" class="all-tasks">
              <summary>全部审批人（{{ detail.tasks.length }}）</summary>
              <div v-for="t in detail.tasks" :key="t.id" class="task-row">
                <span>{{ t.nodeName }}</span>
                <span>{{ t.assignee || `用户${t.assigneeId}` }}<template v-if="t.fromUser">（{{ t.fromUser }} 转交/加签）</template></span>
                <el-tag size="small" :type="TASK_STATUS[t.status].type" disable-transitions>{{ TASK_STATUS[t.status].label }}</el-tag>
              </div>
            </details>
          </section>
        </div>

        <footer v-if="task || editing || detail.canWithdraw || detail.canCancel || detail.canResubmit || monitor" class="footer">
          <template v-if="task">
            <div v-if="detail.myTasks.length > 1" class="task-pick">
              <span>处理节点</span>
              <el-radio-group v-model="taskId" size="small" @change="resubmitTask ? startEdit() : (editing = false)">
                <el-radio-button v-for="t in detail.myTasks" :key="t.taskId" :value="t.taskId">{{ t.nodeName }}</el-radio-button>
              </el-radio-group>
            </div>
            <div class="action-box">
              <div class="action-title">
                <el-icon><WarningFilled /></el-icon>
                待您处理：<b>{{ task.nodeName }}</b>
              </div>
              <el-input v-model="comment" type="textarea" :rows="2" maxlength="500" show-word-limit placeholder="审批意见（驳回、退回时必填）" />
              <div class="action-row">
                <el-button type="primary" :loading="busy === 'approve'" @click="approve">{{ resubmitTask ? '提交' : '同意' }}</el-button>
                <el-button v-if="task.allowReject" type="danger" plain :loading="busy === 'reject'" @click="reject">驳回</el-button>
                <template v-if="task.returnTargets.length">
                  <el-select v-model="returnTarget" placeholder="退回到" class="target">
                    <el-option v-for="t in task.returnTargets" :key="t.nodeId" :value="t.nodeId" :label="t.name" />
                  </el-select>
                  <el-button type="warning" plain :loading="busy === 'return'" @click="doReturn">退回</el-button>
                </template>
                <template v-if="task.allowTransfer || task.allowAddSign">
                  <el-divider direction="vertical" />
                  <el-select v-model="pickUser" filterable clearable placeholder="选择人员" class="target" @visible-change="ensureUsers">
                    <el-option v-for="u in users" :key="u.id" :value="u.id" :label="userLabel(u)" />
                  </el-select>
                  <el-button v-if="task.allowTransfer" :loading="busy === 'transfer'" @click="transfer('transfer')">转交</el-button>
                  <el-button v-if="task.allowAddSign" :loading="busy === 'addSign'" @click="transfer('addSign')">加签</el-button>
                </template>
              </div>
            </div>
          </template>
          <div class="owner-row">
            <template v-if="!task && editing">
              <el-input v-model="comment" maxlength="500" placeholder="修改说明（可选）" class="grow" />
              <el-button @click="editing = false">取消</el-button>
              <el-button type="primary" :loading="busy === 'resubmit'" @click="resubmit">重新提交</el-button>
            </template>
            <template v-else>
              <el-button v-if="detail.canResubmit && !editing" type="primary" @click="startEdit(); tab = 'form'">修改并重新提交</el-button>
              <el-button v-if="detail.canWithdraw" :loading="busy === 'withdraw'" @click="withdraw">撤回</el-button>
              <el-button v-if="detail.canCancel" type="danger" plain :loading="busy === 'cancel'" @click="cancel(false)">作废</el-button>
            </template>
            <template v-if="monitor">
              <el-button v-if="canRetry && inst.status === 'error'" type="primary" :loading="busy === 'retry'" @click="retry">重试异常节点</el-button>
              <el-button
                v-if="canForceCancel && ['running', 'returned', 'error'].includes(inst.status)"
                type="danger"
                plain
                :loading="busy === 'cancel'"
                @click="cancel(true)"
              >强制作废</el-button>
            </template>
            <el-button class="close" @click="visible = false">关闭</el-button>
          </div>
        </footer>
      </template>
    </div>
  </el-drawer>
</template>

<style scoped>
.wrap {
  display: flex;
  flex-direction: column;
  height: 100%;
  min-height: 300px;
}

.header {
  padding-bottom: 12px;
  border-bottom: 1px solid var(--el-border-color-lighter);
}

.title-line {
  display: flex;
  align-items: center;
  gap: 10px;
}

.title-line h3 {
  margin: 0;
  font-size: 18px;
  font-weight: 600;
}

.refresh {
  margin-left: auto;
}

.meta {
  display: flex;
  flex-wrap: wrap;
  gap: 4px 18px;
  margin-top: 8px;
  font-size: 13px;
  color: var(--el-text-color-secondary);
}

.meta b {
  color: var(--el-color-warning);
  font-weight: 500;
}

.alert {
  margin-top: 10px;
}

.main {
  display: flex;
  flex: 1;
  gap: 20px;
  min-height: 0;
  padding-top: 4px;
}

.left {
  flex: 1;
  min-width: 0;
  overflow-y: auto;
}

.right {
  width: 360px;
  flex-shrink: 0;
  padding: 12px 0 0 20px;
  border-left: 1px solid var(--el-border-color-lighter);
  overflow-y: auto;
}

.flow {
  height: min(560px, calc(100vh - 320px));
}

.section-title {
  margin: 0 0 12px;
  font-size: 14px;
  font-weight: 600;
}

.vars {
  margin-top: 18px;
}

.edit-tip {
  margin-bottom: 8px;
  font-size: 12px;
  color: var(--el-color-warning);
}

.pending {
  margin-bottom: 14px;
  padding: 8px 12px;
  border-radius: 6px;
  background: var(--el-color-warning-light-9);
}

.pending-item {
  display: flex;
  align-items: center;
  gap: 8px;
  padding: 3px 0;
  font-size: 13px;
}

.pending .dot {
  width: 8px;
  height: 8px;
  border-radius: 50%;
  background: var(--el-color-warning);
  animation: blink 1.4s ease-in-out infinite;
}

@keyframes blink {
  50% {
    opacity: 0.3;
  }
}

.pending .where {
  color: var(--el-text-color-secondary);
}

.pending .wait {
  margin-left: auto;
  font-size: 12px;
  color: var(--el-text-color-secondary);
}

.timeline {
  padding-left: 2px;
}

.act {
  display: flex;
  flex-wrap: wrap;
  align-items: baseline;
  gap: 6px;
  font-size: 13px;
}

.act-node {
  color: var(--el-text-color-secondary);
}

.act-comment {
  margin-top: 6px;
  padding: 6px 10px;
  border-radius: 4px;
  background: var(--el-fill-color-light);
  font-size: 13px;
  white-space: pre-wrap;
  word-break: break-word;
}

.act-detail {
  margin-top: 4px;
  font-size: 12px;
  color: var(--el-text-color-secondary);
  word-break: break-all;
}

.all-tasks {
  margin-top: 4px;
  font-size: 13px;
}

.all-tasks summary {
  cursor: pointer;
  color: var(--el-color-primary);
}

.task-row {
  display: grid;
  grid-template-columns: 1fr 1.4fr auto;
  gap: 8px;
  align-items: center;
  padding: 5px 0;
  border-bottom: 1px dashed var(--el-border-color-lighter);
}

.footer {
  padding-top: 12px;
  border-top: 1px solid var(--el-border-color-lighter);
}

.task-pick {
  display: flex;
  align-items: center;
  gap: 10px;
  margin-bottom: 8px;
  font-size: 13px;
}

.action-box {
  margin-bottom: 10px;
  padding: 10px 12px;
  border: 1px solid var(--el-color-primary-light-7);
  border-radius: 6px;
  background: var(--el-color-primary-light-9);
}

.action-title {
  display: flex;
  align-items: center;
  gap: 4px;
  margin-bottom: 8px;
  font-size: 13px;
  color: var(--el-color-primary);
}

.action-row {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 8px;
  margin-top: 10px;
}

.action-row .el-button + .el-button {
  margin-left: 0;
}

.target {
  width: 160px;
}

.owner-row {
  display: flex;
  align-items: center;
  gap: 8px;
}

.owner-row .el-button + .el-button {
  margin-left: 0;
}

.owner-row .close {
  margin-left: auto;
}

.grow {
  flex: 1;
}

.full {
  width: 100%;
}

@media (max-width: 900px) {
  .main {
    flex-direction: column;
  }

  .right {
    width: auto;
    padding-left: 0;
    border-left: none;
  }
}
</style>
