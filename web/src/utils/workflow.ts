import {
  NODE_META,
  type ConditionRule,
  type FormField,
  type GraphEdge,
  type GraphNode,
  type GraphText,
  type NodeProps,
  type WfGraph,
  type WfNodeType,
} from '@/types/workflow'

export const REJECT_PREFIX = '驳回至：'

export const CONDITION_OPS: { value: string; label: string; symbol: string; types?: FormField['type'][] }[] = [
  { value: '==', label: '等于', symbol: '=' },
  { value: '!=', label: '不等于', symbol: '≠' },
  { value: '>', label: '大于', symbol: '>', types: ['number', 'date'] },
  { value: '>=', label: '大于等于', symbol: '≥', types: ['number', 'date'] },
  { value: '<', label: '小于', symbol: '<', types: ['number', 'date'] },
  { value: '<=', label: '小于等于', symbol: '≤', types: ['number', 'date'] },
  { value: 'contains', label: '包含', symbol: '包含', types: ['text', 'textarea'] },
]

/** 可用于条件的表单字段：日期范围、人员等结构化字段请用表达式 */
export function conditionFields(fields: FormField[]): FormField[] {
  return fields.filter((f) => ['text', 'textarea', 'number', 'date', 'select'].includes(f.type) && !(f.type === 'select' && f.multiple))
}

export function opsFor(field?: FormField) {
  return CONDITION_OPS.filter((op) => !op.types || (field && op.types.includes(field.type)))
}

function literal(field: FormField | undefined, value: string): string | null {
  if (field?.type === 'number') {
    const n = Number(value)
    return value.trim() !== '' && Number.isFinite(n) ? String(n) : null
  }
  return JSON.stringify(value)
}

/** 把可视化条件拼成后端使用的表达式；有未填完整的条件时返回 null */
export function buildCondition(rules: ConditionRule[], logic: 'and' | 'or', fields: FormField[]): string | null {
  if (!rules.length) return null
  const parts: string[] = []
  for (const rule of rules) {
    const field = fields.find((f) => f.key === rule.field)
    if (!field || !rule.op) return null
    const value = literal(field, rule.value ?? '')
    if (value === null) return null
    parts.push(`${field.key} ${rule.op} ${value}`)
  }
  return parts.join(logic === 'or' ? ' || ' : ' && ')
}

const RULE_PATTERN = /^\s*([A-Za-z]\w*)\s*(==|!=|>=|<=|>|<|contains)\s*(.+?)\s*$/

/** 解析简单条件（字段 比较 值，用 && 或 || 连接）；无法用可视化方式表达时返回 null */
export function parseCondition(code: string, fields: FormField[]): { rules: ConditionRule[]; logic: 'and' | 'or' } | null {
  const text = code.trim()
  if (!text) return { rules: [], logic: 'and' }
  const hasAnd = text.includes('&&')
  const hasOr = text.includes('||')
  if ((hasAnd && hasOr) || /[()!]/.test(text.replace(/!=/g, ''))) return null
  const logic = hasOr ? 'or' : 'and'
  const rules: ConditionRule[] = []
  for (const part of text.split(hasOr ? '||' : '&&')) {
    const m = RULE_PATTERN.exec(part)
    if (!m) return null
    const [, key, op, raw] = m as unknown as [string, string, string, string]
    const field = fields.find((f) => f.key === key)
    if (!field) return null
    let value: string
    if (/^"(?:[^"\\]|\\.)*"$/.test(raw)) {
      value = JSON.parse(raw) as string
    } else if (field.type === 'number' && Number.isFinite(Number(raw))) {
      value = raw
    } else {
      return null
    }
    rules.push({ field: key, op, value })
  }
  return { rules, logic }
}

/** 条件的中文描述，用作连线文字，如「请假天数 > 3」 */
export function describeCondition(code: string, fields: FormField[]): string {
  const parsed = parseCondition(code, fields)
  if (!parsed || !parsed.rules.length) return code.trim()
  return parsed.rules
    .map((r) => {
      const field = fields.find((f) => f.key === r.field)
      const op = CONDITION_OPS.find((o) => o.value === r.op)
      return `${field?.label ?? r.field} ${op?.symbol ?? r.op} ${r.value}`
    })
    .join(parsed.logic === 'or' ? ' 或 ' : ' 且 ')
}

export function textOf(text: GraphText | string | undefined): string {
  if (!text) return ''
  return (typeof text === 'string' ? text : text.value ?? '').trim()
}

export function nodeName(node: Pick<GraphNode, 'type' | 'text'>): string {
  return textOf(node.text) || NODE_META[node.type]?.label || node.type
}

