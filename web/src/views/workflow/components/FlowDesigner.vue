<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref, shallowRef, useTemplateRef } from 'vue'
import { ElMessage } from 'element-plus'
import {
  Aim,
  Back,
  CircleCheck,
  CopyDocument,
  Delete,
  DocumentCopy,
  Download,
  FullScreen,
  Right,
  Scissor,
  Select,
  WarningFilled,
  ZoomIn,
  ZoomOut,
} from '@element-plus/icons-vue'
import LogicFlow from '@logicflow/core'
import { Snapshot } from '@logicflow/extension'
import '@logicflow/core/lib/style/index.css'
import {
  NODE_META,
  type EdgeProps,
  type FormField,
  type GraphEdge,
  type GraphNode,
  type NodeProps,
  type Problem,
  type RoleOption,
  type UserOption,
  type WfGraph,
  type WfNodeType,
} from '@/types/workflow'
import { cleanGraph, defaultNodeProps, diffRejectEdges, newId, textOf } from '@/utils/workflow'
import { registerWorkflowElements } from './lf/register'
import NodePanel from './NodePanel.vue'

const props = defineProps<{
  name: string
  fields: FormField[]
  users: UserOption[]
  roles: RoleOption[]
  /** HTTP 节点只允许超级管理员配置 */
  canHttp: boolean
  saving?: boolean
}>()

const emit = defineEmits<{ save: []; change: [] }>()

const rootRef = useTemplateRef('rootRef')
const canvasRef = useTemplateRef('canvasRef')
let lf: LogicFlow | undefined

const graph = shallowRef<WfGraph>({ nodes: [], edges: [] })
const selectedId = ref('')
const selectedCount = ref(0)
const undoAble = ref(false)
const redoAble = ref(false)
const zoom = ref(100)
const problems = ref<Problem[]>([])
const problemsOpen = ref(true)
let clipboard: WfGraph | undefined
let pasteTimes = 0
let syncing = false

const selected = computed<{ kind: 'node'; data: GraphNode } | { kind: 'edge'; data: GraphEdge } | undefined>(() => {
  if (!selectedId.value || selectedCount.value > 1) return undefined
  const node = graph.value.nodes.find((n) => n.id === selectedId.value)
  if (node) return { kind: 'node', data: node }
  const edge = graph.value.edges.find((e) => e.id === selectedId.value)
  return edge ? { kind: 'edge', data: edge } : undefined
})

const palette: { title: string; items: WfNodeType[] }[] = [
  { title: '节点', items: ['wf-start', 'wf-approve', 'wf-http', 'wf-script', 'wf-success', 'wf-fail'] },
  { title: '逻辑控制', items: ['wf-decision', 'wf-parallel', 'wf-join'] },
]

const PALETTE_LABEL: Partial<Record<WfNodeType, string>> = { 'wf-approve': '事件/审批' }

function raw(): WfGraph {
  return (lf?.getGraphRawData() as unknown as WfGraph) ?? { nodes: [], edges: [] }
}

function refresh() {
  graph.value = raw()
  const sel = lf ? [...lf.graphModel.selectElements.keys()] : []
  selectedCount.value = sel.length
  if (sel.length === 1) selectedId.value = sel[0]!
  else if (!sel.length) selectedId.value = ''
}

function startDrag(type: WfNodeType) {
  if (!lf) return
  if (type === 'wf-http' && !props.canHttp) {
    ElMessage.warning('HTTP 节点只能由超级管理员配置')
    return
  }
  if (type === 'wf-start' && graph.value.nodes.some((n) => n.type === 'wf-start')) {
    ElMessage.warning('流程只能有一个开始节点')
    return
  }
  lf.dnd.startDrag({ type, text: NODE_META[type].label, properties: defaultNodeProps(type) })
}

