export type WfNodeType =
  | 'wf-start'
  | 'wf-approve'
  | 'wf-http'
  | 'wf-script'
  | 'wf-success'
  | 'wf-fail'
  | 'wf-decision'
  | 'wf-parallel'
  | 'wf-join'

export type WfEdgeType = 'wf-flow' | 'wf-reject'

/** 节点在设计器校验或实例查看中的状态 */
export type NodeState = 'done' | 'active' | 'failed' | 'canceled' | 'pending' | 'error'

export interface NodeMeta {
  label: string
  color: string
  shape: 'circle' | 'rect' | 'diamond'
  group: 'node' | 'logic'
  desc: string
}

export const NODE_META: Record<WfNodeType, NodeMeta> = {
  'wf-start': { label: '开始', color: '#2fb964', shape: 'circle', group: 'node', desc: '流程的起点，发起申请后从这里开始' },
  'wf-approve': { label: '审批', color: '#2f7cf6', shape: 'rect', group: 'node', desc: '由审批人处理的步骤，可设置或签、会签、依次审批' },
  'wf-http': { label: 'HTTP', color: '#0e8a9e', shape: 'rect', group: 'node', desc: '自动调用外部接口，结果写入流程变量（仅超级管理员可配置）' },
  'wf-script': { label: '脚本', color: '#3d4a5c', shape: 'rect', group: 'node', desc: '用安全表达式计算流程变量，不能执行系统命令' },
  'wf-success': { label: '成功', color: '#1f9d6a', shape: 'circle', group: 'node', desc: '流程通过并结束' },
  'wf-fail': { label: '失败', color: '#ee3f55', shape: 'circle', group: 'node', desc: '流程不通过并结束' },
  'wf-decision': { label: '决策', color: '#f07a24', shape: 'diamond', group: 'logic', desc: '按条件选择一条分支，条件都不满足时走默认分支' },
  'wf-parallel': { label: '并行', color: '#f59e0b', shape: 'diamond', group: 'logic', desc: '同时进入所有分支，需与合并节点成对使用' },
  'wf-join': { label: '合并', color: '#f0a020', shape: 'diamond', group: 'logic', desc: '等待并行的所有分支都完成后继续' },
}

export type ApproverType = 'user' | 'role' | 'deptLeader' | 'initiatorSelect' | 'initiator'
export type ApproveMode = 'any' | 'all' | 'sequential'

export const APPROVER_TYPES: { value: ApproverType; label: string; tip: string }[] = [
  { value: 'user', label: '指定成员', tip: '由选定的成员审批' },
  { value: 'role', label: '指定角色', tip: '拥有所选角色的全部成员' },
  { value: 'deptLeader', label: '部门负责人', tip: '发起人所在部门的负责人，未设置时逐级向上查找' },
  { value: 'initiatorSelect', label: '发起人自选', tip: '发起申请时由发起人选择' },
  { value: 'initiator', label: '发起人本人', tip: '发起时自动提交；被退回到此节点时由发起人修改后重新提交' },
]

export const APPROVE_MODES: { value: ApproveMode; label: string; tip: string }[] = [
  { value: 'any', label: '或签', tip: '任意一人通过即可' },
  { value: 'all', label: '会签', tip: '需要所有人通过' },
  { value: 'sequential', label: '依次审批', tip: '按顺序逐个审批' },
]

export interface WfHeader {
  key: string
  value: string
}

export interface WfAssignment {
  var: string
  expr: string
}

export interface ConditionRule {
  field: string
  op: string
  value: string
}

export interface NodeProps {
  approverType?: ApproverType
  userIds?: number[]
  roleIds?: number[]
  deptLevel?: number
  mode?: ApproveMode
  allowReject?: boolean
  allowReturnInitiator?: boolean
  returnTargets?: string[]
  allowTransfer?: boolean
  allowAddSign?: boolean
  timeoutHours?: number
  timeoutAction?: 'none' | 'pass' | 'reject'
  emptyPolicy?: 'admin' | 'pass'
  notify?: boolean
  method?: string
  url?: string
  headers?: WfHeader[]
  body?: string
  timeoutSec?: number
  resultVar?: string
  assignments?: WfAssignment[]
  _state?: NodeState
  [key: string]: unknown
}

export interface EdgeProps {
  condition?: string
  isDefault?: boolean
  rules?: ConditionRule[]
  logic?: 'and' | 'or'
  /** 为 true 时条件以表达式形式编辑 */
  advanced?: boolean
  _state?: NodeState | 'pending'
  [key: string]: unknown
}

