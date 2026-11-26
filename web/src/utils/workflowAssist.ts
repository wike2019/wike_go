import type { AssistMessage, FormField, FormSchema, GraphEdge, GraphNode, WfGraph } from '@/types/workflow'
import { describeCondition, nodeName, textOf } from './workflow'

export interface GraphChanges {
  added: GraphNode[]
  removed: GraphNode[]
  modified: GraphNode[]
  addedEdges: number
  removedEdges: number
  modifiedEdges: number
  /** 新增或修改的连线ID，用于预览时高亮 */
  changedEdges: string[]
}

/** 服务端序列化时省略空值，比较前按相同规则去掉空值和只供显示的 _ 开头属性 */
function normalize(value: Record<string, unknown> | undefined, keepZero: string[] = []): string {
  const out: Record<string, unknown> = {}
  for (const key of Object.keys(value ?? {}).sort()) {
    const v = value![key]
    const empty = v === undefined || v === null || v === false || v === '' || (Array.isArray(v) && !v.length)
    if (key.startsWith('_') || empty || (v === 0 && !keepZero.includes(key))) continue
    out[key] = v
  }
  return JSON.stringify(out)
}

const flowEdges = (g: WfGraph) => g.edges.filter((e) => e.type === 'wf-flow')
const edgeKey = (e: GraphEdge) => `${e.sourceNodeId}\n${e.targetNodeId}`

/** 对比方案与当前流程：节点按ID、流转连线按起止节点对应，忽略坐标 */
export function diffGraph(before: WfGraph, after: WfGraph): GraphChanges {
  const old = new Map(before.nodes.map((n) => [n.id, n]))
  const kept = new Set(after.nodes.map((n) => n.id))
  const changes: GraphChanges = {
    added: [],
    removed: before.nodes.filter((n) => !kept.has(n.id)),
    modified: [],
    addedEdges: 0,
    removedEdges: 0,
    modifiedEdges: 0,
    changedEdges: [],
  }
  for (const n of after.nodes) {
    const o = old.get(n.id)
    if (!o) changes.added.push(n)
    else if (o.type !== n.type || nodeName(o) !== nodeName(n) || normalize(o.properties) !== normalize(n.properties)) changes.modified.push(n)
  }
  const oldEdges = new Map(flowEdges(before).map((e) => [edgeKey(e), e]))
  const newKeys = new Set(flowEdges(after).map(edgeKey))
  for (const e of flowEdges(after)) {
    const o = oldEdges.get(edgeKey(e))
    if (!o) {
      changes.addedEdges++
      changes.changedEdges.push(e.id)
    } else if (
      textOf(o.text) !== textOf(e.text) ||
      (o.properties?.condition ?? '') !== (e.properties?.condition ?? '') ||
      !!o.properties?.isDefault !== !!e.properties?.isDefault
    ) {
      changes.modifiedEdges++
      changes.changedEdges.push(e.id)
    }
  }
  changes.removedEdges = [...oldEdges.keys()].filter((k) => !newKeys.has(k)).length
  return changes
}

export function hasChanges(c: GraphChanges): boolean {
  return !!(c.added.length || c.removed.length || c.modified.length || c.addedEdges || c.removedEdges || c.modifiedEdges)
}

export function sameForm(a: FormSchema, b: FormSchema): boolean {
  const key = (f: FormSchema) => JSON.stringify(f.fields.map((field) => normalize({ ...field }, ['min', 'max'])))
  return key(a) === key(b)
}

/**
 * 整理 AI 方案以便载入设计器：条件未变的连线沿用当前的可视化条件设置（rules 等只在前端保存），
 * 决策分支没有文字时按字段名称生成，与手动编辑条件时一致
 */
export function prepareProposal(current: WfGraph, proposed: WfGraph, fields: FormField[]): WfGraph {
  const old = new Map(current.edges.map((e) => [e.id, e]))
  const decisions = new Set(proposed.nodes.filter((n) => n.type === 'wf-decision').map((n) => n.id))
  const edges = proposed.edges.map((e) => {
    const properties = { ...e.properties }
    const prev = old.get(e.id)
    if (prev && (prev.properties?.condition ?? '') === (properties.condition ?? '')) {
      const { rules, logic, advanced } = prev.properties ?? {}
      Object.assign(properties, rules === undefined ? {} : { rules }, logic === undefined ? {} : { logic }, advanced === undefined ? {} : { advanced })
    }
    let text = e.text
    if (!textOf(text) && decisions.has(e.sourceNodeId)) {
      text = properties.isDefault ? '默认' : describeCondition(properties.condition ?? '', fields)
    }
    return { ...e, text, properties }
  })
  return { nodes: proposed.nodes.map((n) => ({ ...n, properties: { ...n.properties } })), edges }
}

export type ProposalState = 'proposed' | 'applied' | 'discarded' | 'reverted'

export interface AssistTurnLike {
  role: 'user' | 'assistant'
  content: string
  pending?: boolean
  error?: string
  state?: ProposalState
}

const STATE_NOTE: Partial<Record<ProposalState, string>> = {
  proposed: '（用户尚未应用这个方案）',
  discarded: '（用户放弃了这个方案）',
  reverted: '（用户撤销了这个方案）',
}

/** 服务端最多取最近 20 条，留出本次提问 */
const MAX_HISTORY = 18

/**
 * 发给模型的对话历史。当前流程每次都随请求发送，历史只需说明此前的方案是否被采用；
 * 没有得到回复的提问不计入，保持一问一答
 */
export function assistMessages(turns: AssistTurnLike[]): AssistMessage[] {
  const out: AssistMessage[] = []
  turns.forEach((t, i) => {
    const reply = turns[i + 1]
    if (t.role !== 'user' || reply?.role !== 'assistant' || reply.pending || !reply.content) return
    out.push({ role: 'user', content: t.content }, { role: 'assistant', content: reply.content + (reply.state ? STATE_NOTE[reply.state] ?? '' : '') })
  })
  return out.slice(-MAX_HISTORY)
}