/** 按审批节点的退回目标同步红色退回连线；删除节点或改动连线后，失效的退回目标一并清掉 */
function syncRejectEdges() {
  if (!lf || syncing) return
  syncing = true
  try {
    const diff = diffRejectEdges(raw())
    for (const [id, targets] of Object.entries(diff.props)) {
      const model = lf.getNodeModelById(id)
      if (model) lf.setProperties(id, { ...model.properties, returnTargets: targets })
    }
    diff.remove.forEach((id) => lf!.deleteEdge(id))
    diff.add.forEach((e) => lf!.addEdge(e as unknown as LogicFlow.EdgeConfig))
    diff.rename.forEach((r) => lf!.updateText(r.id, r.text))
  } finally {
    syncing = false
  }
  refresh()
}

function onEdgeAdd({ data }: { data: LogicFlow.EdgeData }) {
  if (!lf || syncing || data.type !== 'wf-flow') return
  const g = raw()
  const source = g.nodes.find((n) => n.id === data.sourceNodeId)
  const target = g.nodes.find((n) => n.id === data.targetNodeId)
  let error = ''
  if (!source || !target) error = '连线两端必须是节点'
  else if (source.id === target.id) error = '不能连向自己'
  else if (source.type === 'wf-success' || source.type === 'wf-fail') error = '结束节点之后不能再连线'
  else if (target.type === 'wf-start') error = '不能连回开始节点，需要重新处理时请在审批节点配置退回'
  else if (g.edges.some((e) => e.id !== data.id && e.type === 'wf-flow' && e.sourceNodeId === source.id && e.targetNodeId === target.id))
    error = '这两个节点之间已有连线'
  if (error) {
    lf.deleteEdge(data.id)
    ElMessage.warning(error)
    return
  }
  if (source!.type === 'wf-decision') {
    const outs = g.edges.filter((e) => e.type === 'wf-flow' && e.sourceNodeId === source!.id)
    if (!outs.some((e) => e.properties?.isDefault)) {
      lf.setProperties(data.id, { isDefault: true })
      lf.updateText(data.id, '默认')
    }
    lf.selectElementById(data.id)
  }
  syncRejectEdges()
}

function onNodeAdd({ data }: { data: LogicFlow.NodeData }) {
  if (!lf) return
  const starts = raw().nodes.filter((n) => n.type === 'wf-start')
  if (data.type === 'wf-start' && starts.length > 1) {
    lf.deleteNode(data.id)
    ElMessage.warning('流程只能有一个开始节点')
    return
  }
  lf.selectElementById(data.id)
  refresh()
}

function init() {
  if (!canvasRef.value) return
  lf = new LogicFlow({
    container: canvasRef.value,
    grid: { size: 16, visible: true, type: 'dot', config: { color: '#c3c8d1', thickness: 1.4 } },
    background: { backgroundColor: '#f7f8fb' },
    keyboard: { enabled: false },
    edgeType: 'wf-flow',
    snapline: true,
    textEdit: true,
    nodeTextDraggable: false,
    edgeTextDraggable: true,
    adjustEdge: true,
    hoverOutline: true,
    stopScrollGraph: false,
    plugins: [Snapshot],
  })
  lf.setTheme({
    anchor: { r: 4, fill: '#fff', stroke: '#2f7cf6', hover: { r: 6, fill: '#2f7cf6', stroke: '#2f7cf6', fillOpacity: 0.4 } },
    anchorLine: { stroke: '#2f7cf6', strokeWidth: 1.5, strokeDasharray: '4 4' },
    snapline: { stroke: '#2f7cf6', strokeWidth: 1 },
    outline: { stroke: '#2f7cf6', strokeDasharray: '3 3', hover: { stroke: '#8fb6fb' } },
    arrow: { offset: 8, verticalLength: 4 },
    edgeText: { textWidth: 120, fontSize: 12, background: { fill: '#fff' } },
  })
  registerWorkflowElements(lf)
  lf.on('history:change', ({ data }: { data: { undoAble: boolean; redoAble: boolean } }) => {
    undoAble.value = data.undoAble
    redoAble.value = data.redoAble
    refresh()
    emit('change')
  })
  lf.on('node:dnd-add', onNodeAdd)
  lf.on('edge:add', onEdgeAdd)
  lf.on('node:delete,edge:delete', () => syncRejectEdges())
  lf.on('text:update', () => syncRejectEdges())
  lf.on('edge:exchange-node', () => syncRejectEdges())
  lf.on('node:click,edge:click,blank:click,selection:mouseup,node:mouseup', () => refresh())
  lf.on('graph:transform', () => {
    zoom.value = Math.round((lf?.getTransform().SCALE_X ?? 1) * 100)
  })
}