export interface GraphText {
  x?: number
  y?: number
  value: string
}

export interface GraphNode {
  id: string
  type: WfNodeType
  x: number
  y: number
  text?: GraphText | string
  properties: NodeProps
}

export interface GraphEdge {
  id: string
  type: WfEdgeType
  sourceNodeId: string
  targetNodeId: string
  text?: GraphText | string
  properties: EdgeProps
  [key: string]: unknown
}

export interface WfGraph {
  nodes: GraphNode[]
  edges: GraphEdge[]
}

export type FieldType = 'text' | 'textarea' | 'number' | 'date' | 'daterange' | 'select' | 'user'

export const FIELD_TYPES: { value: FieldType; label: string; icon: string }[] = [
  { value: 'text', label: '单行文本', icon: 'EditPen' },
  { value: 'textarea', label: '多行文本', icon: 'Document' },
  { value: 'number', label: '数字', icon: 'Odometer' },
  { value: 'date', label: '日期', icon: 'Calendar' },
  { value: 'daterange', label: '日期范围', icon: 'Timer' },
  { value: 'select', label: '下拉选择', icon: 'List' },
  { value: 'user', label: '人员', icon: 'User' },
]

export interface FormField {
  key: string
  label: string
  type: FieldType
  required: boolean
  placeholder?: string
  options?: string[]
  multiple?: boolean
  min?: number
  max?: number
  precision?: number
  half?: boolean
}

export interface FormSchema {
  fields: FormField[]
}

export type DefinitionStatus = 'draft' | 'published' | 'disabled'

export const DEFINITION_STATUS: Record<DefinitionStatus, { label: string; type: 'info' | 'success' | 'warning' | 'danger' }> = {
  draft: { label: '草稿', type: 'info' },
  published: { label: '已发布', type: 'success' },
  disabled: { label: '已停用', type: 'warning' },
}

export interface Definition {
  id: number
  name: string
  category: string
  description: string
  icon: string
  color: string
  sort: number
  enabled: boolean
  version: number
  versionId: number
  dirty: boolean
  status: DefinitionStatus
  running: number
  total: number
  creator: string
  createdAt: string
  updatedAt: string
  graph?: WfGraph
  form?: FormSchema
}

export interface DefinitionForm {
  name: string
  category: string
  description: string
  icon: string
  color: string
  sort: number
  graph?: WfGraph
  form?: FormSchema
}

export interface WfVersion {
  id: number
  definitionId: number
  version: number
  name: string
  remark: string
  creator: string
  createdAt: string
}

export interface Problem {
  nodeId?: string
  edgeId?: string
  message: string
}

export interface AssistMessage {
  role: 'user' | 'assistant'
  content: string
}

/** AI 设计返回的方案：graph、form 可直接载入设计器，problems 为仍未通过完整校验的问题 */
export interface AssistResult {
  reply: string
  graph: WfGraph
  form: FormSchema
  problems: Problem[]
  attempts: number
}

export type AssistStreamEvent =
  | { type: 'delta'; content?: string; reasoning?: string }
  | { type: 'attempt'; attempt: number; message: string }
  | ({ type: 'result' } & AssistResult)
  | { type: 'error'; message: string }

export interface CatalogItem {
  id: number
  name: string
  category: string
  description: string
  icon: string
  color: string
  version: number
}

export interface SelectNode {
  nodeId: string
  name: string
}

export interface StartInfo extends CatalogItem {
  graph: WfGraph
  form: FormSchema
  select: SelectNode[]
  depts: { id: number; name: string }[]
}

export type InstanceStatus = 'running' | 'approved' | 'rejected' | 'returned' | 'withdrawn' | 'canceled' | 'error'

export const INSTANCE_STATUS: Record<InstanceStatus, { label: string; type: 'primary' | 'success' | 'info' | 'warning' | 'danger' }> = {
  running: { label: '审批中', type: 'primary' },
  approved: { label: '已通过', type: 'success' },
  rejected: { label: '已驳回', type: 'danger' },
  returned: { label: '待重新提交', type: 'warning' },
  withdrawn: { label: '已撤回', type: 'info' },
  canceled: { label: '已作废', type: 'info' },
  error: { label: '异常', type: 'danger' },
}