/** 能通过流转连线到达 nodeId 的审批节点，即可作为退回目标的节点 */
export function upstreamApprovers(graph: WfGraph, nodeId: string): GraphNode[] {
  const incoming = new Map<string, string[]>()
  for (const e of graph.edges) {
    if (e.type !== 'wf-flow') continue
    incoming.set(e.targetNodeId, [...(incoming.get(e.targetNodeId) ?? []), e.sourceNodeId])
  }
  const seen = new Set<string>()
  const queue = [...(incoming.get(nodeId) ?? [])]
  while (queue.length) {
    const id = queue.shift()!
    if (seen.has(id)) continue
    seen.add(id)
    queue.push(...(incoming.get(id) ?? []))
  }
  seen.delete(nodeId)
  return graph.nodes.filter((n) => n.type === 'wf-approve' && seen.has(n.id))
}

export function rejectEdgeId(source: string, target: string) {
  return `r_${source}_${target}`
}

export interface RejectEdgeDiff {
  remove: string[]
  add: GraphEdge[]
  /** 退回目标已失效（被删除或不再在上游）的审批节点，值为保留下来的目标 */
  props: Record<string, string[]>
  rename: { id: string; text: string }[]
}

/** 按审批节点的退回目标计算红色退回连线需要的增删 */
export function diffRejectEdges(graph: WfGraph): RejectEdgeDiff {
  const diff: RejectEdgeDiff = { remove: [], add: [], props: {}, rename: [] }
  const byId = new Map(graph.nodes.map((n) => [n.id, n]))
  const want = new Map<string, { source: string; target: string }>()
  for (const n of graph.nodes) {
    const targets = n.type === 'wf-approve' ? n.properties.returnTargets ?? [] : []
    if (!targets.length) continue
    const valid = new Set(upstreamApprovers(graph, n.id).map((u) => u.id))
    const kept = targets.filter((t) => valid.has(t))
    if (kept.length !== targets.length) diff.props[n.id] = kept
    kept.forEach((t) => want.set(rejectEdgeId(n.id, t), { source: n.id, target: t }))
  }
  for (const e of graph.edges) {
    if (e.type !== 'wf-reject') continue
    const w = want.get(e.id)
    if (!w || w.source !== e.sourceNodeId || w.target !== e.targetNodeId) {
      diff.remove.push(e.id)
      continue
    }
    const text = REJECT_PREFIX + nodeName(byId.get(w.target)!)
    if (textOf(e.text) !== text) diff.rename.push({ id: e.id, text })
    want.delete(e.id)
  }
  for (const [id, w] of want) {
    diff.add.push({
      id,
      type: 'wf-reject',
      sourceNodeId: w.source,
      targetNodeId: w.target,
      text: REJECT_PREFIX + nodeName(byId.get(w.target)!),
      properties: {},
    })
  }
  return diff
}

/** 保存前去掉只用于显示的状态属性 */
export function cleanGraph(graph: WfGraph): WfGraph {
  const strip = <T extends { properties: Record<string, unknown> }>(item: T): T => {
    const { _state: _, ...properties } = item.properties ?? {}
    return { ...item, properties } as T
  }
  return { nodes: graph.nodes.map(strip), edges: graph.edges.map(strip) }
}

export function defaultNodeProps(type: WfNodeType): NodeProps {
  switch (type) {
    case 'wf-approve':
      return { approverType: 'user', userIds: [], mode: 'any', allowReject: true, notify: true, emptyPolicy: 'admin' }
    case 'wf-http':
      return { method: 'POST', url: '', headers: [], body: '', timeoutSec: 10, resultVar: 'result' }
    case 'wf-script':
      return { assignments: [{ var: '', expr: '' }] }
    default:
      return {}
  }
}

let seq = 0

export function newId(prefix: string) {
  seq = (seq + 1) % 1000
  return `${prefix}_${Date.now().toString(36)}${seq.toString(36)}`
}

export function formatDuration(from: string, to?: string | null): string {
  const ms = (to ? new Date(to).getTime() : Date.now()) - new Date(from).getTime()
  if (!Number.isFinite(ms) || ms < 0) return '-'
  const minutes = Math.floor(ms / 60000)
  if (minutes < 1) return '不到1分钟'
  if (minutes < 60) return `${minutes}分钟`
  const hours = Math.floor(minutes / 60)
  if (hours < 24) return `${hours}小时${minutes % 60 ? `${minutes % 60}分钟` : ''}`
  const days = Math.floor(hours / 24)
  return `${days}天${hours % 24 ? `${hours % 24}小时` : ''}`
}

/** 表单值的显示文本；人员字段用 userNames 转为名称 */
export function formatFieldValue(field: FormField, value: unknown, userNames: Record<string, string> = {}): string {
  if (value === undefined || value === null || value === '') return '-'
  const user = (v: unknown) => userNames[String(v)] ?? `用户${v}`
  switch (field.type) {
    case 'number': {
      const n = Number(value)
      return Number.isFinite(n) ? n.toLocaleString('zh-CN', { maximumFractionDigits: field.precision ?? 4 }) : String(value)
    }
    case 'daterange':
      return Array.isArray(value) && value.length === 2 ? `${value[0]} 至 ${value[1]}` : '-'
    case 'select':
      return Array.isArray(value) ? value.join('、') || '-' : String(value)
    case 'user':
      return Array.isArray(value) ? value.map(user).join('、') || '-' : user(value)
    default:
      return String(value)
  }
}