function load(data: WfGraph) {
  if (!lf) return
  problems.value = []
  lf.render(data as unknown as LogicFlow.GraphConfigData)
  syncRejectEdges()
  lf.history.undos = []
  lf.history.redos = []
  lf.history.watch(lf.graphModel)
  undoAble.value = false
  redoAble.value = false
  selectedId.value = ''
  refresh()
  requestAnimationFrame(() => fit())
}

/** 整体替换画布内容（如应用 AI 方案），与 load 不同，保留撤销记录，可用 Ctrl+Z 恢复 */
function replace(data: WfGraph) {
  if (!lf) return
  problems.value = []
  lf.clearSelectElements()
  lf.graphModel.graphDataToModel(structuredClone(data) as unknown as LogicFlow.GraphConfigData)
  syncRejectEdges()
  selectedId.value = ''
  refresh()
  requestAnimationFrame(() => fit())
}

function getGraph(): WfGraph {
  return cleanGraph(raw())
}

function patchNode(id: string, patch: { text?: string; properties?: NodeProps }) {
  if (!lf) return
  if (patch.properties) lf.setProperties(id, patch.properties)
  if (patch.text !== undefined) lf.updateText(id, patch.text)
  if (patch.properties?.returnTargets !== undefined || patch.text !== undefined) syncRejectEdges()
  else refresh()
}

function patchEdge(id: string, patch: { text?: string; properties?: EdgeProps }) {
  if (!lf) return
  if (patch.properties) lf.setProperties(id, patch.properties)
  if (patch.text !== undefined) lf.updateText(id, patch.text)
  refresh()
}

function selectedData(): WfGraph {
  const data = lf?.getSelectElements(true) as unknown as WfGraph | undefined
  return { nodes: data?.nodes ?? [], edges: data?.edges ?? [] }
}

function copy(silent = false) {
  const data = selectedData()
  const nodes = data.nodes.filter((n) => n.type !== 'wf-start')
  if (!nodes.length) {
    if (!silent) ElMessage.info(data.nodes.length ? '开始节点不能复制' : '请先选择要复制的节点')
    return false
  }
  const ids = new Set(nodes.map((n) => n.id))
  const edges = data.edges.filter((e) => e.type === 'wf-flow' && ids.has(e.sourceNodeId) && ids.has(e.targetNodeId))
  clipboard = structuredClone(cleanGraph({ nodes, edges }))
  pasteTimes = 0
  if (!silent) ElMessage.success(`已复制 ${nodes.length} 个节点`)
  return true
}

function cut() {
  if (copy(true)) {
    remove()
    ElMessage.success('已剪切')
  }
}

function paste() {
  if (!lf || !clipboard) {
    ElMessage.info('剪贴板为空')
    return
  }
  pasteTimes++
  const offset = pasteTimes * 32
  const idMap = new Map<string, string>()
  clipboard.nodes.forEach((n) => idMap.set(n.id, newId(n.type.replace('wf-', ''))))
  lf.clearSelectElements()
  for (const n of clipboard.nodes) {
    const name = textOf(n.text)
    const properties = structuredClone(n.properties)
    if (properties.returnTargets) {
      properties.returnTargets = properties.returnTargets.map((t) => idMap.get(t)).filter((t): t is string => !!t)
    }
    const model = lf.addNode({
      id: idMap.get(n.id),
      type: n.type,
      x: n.x + offset,
      y: n.y + offset,
      text: name,
      properties,
    } as LogicFlow.NodeConfig)
    lf.selectElementById(model.id, true, false)
  }
  for (const e of clipboard.edges) {
    const model = lf.addEdge({
      id: newId('e'),
      type: e.type,
      sourceNodeId: idMap.get(e.sourceNodeId)!,
      targetNodeId: idMap.get(e.targetNodeId)!,
      text: textOf(e.text),
      properties: structuredClone(e.properties),
    })
    lf.selectElementById(model.id, true, false)
  }
  syncRejectEdges()
}