export type TaskStatus = 'pending' | 'approved' | 'rejected' | 'returned' | 'transferred' | 'canceled'

export const TASK_STATUS: Record<TaskStatus, { label: string; type: 'primary' | 'success' | 'info' | 'warning' | 'danger' }> = {
  pending: { label: '待处理', type: 'primary' },
  approved: { label: '已同意', type: 'success' },
  rejected: { label: '已驳回', type: 'danger' },
  returned: { label: '已退回', type: 'warning' },
  transferred: { label: '已转交', type: 'info' },
  canceled: { label: '无需处理', type: 'info' },
}

export interface Instance {
  id: number
  definitionId: number
  versionId: number
  version: number
  name: string
  category: string
  title: string
  initiatorId: number
  initiator: string
  deptId: number
  deptName: string
  status: InstanceStatus
  current: string
  error: string
  createdAt: string
  updatedAt: string
  finishedAt: string | null
}

export interface TaskRow {
  id: number
  instanceId: number
  nodeId: string
  nodeName: string
  assigneeId: number
  status: TaskStatus
  comment: string
  dueAt: string | null
  createdAt: string
  handledAt: string | null
  title: string
  name: string
  category: string
  initiator: string
  instanceStatus: InstanceStatus
  current: string
  startedAt: string
  overdue: boolean
}

export interface TaskView {
  id: number
  nodeId: string
  nodeName: string
  assigneeId: number
  assignee: string
  fromUser: string
  status: TaskStatus
  comment: string
  dueAt: string | null
  createdAt: string
  handledAt: string | null
}

export type ActionType =
  | 'start'
  | 'submit'
  | 'resubmit'
  | 'approve'
  | 'reject'
  | 'return'
  | 'transfer'
  | 'addSign'
  | 'withdraw'
  | 'cancel'
  | 'auto'
  | 'decision'
  | 'script'
  | 'http'
  | 'error'
  | 'retry'
  | 'timeout'
  | 'end'

export const ACTION_META: Record<ActionType, { label: string; color: string }> = {
  start: { label: '发起申请', color: '#2f7cf6' },
  submit: { label: '提交', color: '#2f7cf6' },
  resubmit: { label: '重新提交', color: '#2f7cf6' },
  approve: { label: '同意', color: '#18a058' },
  reject: { label: '驳回', color: '#e5484d' },
  return: { label: '退回', color: '#f59e0b' },
  transfer: { label: '转交', color: '#909399' },
  addSign: { label: '加签', color: '#909399' },
  withdraw: { label: '撤回', color: '#909399' },
  cancel: { label: '作废', color: '#909399' },
  auto: { label: '自动处理', color: '#909399' },
  decision: { label: '条件判断', color: '#f07a24' },
  script: { label: '脚本计算', color: '#3d4a5c' },
  http: { label: '接口调用', color: '#0e8a9e' },
  error: { label: '执行异常', color: '#e5484d' },
  retry: { label: '重试', color: '#2f7cf6' },
  timeout: { label: '超时处理', color: '#f59e0b' },
  end: { label: '流程结束', color: '#18a058' },
}

export interface WfAction {
  id: number
  nodeId: string
  nodeName: string
  userId: number
  userName: string
  action: ActionType
  comment: string
  toNode: string
  detail: string
  createdAt: string
}

export interface MyTask {
  taskId: number
  nodeId: string
  nodeName: string
  allowReject: boolean
  allowTransfer: boolean
  allowAddSign: boolean
  returnTargets: SelectNode[]
  resubmit: boolean
}

export interface InstanceDetail {
  instance: Instance
  form: FormSchema
  data: Record<string, unknown>
  vars: Record<string, unknown>
  graph: WfGraph
  assignees: Record<string, number[]>
  nodeStates: Record<string, 'done' | 'active' | 'failed' | 'canceled'>
  doneEdges: string[]
  tasks: TaskView[]
  actions: WfAction[]
  myTasks: MyTask[]
  canWithdraw: boolean
  canCancel: boolean
  canResubmit: boolean
  select: SelectNode[]
  userNames: Record<string, string>
}

export interface UserOption {
  id: number
  username: string
  nickname: string
}

export interface RoleOption {
  id: number
  name: string
  users: number
}

export interface ActInput {
  action: 'approve' | 'reject' | 'return' | 'transfer' | 'addSign'
  comment?: string
  target?: string
  userId?: number
  form?: Record<string, unknown>
}
