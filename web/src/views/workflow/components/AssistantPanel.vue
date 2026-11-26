<script lang="ts">
import type { FormSchema, Problem, WfGraph } from '@/types/workflow'
import type { GraphChanges, ProposalState } from '@/utils/workflowAssist'

interface Design {
  graph: WfGraph
  form: FormSchema
}

interface Proposal extends Design {
  problems: Problem[]
  changes: GraphChanges
  formChanged: boolean
  /** 提问时的流程，应用前据此判断生成期间是否又有手动修改 */
  base: string
}

interface Turn {
  id: number
  role: 'user' | 'assistant'
  content: string
  pending?: boolean
  progress?: number
  reasoning?: string
  note?: string
  error?: string
  proposal?: Proposal
  state?: ProposalState
  before?: Design
  /** 应用后的流程，撤销前据此判断之后是否又有修改 */
  after?: string
}

/** 按流程保存对话，在同一页面内重新打开设计器时继续 */
const conversations = new Map<number, Turn[]>()
</script>

<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, ref, useTemplateRef, watch } from 'vue'
import { ElMessageBox } from 'element-plus'
import { Delete, Loading, MagicStick, Promotion, RefreshLeft, VideoPause, View, WarningFilled } from '@element-plus/icons-vue'
import { streamWorkflowAssist } from '@/api/workflow'
import type { AssistStreamEvent, GraphNode } from '@/types/workflow'
import { nodeName } from '@/utils/workflow'
import { assistMessages, diffGraph, hasChanges, prepareProposal, sameForm } from '@/utils/workflowAssist'
import FlowViewer from './FlowViewer.vue'

const props = defineProps<{
  definitionId?: number
  name: string
  /** 设计器中最新的流程图和表单，包括手动的修改 */
  current: () => Design
}>()

const emit = defineEmits<{ apply: [design: Design & { problems: Problem[] }] }>()

const AUTO_APPLY_KEY = 'wf-assistant-auto-apply'
const SUGGESTIONS = [
  '请假流程：3天以内部门负责人审批，超过3天再由总经理审批',
  '报销流程：部门负责人审批，金额大于1000时还需要财务审批',
  '帮我检查并修复当前流程的问题',
]

const listRef = useTemplateRef('listRef')
const turns = ref<Turn[]>([])
const input = ref('')
const busy = ref(false)
const autoApply = ref(localStorage.getItem(AUTO_APPLY_KEY) === '1')
const previewing = ref<Proposal>()
let controller: AbortController | undefined
let seq = 0

const plain = <T,>(v: T): T => JSON.parse(JSON.stringify(v)) as T
const keyOf = (d: Design) => JSON.stringify([d.graph, d.form])

const lastApplied = computed(() => [...turns.value].reverse().find((t) => t.state === 'applied')?.id)

watch(
  () => props.definitionId,
  (id, prev) => {
    controller?.abort()
    if (prev !== undefined) conversations.set(prev, turns.value)
    turns.value = id !== undefined ? conversations.get(id) ?? [] : []
    scrollToEnd()
  },
  { immediate: true },
)

watch(autoApply, (on) => localStorage.setItem(AUTO_APPLY_KEY, on ? '1' : '0'))

function scrollToEnd() {
  nextTick(() => {
    const el = listRef.value
    if (el) el.scrollTop = el.scrollHeight
  })
}

async function send(text = input.value) {
  const content = text.trim()
  if (!content || busy.value) return
  const cur = plain(props.current())
  const history = assistMessages(turns.value)
  turns.value.push({ id: ++seq, role: 'user', content })
  turns.value.push({ id: ++seq, role: 'assistant', content: '', pending: true, progress: 0 })
  const reply = turns.value[turns.value.length - 1]!
  input.value = ''
  busy.value = true
  scrollToEnd()
  const ctrl = new AbortController()
  controller = ctrl
  let finished = false
  const onEvent = (e: AssistStreamEvent) => {
    if (ctrl.signal.aborted) return
    switch (e.type) {
      case 'delta':
        reply.progress = (reply.progress ?? 0) + (e.content?.length ?? 0)
        if (e.reasoning) reply.reasoning = ((reply.reasoning ?? '') + e.reasoning).slice(-2000)
        break
      case 'attempt':
        reply.note = `${e.message}（第 ${e.attempt} 次）`
        reply.progress = 0
        reply.reasoning = ''
        break
      case 'result':
        finished = true
        onResult(reply, cur, e)
        break
      case 'error':
        finished = true
        reply.error = e.message
        break
    }
    scrollToEnd()
  }
  try {
    await streamWorkflowAssist({ name: props.name, messages: [...history, { role: 'user', content }], graph: cur.graph, form: cur.form }, onEvent, ctrl.signal)
    if (!finished && !ctrl.signal.aborted) reply.error = '连接已断开，请重试'
  } catch (err) {
    if (!ctrl.signal.aborted) reply.error = (err as Error).message || '请求失败'
  } finally {
    if (ctrl.signal.aborted && !finished) reply.error = '已停止生成'
    reply.pending = false
    if (controller === ctrl) {
      controller = undefined
      busy.value = false
    }
    scrollToEnd()
  }
}