/** 删除选中的元素；删除退回连线即取消对应的退回目标 */
function remove() {
  if (!lf) return
  const data = selectedData()
  if (!data.nodes.length && !data.edges.length) return
  syncing = true
  try {
    for (const e of data.edges) {
      if (e.type === 'wf-reject') {
        const model = lf.getNodeModelById(e.sourceNodeId)
        const targets = ((model?.properties.returnTargets as string[] | undefined) ?? []).filter((t) => t !== e.targetNodeId)
        if (model) lf.setProperties(model.id, { ...model.properties, returnTargets: targets })
      }
      lf.deleteEdge(e.id)
    }
    data.nodes.forEach((n) => lf!.deleteNode(n.id))
  } finally {
    syncing = false
  }
  selectedId.value = ''
  syncRejectEdges()
}

function selectAll() {
  if (!lf) return
  const g = raw()
  ;[...g.nodes, ...g.edges].forEach((item) => lf!.selectElementById(item.id, true, false))
  refresh()
}

function undo() {
  lf?.undo()
}

function redo() {
  lf?.redo()
}

function zoomBy(zoomIn: boolean) {
  lf?.zoom(zoomIn)
}

function fit() {
  lf?.fitView(60, 60)
  if (lf && lf.getTransform().SCALE_X > 1) {
    lf.resetZoom()
    lf.translateCenter()
  }
  zoom.value = Math.round((lf?.getTransform().SCALE_X ?? 1) * 100)
}

function actualSize() {
  lf?.resetZoom()
  lf?.translateCenter()
}

async function exportImage(type: 'svg' | 'png' | 'jpeg') {
  if (!lf) return
  lf.clearSelectElements()
  const snapshot = lf.extension.snapshot as unknown as Snapshot
  await snapshot.getSnapshot(props.name || '流程图', { fileType: type, backgroundColor: '#ffffff', padding: 40 })
}

function focusElement(p: Problem) {
  if (!lf) return
  const id = p.edgeId || p.nodeId
  if (!id) return
  lf.clearSelectElements()
  lf.selectElementById(id)
  if (p.nodeId) lf.focusOn({ id: p.nodeId })
  refresh()
}

/** 标记校验出错的节点和连线；只用于显示，保存时会去掉 */
function markProblems(list: Problem[]) {
  if (!lf) return
  const bad = new Set(list.flatMap((p) => [p.nodeId, p.edgeId]).filter(Boolean) as string[])
  const g = raw()
  syncing = true
  try {
    for (const item of [...g.nodes, ...g.edges]) {
      const has = item.properties?._state === 'error'
      if (bad.has(item.id) && !has) lf.setProperties(item.id, { _state: 'error' })
      else if (!bad.has(item.id) && has) lf.deleteProperty(item.id, '_state')
    }
  } finally {
    syncing = false
  }
  refresh()
}

function showProblems(list: Problem[]) {
  problems.value = list
  problemsOpen.value = true
  markProblems(list)
  const first = list.find((p) => p.nodeId || p.edgeId)
  if (first) focusElement(first)
}

function clearProblems() {
  if (!problems.value.length) return
  problems.value = []
  markProblems([])
}

const selectedProblems = computed(() =>
  selected.value ? problems.value.filter((p) => p.nodeId === selected.value!.data.id || p.edgeId === selected.value!.data.id) : [],
)

function isEditable(target: EventTarget | null) {
  const el = target as HTMLElement | null
  return !!el && (el.isContentEditable || ['INPUT', 'TEXTAREA', 'SELECT'].includes(el.tagName))
}

function onKeydown(e: KeyboardEvent) {
  if (isEditable(e.target)) return
  const mod = e.ctrlKey || e.metaKey
  const key = e.key.toLowerCase()
  const run = (fn: () => void) => {
    e.preventDefault()
    fn()
  }
  if (mod && key === 's') return run(() => emit('save'))
  if (mod && key === 'z' && e.shiftKey) return run(redo)
  if (mod && key === 'z') return run(undo)
  if (mod && key === 'y') return run(redo)
  if (mod && key === 'c') return run(() => copy())
  if (mod && key === 'x') return run(cut)
  if (mod && key === 'v') return run(paste)
  if (mod && key === 'a') return run(selectAll)
  if (mod && (key === '=' || key === '+')) return run(() => zoomBy(true))
  if (mod && key === '-') return run(() => zoomBy(false))
  if (mod && key === '0') return run(fit)
  if (!mod && (key === 'delete' || key === 'backspace')) return run(remove)
  if (key === 'escape') {
    lf?.clearSelectElements()
    refresh()
  }
}

function focusRoot() {
  if (!rootRef.value?.contains(document.activeElement) || document.activeElement === document.body) {
    rootRef.value?.focus({ preventScroll: true })
  }
}

function onCanvasMousedown() {
  const active = document.activeElement as HTMLElement | null
  if (active && active !== rootRef.value && isEditable(active)) active.blur()
  rootRef.value?.focus({ preventScroll: true })
}

onMounted(init)
onBeforeUnmount(() => {
  lf?.destroy()
  lf = undefined
})

defineExpose({ load, replace, getGraph, showProblems, clearProblems, focusRoot })
</script>