function onResult(reply: Turn, cur: Design, e: Extract<AssistStreamEvent, { type: 'result' }>) {
  const graph = prepareProposal(cur.graph, e.graph, e.form.fields)
  const changes = diffGraph(cur.graph, graph)
  const formChanged = !sameForm(cur.form, e.form)
  reply.content = e.reply || '已生成方案'
  reply.note = undefined
  if (!hasChanges(changes) && !formChanged) {
    reply.note = '流程没有变化'
    return
  }
  reply.proposal = { graph, form: e.form, problems: e.problems, changes, formChanged, base: keyOf(cur) }
  reply.state = 'proposed'
  if (autoApply.value) apply(reply, true)
}

function stop() {
  controller?.abort()
}

function onKeydown(e: KeyboardEvent) {
  if (e.key === 'Enter' && !e.shiftKey && !e.isComposing) {
    e.preventDefault()
    send()
  }
}

async function confirm(message: string, button: string): Promise<boolean> {
  return ElMessageBox.confirm(message, 'AI 设计', { type: 'warning', confirmButtonText: button, cancelButtonText: '取消' }).then(
    () => true,
    () => false,
  )
}

async function apply(turn: Turn, auto = false) {
  const p = turn.proposal
  if (!p) return
  const now = plain(props.current())
  if (keyOf(now) !== p.base) {
    if (auto) return
    if (!(await confirm('AI 生成期间流程图或表单又有修改，应用方案会覆盖这些修改。是否继续？', '仍然应用'))) return
  }
  turn.before = now
  emit('apply', { graph: plain(p.graph), form: plain(p.form), problems: plain(p.problems) })
  turn.after = keyOf(plain(props.current()))
  turn.state = 'applied'
}

async function revert(turn: Turn) {
  if (!turn.before) return
  if (keyOf(plain(props.current())) !== turn.after && !(await confirm('应用方案后流程又有修改，撤销会一并丢弃这些修改。是否继续？', '撤销'))) return
  emit('apply', { ...plain(turn.before), problems: [] })
  turn.state = 'reverted'
}

function discard(turn: Turn) {
  turn.state = 'discarded'
}

async function clear() {
  if (busy.value || !turns.value.length) return
  if (await confirm('清空后 AI 不再参考之前的对话，已应用的修改会保留。', '清空')) turns.value = []
}

const previewStates = computed<Record<string, string>>(() => {
  const p = previewing.value
  if (!p) return {}
  const out: Record<string, string> = {}
  p.changes.added.forEach((n) => (out[n.id] = 'active'))
  p.changes.modified.forEach((n) => (out[n.id] = 'done'))
  return out
})

function names(list: GraphNode[]): string {
  return list.map(nodeName).join('、')
}

function edgeSummary(c: GraphChanges): string {
  return [c.addedEdges && `+${c.addedEdges}`, c.removedEdges && `−${c.removedEdges}`, c.modifiedEdges && `改${c.modifiedEdges}`].filter(Boolean).join(' ')
}

onBeforeUnmount(() => {
  controller?.abort()
  if (props.definitionId !== undefined) conversations.set(props.definitionId, turns.value)
})
</script>