<template>
  <div ref="rootRef" class="wf-designer" tabindex="-1" @keydown="onKeydown">
    <div class="toolbar">
      <div class="tool-group">
        <el-tooltip content="复制 (Ctrl+C)" :show-after="400">
          <button class="tool" :disabled="!selectedCount" @click="copy()"><el-icon><CopyDocument /></el-icon><span>复制</span></button>
        </el-tooltip>
        <el-tooltip content="剪切 (Ctrl+X)" :show-after="400">
          <button class="tool" :disabled="!selectedCount" @click="cut"><el-icon><Scissor /></el-icon><span>剪切</span></button>
        </el-tooltip>
        <el-tooltip content="粘贴 (Ctrl+V)" :show-after="400">
          <button class="tool" @click="paste"><el-icon><DocumentCopy /></el-icon><span>粘贴</span></button>
        </el-tooltip>
        <el-tooltip content="撤销 (Ctrl+Z)" :show-after="400">
          <button class="tool" :disabled="!undoAble" @click="undo"><el-icon><Back /></el-icon><span>撤销</span></button>
        </el-tooltip>
        <el-tooltip content="重做 (Ctrl+Shift+Z)" :show-after="400">
          <button class="tool" :disabled="!redoAble" @click="redo"><el-icon><Right /></el-icon><span>重做</span></button>
        </el-tooltip>
        <el-tooltip content="删除 (Delete)" :show-after="400">
          <button class="tool" :disabled="!selectedCount" @click="remove"><el-icon><Delete /></el-icon><span>删除</span></button>
        </el-tooltip>
        <el-tooltip content="全选 (Ctrl+A)" :show-after="400">
          <button class="tool" @click="selectAll"><el-icon><Select /></el-icon><span>全选</span></button>
        </el-tooltip>
        <el-dropdown trigger="click" @command="exportImage">
          <button class="tool"><el-icon><Download /></el-icon><span>导出</span></button>
          <template #dropdown>
            <el-dropdown-menu>
              <el-dropdown-item command="svg">导出 SVG</el-dropdown-item>
              <el-dropdown-item command="png">导出 PNG</el-dropdown-item>
              <el-dropdown-item command="jpeg">导出 JPG</el-dropdown-item>
            </el-dropdown-menu>
          </template>
        </el-dropdown>
        <el-tooltip content="保存草稿 (Ctrl+S)" :show-after="400">
          <button class="tool primary" :disabled="saving" @click="emit('save')">
            <el-icon><CircleCheck /></el-icon><span>{{ saving ? '保存中' : '保存' }}</span>
          </button>
        </el-tooltip>
      </div>
      <div class="tool-group">
        <el-tooltip content="缩小 (Ctrl+-)" :show-after="400">
          <button class="tool icon" @click="zoomBy(false)"><el-icon><ZoomOut /></el-icon></button>
        </el-tooltip>
        <el-tooltip content="恢复 100%" :show-after="400">
          <button class="tool zoom" @click="actualSize">{{ zoom }}%</button>
        </el-tooltip>
        <el-tooltip content="放大 (Ctrl+=)" :show-after="400">
          <button class="tool icon" @click="zoomBy(true)"><el-icon><ZoomIn /></el-icon></button>
        </el-tooltip>
        <el-tooltip content="适应画布 (Ctrl+0)" :show-after="400">
          <button class="tool icon" @click="fit"><el-icon><FullScreen /></el-icon></button>
        </el-tooltip>
      </div>
    </div>
    <div class="body">
      <aside class="palette">
        <section v-for="group in palette" :key="group.title">
          <div class="palette-title">{{ group.title }}</div>
          <div class="palette-grid">
            <el-tooltip v-for="type in group.items" :key="type" :content="NODE_META[type].desc" placement="right" :show-after="500">
              <div
                class="palette-item"
                :class="{ disabled: type === 'wf-http' && !canHttp }"
                @mousedown.prevent="startDrag(type)"
              >
                <span class="shape" :class="NODE_META[type].shape" :style="{ '--c': NODE_META[type].color }">
                  <span>{{ NODE_META[type].label }}</span>
                </span>
                <span class="palette-label">{{ PALETTE_LABEL[type] ?? NODE_META[type].label }}</span>
              </div>
            </el-tooltip>
          </div>
        </section>
        <div class="palette-tip">拖入画布添加节点，从节点四周的锚点拖出连线；双击节点可改名</div>
      </aside>
      <div class="canvas-wrap">
        <div ref="canvasRef" class="canvas" @mousedown="onCanvasMousedown" />
        <div v-if="problems.length" class="problems" :class="{ collapsed: !problemsOpen }">
          <div class="problems-head" @click="problemsOpen = !problemsOpen">
            <el-icon><WarningFilled /></el-icon>
            <span>发现 {{ problems.length }} 个问题</span>
            <span class="toggle">{{ problemsOpen ? '收起' : '展开' }}</span>
          </div>
          <ul v-show="problemsOpen">
            <li v-for="(p, i) in problems" :key="i" :class="{ link: p.nodeId || p.edgeId }" @click="focusElement(p)">
              <el-icon v-if="p.nodeId || p.edgeId"><Aim /></el-icon>{{ p.message }}
            </li>
          </ul>
        </div>
      </div>
      <aside class="props">
        <NodePanel
          :selected="selected"
          :multi="selectedCount > 1 ? selectedCount : 0"
          :graph="graph"
          :fields="fields"
          :users="users"
          :roles="roles"
          :can-http="canHttp"
          :problems="selectedProblems"
          @node="patchNode"
          @edge="patchEdge"
          @select="(id: string) => focusElement({ nodeId: id, message: '' })"
        />
      </aside>
    </div>
  </div>
</template>

<style scoped>
.wf-designer {
  display: flex;
  flex-direction: column;
  height: 100%;
  min-height: 0;
  outline: none;
  border: 1px solid var(--el-border-color-lighter);
  border-radius: 6px;
  overflow: hidden;
  background: #fff;
}

.toolbar {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
  padding: 6px 10px;
  border-bottom: 1px solid var(--el-border-color-lighter);
  background: #fff;
}

.tool-group {
  display: flex;
  align-items: center;
  gap: 2px;
}

.tool {
  display: inline-flex;
  align-items: center;
  gap: 4px;
  height: 30px;
  padding: 0 9px;
  border: none;
  border-radius: 4px;
  background: transparent;
  color: var(--el-text-color-regular);
  font-size: 13px;
  cursor: pointer;
  transition: background 0.15s, color 0.15s;
}