<template>
  <div class="assistant">
    <div class="head">
      <el-icon class="logo"><MagicStick /></el-icon>
      <span class="title">AI 设计助手</span>
      <el-tooltip content="生成后直接应用到画布，仍可撤销" :show-after="400">
        <el-switch v-model="autoApply" size="small" inline-prompt active-text="自动应用" inactive-text="手动确认" />
      </el-tooltip>
      <el-tooltip content="清空对话" :show-after="400">
        <el-button text size="small" :icon="Delete" :disabled="busy || !turns.length" @click="clear" />
      </el-tooltip>
    </div>

    <div ref="listRef" class="list">
      <div v-if="!turns.length" class="empty">
        <p>描述你想要的审批流程，AI 会在当前画布的基础上生成或修改；可以一直追加要求，也可以随时在画布上手动调整，AI 下次会以调整后的流程为准。</p>
        <div class="suggestions">
          <button v-for="s in SUGGESTIONS" :key="s" class="suggestion" @click="send(s)">{{ s }}</button>
        </div>
      </div>

      <template v-for="t in turns" :key="t.id">
        <div v-if="t.role === 'user'" class="msg user">{{ t.content }}</div>
        <div v-else class="msg ai">
          <div v-if="t.pending" class="pending">
            <el-icon class="spin"><Loading /></el-icon>
            <span>正在设计流程{{ t.progress ? `，已生成 ${t.progress} 字` : '…' }}</span>
          </div>
          <div v-if="t.note" class="note">{{ t.note }}</div>
          <details v-if="t.pending && t.reasoning" class="reasoning">
            <summary>思考过程</summary>
            <div>{{ t.reasoning }}</div>
          </details>
          <div v-if="t.content" class="reply">{{ t.content }}</div>
          <el-alert v-if="t.error" :title="t.error" type="error" :closable="false" show-icon />

          <div v-if="t.proposal" class="proposal" :class="t.state">
            <div class="chips">
              <el-tag v-if="t.proposal.changes.added.length" type="success" size="small" disable-transitions>新增 {{ t.proposal.changes.added.length }}</el-tag>
              <el-tag v-if="t.proposal.changes.modified.length" type="primary" size="small" disable-transitions>修改 {{ t.proposal.changes.modified.length }}</el-tag>
              <el-tag v-if="t.proposal.changes.removed.length" type="danger" size="small" disable-transitions>删除 {{ t.proposal.changes.removed.length }}</el-tag>
              <el-tag v-if="edgeSummary(t.proposal.changes)" type="info" size="small" disable-transitions>连线 {{ edgeSummary(t.proposal.changes) }}</el-tag>
              <el-tag v-if="t.proposal.formChanged" type="warning" size="small" disable-transitions>表单已修改</el-tag>
            </div>
            <ul class="detail">
              <li v-if="t.proposal.changes.added.length"><b>新增：</b>{{ names(t.proposal.changes.added) }}</li>
              <li v-if="t.proposal.changes.modified.length"><b>修改：</b>{{ names(t.proposal.changes.modified) }}</li>
              <li v-if="t.proposal.changes.removed.length"><b>删除：</b>{{ names(t.proposal.changes.removed) }}</li>
            </ul>
            <div v-if="t.proposal.problems.length" class="problems">
              <div><el-icon><WarningFilled /></el-icon>还有 {{ t.proposal.problems.length }} 个问题，应用后可在画布上继续修改：</div>
              <ul>
                <li v-for="(p, i) in t.proposal.problems.slice(0, 5)" :key="i">{{ p.message }}</li>
                <li v-if="t.proposal.problems.length > 5">……</li>
              </ul>
            </div>
            <div class="actions">
              <el-button size="small" :icon="View" @click="previewing = t.proposal">预览</el-button>
              <template v-if="t.state === 'proposed'">
                <el-button size="small" type="primary" @click="apply(t)">应用到画布</el-button>
                <el-button size="small" text @click="discard(t)">放弃</el-button>
              </template>
              <template v-else-if="t.state === 'applied'">
                <span class="state ok">已应用</span>
                <el-button v-if="t.id === lastApplied" size="small" text :icon="RefreshLeft" @click="revert(t)">撤销</el-button>
              </template>
              <span v-else-if="t.state === 'discarded'" class="state">已放弃</span>
              <span v-else-if="t.state === 'reverted'" class="state">已撤销</span>
            </div>
          </div>
        </div>
      </template>
    </div>

    <div class="composer">
      <el-input
        v-model="input"
        type="textarea"
        :autosize="{ minRows: 2, maxRows: 6 }"
        maxlength="2000"
        resize="none"
        :placeholder="turns.length ? '继续描述修改，如：在审批后加一个财务审批' : '描述流程，如：采购申请先部门审批，金额超过5万再总经理审批'"
        @keydown="onKeydown"
      />
      <div class="composer-bar">
        <span class="tip">Enter 发送，Shift+Enter 换行</span>
        <el-button v-if="busy" size="small" :icon="VideoPause" @click="stop">停止</el-button>
        <el-button v-else size="small" type="primary" :icon="Promotion" :disabled="!input.trim()" @click="send()">发送</el-button>
      </div>
    </div>

    <el-dialog :model-value="!!previewing" title="预览 AI 方案" width="80vw" append-to-body @close="previewing = undefined">
      <div v-if="previewing" class="preview">
        <FlowViewer :graph="previewing.graph" :node-states="previewStates" :done-edges="previewing.changes.changedEdges" hide-legend />
        <div class="legend">
          <span><i class="added" />新增</span>
          <span><i class="modified" />修改</span>
          <span><i class="same" />未变</span>
          <span v-if="previewing.changes.removed.length">删除：{{ names(previewing.changes.removed) }}</span>
        </div>
      </div>
    </el-dialog>
  </div>
</template>

<style scoped>
.assistant {
  display: flex;
  flex-direction: column;
  height: 100%;
  min-height: 0;
  border: 1px solid var(--el-border-color-lighter);
  border-radius: 6px;
  background: #fff;
  overflow: hidden;
}

.head {
  display: flex;
  align-items: center;
  gap: 8px;
  padding: 8px 12px;
  border-bottom: 1px solid var(--el-border-color-lighter);
}

.logo {
  color: var(--el-color-primary);
  font-size: 16px;
}

.title {
  flex: 1;
  font-size: 14px;
  font-weight: 600;
}

.list {
  flex: 1;
  min-height: 0;
  padding: 12px;
  overflow-y: auto;
  background: var(--el-fill-color-extra-light);
}

.empty p {
  margin: 0 0 12px;
  font-size: 13px;
  line-height: 1.7;
  color: var(--el-text-color-secondary);
}

.suggestions {
  display: flex;
  flex-direction: column;
  gap: 8px;
}

.suggestion {
  padding: 8px 10px;
  border: 1px solid var(--el-border-color-lighter);
  border-radius: 6px;
  background: #fff;
  color: var(--el-text-color-regular);
  font-size: 13px;
  line-height: 1.5;
  text-align: left;
  cursor: pointer;
  transition: border-color 0.15s, color 0.15s;
}

.suggestion:hover {
  border-color: var(--el-color-primary-light-5);
  color: var(--el-color-primary);
}

.msg {
  margin-bottom: 12px;
  font-size: 13px;
  line-height: 1.6;
  white-space: pre-wrap;
  word-break: break-word;
}

.msg.user {
  margin-left: 32px;
  padding: 8px 12px;
  border-radius: 8px 8px 2px 8px;
  background: var(--el-color-primary-light-9);
  color: var(--el-text-color-primary);
}

.msg.ai {
  margin-right: 12px;
  padding: 10px 12px;
  border: 1px solid var(--el-border-color-lighter);
  border-radius: 8px 8px 8px 2px;
  background: #fff;
}

.pending {
  display: flex;
  align-items: center;
  gap: 6px;
  color: var(--el-text-color-secondary);
}

.spin {
  animation: spin 1s linear infinite;
}

@keyframes spin {
  to {
    transform: rotate(360deg);
  }
}

.note {
  margin-top: 4px;
  font-size: 12px;
  color: var(--el-color-warning-dark-2);
}

.reasoning {
  margin-top: 6px;
  font-size: 12px;
  color: var(--el-text-color-secondary);
}

.reasoning summary {
  cursor: pointer;
  user-select: none;
}

.reasoning div {
  max-height: 120px;
  margin-top: 4px;
  overflow-y: auto;
}

.reply + .el-alert,
.pending + .el-alert {
  margin-top: 8px;
}

.proposal {
  margin-top: 10px;
  padding-top: 10px;
  border-top: 1px dashed var(--el-border-color);
  white-space: normal;
}

.proposal.discarded,
.proposal.reverted {
  opacity: 0.6;
}

.chips {
  display: flex;
  flex-wrap: wrap;
  gap: 6px;
}

.detail {
  margin: 8px 0 0;
  padding: 0;
  list-style: none;
  font-size: 12px;
  color: var(--el-text-color-regular);
}

.problems {
  margin-top: 8px;
  padding: 6px 8px;
  border-radius: 4px;
  background: var(--el-color-warning-light-9);
  font-size: 12px;
  color: var(--el-color-warning-dark-2);
}

.problems > div {
  display: flex;
  align-items: center;
  gap: 4px;
}

.problems ul {
  margin: 4px 0 0;
  padding-left: 18px;
}

.actions {
  display: flex;
  align-items: center;
  gap: 4px;
  margin-top: 10px;
}

.state {
  margin-left: 8px;
  font-size: 12px;
  color: var(--el-text-color-secondary);
}

.state.ok {
  color: var(--el-color-success);
}

.composer {
  padding: 10px 12px;
  border-top: 1px solid var(--el-border-color-lighter);
}

.composer-bar {
  display: flex;
  align-items: center;
  justify-content: space-between;
  margin-top: 8px;
}

.tip {
  font-size: 12px;
  color: var(--el-text-color-placeholder);
}

.preview {
  height: 65vh;
  display: flex;
  flex-direction: column;
  gap: 8px;
}

.preview > :first-child {
  flex: 1;
}

.legend {
  display: flex;
  flex-wrap: wrap;
  gap: 16px;
  font-size: 12px;
  color: var(--el-text-color-secondary);
}

.legend span {
  display: inline-flex;
  align-items: center;
  gap: 4px;
}

.legend i {
  width: 10px;
  height: 10px;
  border: 2px solid;
  border-radius: 2px;
}

.legend .added {
  border-color: #f59e0b;
}

.legend .modified {
  border-color: #18a058;
}

.legend .same {
  border-color: #c0c4cc;
  background: #dcdfe6;
}
</style>