.tool:hover:not(:disabled) {
  background: var(--el-fill-color-light);
  color: var(--el-color-primary);
}

.tool:disabled {
  color: var(--el-text-color-disabled);
  cursor: not-allowed;
}

.tool.primary {
  margin-left: 6px;
  color: var(--el-color-primary);
}

.tool.icon {
  padding: 0 7px;
}

.tool.zoom {
  min-width: 52px;
  justify-content: center;
  font-variant-numeric: tabular-nums;
}

.body {
  display: flex;
  flex: 1;
  min-height: 0;
}

.palette {
  width: 176px;
  flex-shrink: 0;
  padding: 10px 12px;
  border-right: 1px solid var(--el-border-color-lighter);
  overflow-y: auto;
  background: #fff;
}

.palette-title {
  margin: 4px 0 10px;
  font-size: 13px;
  font-weight: 600;
  color: var(--el-text-color-primary);
}

.palette-grid {
  display: grid;
  grid-template-columns: repeat(2, 1fr);
  gap: 12px 8px;
  margin-bottom: 18px;
}

.palette-item {
  display: flex;
  flex-direction: column;
  align-items: center;
  gap: 6px;
  padding: 6px 0;
  border-radius: 6px;
  cursor: grab;
  user-select: none;
  transition: background 0.15s;
}

.palette-item:hover {
  background: var(--el-fill-color-light);
}

.palette-item.disabled {
  opacity: 0.45;
  cursor: not-allowed;
}

.shape {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  color: #fff;
  font-size: 11px;
  background: var(--c);
}

.shape.circle {
  width: 34px;
  height: 34px;
  border-radius: 50%;
}

.shape.rect {
  width: 52px;
  height: 30px;
  border-radius: 6px;
}

.shape.diamond {
  width: 28px;
  height: 28px;
  margin: 3px 0;
  transform: rotate(45deg);
  border-radius: 3px;
}

.shape.diamond > span {
  transform: rotate(-45deg);
}

.palette-label {
  font-size: 12px;
  color: var(--el-text-color-regular);
}

.palette-tip {
  font-size: 12px;
  line-height: 1.6;
  color: var(--el-text-color-secondary);
}

.canvas-wrap {
  position: relative;
  flex: 1;
  min-width: 0;
}

.canvas {
  width: 100%;
  height: 100%;
}

.problems {
  position: absolute;
  left: 12px;
  bottom: 12px;
  max-width: min(460px, calc(100% - 24px));
  border: 1px solid var(--el-color-danger-light-7);
  border-radius: 6px;
  background: #fff;
  box-shadow: var(--el-box-shadow-light);
  font-size: 13px;
  z-index: 5;
}

.problems-head {
  display: flex;
  align-items: center;
  gap: 6px;
  padding: 8px 12px;
  color: var(--el-color-danger);
  cursor: pointer;
  user-select: none;
}

.problems-head .toggle {
  margin-left: auto;
  font-size: 12px;
  color: var(--el-text-color-secondary);
}

.problems ul {
  max-height: 180px;
  margin: 0;
  padding: 0 12px 8px;
  overflow-y: auto;
  list-style: none;
}

.problems li {
  display: flex;
  align-items: flex-start;
  gap: 4px;
  padding: 4px 0;
  line-height: 1.5;
  color: var(--el-text-color-regular);
}

.problems li .el-icon {
  margin-top: 3px;
  flex-shrink: 0;
  color: var(--el-color-danger);
}

.problems li.link {
  cursor: pointer;
}

.problems li.link:hover {
  color: var(--el-color-primary);
}

.props {
  width: 320px;
  flex-shrink: 0;
  border-left: 1px solid var(--el-border-color-lighter);
  overflow-y: auto;
  background: #fff;
}

:deep(.wf-node-pulse) {
  animation: wf-pulse 1.4s ease-in-out infinite;
}

@keyframes wf-pulse {
  0%,
  100% {
    opacity: 0.25;
  }

  50% {
    opacity: 1;
  }
}
</style>
