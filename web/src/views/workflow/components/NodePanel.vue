<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { Delete, InfoFilled, Plus, WarningFilled } from '@element-plus/icons-vue'
import {
  APPROVE_MODES,
  APPROVER_TYPES,
  NODE_META,
  type ConditionRule,
  type EdgeProps,
  type FormField,
  type GraphEdge,
  type GraphNode,
  type NodeProps,
  type Problem,
  type RoleOption,
  type UserOption,
  type WfGraph,
} from '@/types/workflow'
import {
  buildCondition,
  conditionFields,
  describeCondition,
  nodeName,
  opsFor,
  parseCondition,
  textOf,
  upstreamApprovers,
} from '@/utils/workflow'

const props = defineProps<{
  selected?: { kind: 'node'; data: GraphNode } | { kind: 'edge'; data: GraphEdge }
  multi: number
  graph: WfGraph
  fields: FormField[]
  users: UserOption[]
  roles: RoleOption[]
  canHttp: boolean
  problems: Problem[]
}>()

const emit = defineEmits<{
  node: [id: string, patch: { text?: string; properties?: NodeProps }]
  edge: [id: string, patch: { text?: string; properties?: EdgeProps }]
  select: [id: string]
}>()

const node = computed(() => (props.selected?.kind === 'node' ? props.selected.data : undefined))
const edge = computed(() => (props.selected?.kind === 'edge' ? props.selected.data : undefined))
const np = computed<NodeProps>(() => node.value?.properties ?? {})
const ep = computed<EdgeProps>(() => edge.value?.properties ?? {})

function setNode(patch: Partial<NodeProps>) {
  if (node.value) emit('node', node.value.id, { properties: patch })
}

function setName(value: string) {
  if (node.value) emit('node', node.value.id, { text: value })
}

const nodeById = computed(() => new Map(props.graph.nodes.map((n) => [n.id, n])))
const returnOptions = computed(() => (node.value ? upstreamApprovers(props.graph, node.value.id) : []))
const multiApprover = computed(() => ['user', 'role', 'initiatorSelect'].includes(np.value.approverType ?? ''))
const httpLocked = computed(() => node.value?.type === 'wf-http' && !props.canHttp)
const userLabel = (u: UserOption) => (u.nickname ? `${u.nickname}（${u.username}）` : u.username)

const approverTip = computed(() => APPROVER_TYPES.find((t) => t.value === np.value.approverType)?.tip ?? '')
const modeTip = computed(() => APPROVE_MODES.find((m) => m.value === (np.value.mode ?? 'any'))?.tip ?? '')

function onApproverType(value: NodeProps['approverType']) {
  const patch: Partial<NodeProps> = { approverType: value }
  if (value === 'deptLeader' && !np.value.deptLevel) patch.deptLevel = 1
  if (value === 'initiator') patch.mode = 'any'
  setNode(patch)
}

function setHeader(i: number, key: 'key' | 'value', value: string) {
  const headers = [...(np.value.headers ?? [])]
  headers[i] = { ...headers[i]!, [key]: value }
  setNode({ headers })
}

function setAssignment(i: number, key: 'var' | 'expr', value: string) {
  const list = [...(np.value.assignments ?? [])]
  list[i] = { ...list[i]!, [key]: value }
  setNode({ assignments: list })
}

const variables = computed(() => {
  const names = props.fields.map((f) => ({ name: f.key, label: f.label }))
  for (const n of props.graph.nodes) {
    if (n.type === 'wf-script') (n.properties.assignments ?? []).forEach((a) => a.var && names.push({ name: a.var, label: `${nodeName(n)} 计算` }))
    if (n.type === 'wf-http' && n.properties.resultVar) names.push({ name: n.properties.resultVar, label: `${nodeName(n)} 结果` })
  }
  names.push(
    { name: 'initiator.id', label: '发起人ID' },
    { name: 'initiator.name', label: '发起人名称' },
    { name: 'initiator.deptId', label: '发起部门ID' },
    { name: 'initiator.dept', label: '发起部门名称' },
  )
  return names
})

// 连线
const source = computed(() => (edge.value ? nodeById.value.get(edge.value.sourceNodeId) : undefined))
const target = computed(() => (edge.value ? nodeById.value.get(edge.value.targetNodeId) : undefined))
const isDecisionEdge = computed(() => edge.value?.type === 'wf-flow' && source.value?.type === 'wf-decision')
const usableFields = computed(() => conditionFields(props.fields))

const rules = ref<ConditionRule[]>([])
const logic = ref<'and' | 'or'>('and')
const advanced = ref(false)
const expression = ref('')

watch(
  () => [edge.value?.id, ep.value.condition, ep.value.advanced] as const,
  () => {
    if (!edge.value) return
    expression.value = ep.value.condition ?? ''
    if (ep.value.rules?.length || !expression.value) {
      rules.value = structuredClone(ep.value.rules ?? [])
      logic.value = ep.value.logic ?? 'and'
      advanced.value = !!ep.value.advanced
      return
    }
    const parsed = parseCondition(expression.value, props.fields)
    rules.value = parsed?.rules ?? []
    logic.value = parsed?.logic ?? 'and'
    advanced.value = !!ep.value.advanced || !parsed
  },
  { immediate: true },
)

const autoLabel = (code: string) => describeCondition(code, props.fields)

function commitCondition(condition: string, extra: Partial<EdgeProps>) {
  if (!edge.value) return
  const label = textOf(edge.value.text)
  const prev = ep.value.condition ?? ''
  const patch: { text?: string; properties: EdgeProps } = { properties: { ...extra, condition } }
  if (!label || label === autoLabel(prev) || label === prev) patch.text = condition ? autoLabel(condition) : ''
  emit('edge', edge.value.id, patch)
}

function commitRules() {
  const condition = buildCondition(rules.value, logic.value, props.fields) ?? ''
  commitCondition(condition, { rules: structuredClone(rules.value), logic: logic.value, advanced: false })
}

function addRule() {
  const field = usableFields.value[0]
  rules.value.push({ field: field?.key ?? '', op: field?.type === 'number' ? '>' : '==', value: '' })
  commitRules()
}

function removeRule(i: number) {
  rules.value.splice(i, 1)
  commitRules()
}

function onRuleField(rule: ConditionRule, key: string) {
  rule.field = key
  const field = props.fields.find((f) => f.key === key)
  if (!opsFor(field).some((o) => o.value === rule.op)) rule.op = '=='
  rule.value = ''
  commitRules()
}

function toggleAdvanced(on: boolean) {
  advanced.value = on
  if (on) {
    commitCondition(expression.value, { advanced: true, rules: [] })
  } else {
    const parsed = parseCondition(expression.value, props.fields)
    rules.value = parsed?.rules ?? []
    logic.value = parsed?.logic ?? 'and'
    commitRules()
  }
}

const incompleteRule = computed(() => !advanced.value && rules.value.length > 0 && !buildCondition(rules.value, logic.value, props.fields))

function setDefault(on: boolean) {
  if (!edge.value) return
  const label = textOf(edge.value.text)
  const patch: { text?: string; properties: EdgeProps } = { properties: { isDefault: on } }
  if (on && (!label || label === autoLabel(ep.value.condition ?? ''))) patch.text = '默认'
  if (!on && label === '默认') patch.text = ep.value.condition ? autoLabel(ep.value.condition) : ''
  emit('edge', edge.value.id, patch)
  if (on) {
    for (const e of props.graph.edges) {
      if (e.id !== edge.value.id && e.sourceNodeId === edge.value.sourceNodeId && e.properties?.isDefault) {
        emit('edge', e.id, { properties: { isDefault: false }, text: textOf(e.text) === '默认' ? autoLabel(e.properties.condition ?? '') : undefined })
      }
    }
  }
}

const counts = computed(() => {
  const approve = props.graph.nodes.filter((n) => n.type === 'wf-approve').length
  const flows = props.graph.edges.filter((e) => e.type === 'wf-flow').length
  return { nodes: props.graph.nodes.length, approve, flows }
})

const shortcuts = [
  ['Ctrl + C / X / V', '复制 / 剪切 / 粘贴'],
  ['Ctrl + Z', '撤销'],
  ['Ctrl + Shift + Z', '重做'],
  ['Ctrl + A', '全选'],
  ['Delete', '删除选中'],
  ['Ctrl + S', '保存草稿'],
  ['Ctrl + = / - / 0', '放大 / 缩小 / 适应'],
  ['Shift + 拖动', '框选'],
]
</script>

<template>
  <div class="panel">
    <template v-if="node">
      <div class="head">
        <span class="badge" :style="{ background: NODE_META[node.type].color }">{{ NODE_META[node.type].label }}</span>
        <span class="head-title">节点属性</span>
      </div>
      <div v-if="problems.length" class="problem-box">
        <div v-for="(p, i) in problems" :key="i"><el-icon><WarningFilled /></el-icon>{{ p.message }}</div>
      </div>
      <p class="desc">{{ NODE_META[node.type].desc }}</p>
      <el-form label-position="top" size="default" :disabled="httpLocked" @submit.prevent>
        <el-form-item label="节点名称">
          <el-input :model-value="textOf(node.text)" maxlength="32" placeholder="显示在节点下方" @update:model-value="setName" />
        </el-form-item>

        <template v-if="node.type === 'wf-approve'">
          <el-form-item label="审批人">
            <el-select :model-value="np.approverType" class="full" @update:model-value="onApproverType">
              <el-option v-for="t in APPROVER_TYPES" :key="t.value" :value="t.value" :label="t.label" />
            </el-select>
            <div class="tip">{{ approverTip }}</div>
          </el-form-item>
          <el-form-item v-if="np.approverType === 'user'" label="选择成员">
            <el-select
              :model-value="np.userIds ?? []"
              multiple
              filterable
              collapse-tags
              collapse-tags-tooltip
              :max-collapse-tags="4"
              placeholder="可搜索用户名或昵称"
              class="full"
              @update:model-value="(v: number[]) => setNode({ userIds: v })"
            >
              <el-option v-for="u in users" :key="u.id" :value="u.id" :label="userLabel(u)" />
            </el-select>
          </el-form-item>
          <el-form-item v-if="np.approverType === 'role'" label="选择角色">
            <el-select
              :model-value="np.roleIds ?? []"
              multiple
              filterable
              placeholder="拥有角色的全部成员"
              class="full"
              @update:model-value="(v: number[]) => setNode({ roleIds: v })"
            >
              <el-option v-for="r in roles" :key="r.id" :value="r.id" :label="r.name">
                <span>{{ r.name }}</span><span class="option-sub">{{ r.users }} 人</span>
              </el-option>
            </el-select>
          </el-form-item>
          <el-form-item v-if="np.approverType === 'deptLeader'" label="负责人层级">
            <el-select :model-value="np.deptLevel || 1" class="full" @update:model-value="(v: number) => setNode({ deptLevel: v })">
              <el-option v-for="i in 5" :key="i" :value="i" :label="i === 1 ? '直属部门负责人' : `第 ${i} 级上级部门负责人`" />
            </el-select>
          </el-form-item>
          <el-form-item v-if="multiApprover" label="多人审批方式">
            <el-radio-group :model-value="np.mode ?? 'any'" @update:model-value="(v: unknown) => setNode({ mode: v as NodeProps['mode'] })">
              <el-radio-button v-for="m in APPROVE_MODES" :key="m.value" :value="m.value">{{ m.label }}</el-radio-button>
            </el-radio-group>
            <div class="tip">{{ modeTip }}</div>
          </el-form-item>
          <el-form-item v-if="np.approverType !== 'initiator'" label="审批操作">
            <div class="checks">
              <el-checkbox :model-value="!!np.allowReject" @update:model-value="(v: unknown) => setNode({ allowReject: !!v })">允许驳回（结束流程）</el-checkbox>
              <el-checkbox :model-value="!!np.allowReturnInitiator" @update:model-value="(v: unknown) => setNode({ allowReturnInitiator: !!v })">允许退回发起人修改</el-checkbox>
              <el-checkbox :model-value="!!np.allowTransfer" @update:model-value="(v: unknown) => setNode({ allowTransfer: !!v })">允许转交</el-checkbox>
              <el-checkbox :model-value="!!np.allowAddSign" @update:model-value="(v: unknown) => setNode({ allowAddSign: !!v })">允许加签</el-checkbox>
            </div>
          </el-form-item>
          <el-form-item v-if="np.approverType !== 'initiator'" label="可退回到">
            <el-select
              :model-value="np.returnTargets ?? []"
              multiple
              clearable
              :placeholder="returnOptions.length ? '选择之前的审批节点' : '之前没有审批节点'"
              :disabled="!returnOptions.length"
              class="full"
              @update:model-value="(v: string[]) => setNode({ returnTargets: v })"
            >
              <el-option v-for="n in returnOptions" :key="n.id" :value="n.id" :label="nodeName(n)" />
            </el-select>
            <div class="tip">图上以红色虚线「驳回至：节点」表示，退回后从该节点重新审批</div>
          </el-form-item>
          <el-form-item v-if="np.approverType !== 'initiator'" label="审批时限">
            <div class="inline">
              <el-input-number
                :model-value="np.timeoutHours ?? 0"
                :min="0"
                :max="720"
                :step="1"
                controls-position="right"
                class="hours"
                @update:model-value="(v: number | undefined) => setNode({ timeoutHours: v ?? 0 })"
              />
              <span class="unit">小时</span>
              <el-select
                :model-value="np.timeoutAction ?? 'none'"
                :disabled="!np.timeoutHours"
                class="grow"
                @update:model-value="(v: NodeProps['timeoutAction']) => setNode({ timeoutAction: v })"
              >
                <el-option value="none" label="超时仅标记" />
                <el-option value="pass" label="超时自动通过" />
                <el-option value="reject" label="超时自动驳回" />
              </el-select>
            </div>
            <div class="tip">0 表示不限时</div>
          </el-form-item>
          <el-form-item v-if="np.approverType !== 'initiator'" label="找不到审批人时">
            <el-radio-group :model-value="np.emptyPolicy ?? 'admin'" @update:model-value="(v: unknown) => setNode({ emptyPolicy: v as NodeProps['emptyPolicy'] })">
              <el-radio value="admin">转交超级管理员</el-radio>
              <el-radio value="pass">自动通过</el-radio>
            </el-radio-group>
          </el-form-item>
          <el-form-item v-if="np.approverType !== 'initiator'" label="通知">
            <el-switch :model-value="!!np.notify" @update:model-value="(v: unknown) => setNode({ notify: !!v })" />
            <span class="switch-label">有新待办时邮件通知审批人</span>
          </el-form-item>
        </template>

        <template v-else-if="node.type === 'wf-http'">
          <el-alert v-if="httpLocked" type="warning" :closable="false" show-icon title="HTTP 节点只能由超级管理员修改" class="gap" />
          <el-form-item label="请求">
            <div class="inline">
              <el-select :model-value="np.method ?? 'POST'" class="method" @update:model-value="(v: string) => setNode({ method: v })">
                <el-option v-for="m in ['GET', 'POST', 'PUT']" :key="m" :value="m" :label="m" />
              </el-select>
              <el-input :model-value="np.url" placeholder="https://" class="grow" @update:model-value="(v: string) => setNode({ url: v })" />
            </div>
            <div class="tip">只能访问 workflow.http_allow_hosts 允许的地址，禁止访问内网</div>
          </el-form-item>
          <el-form-item label="请求头">
            <div class="rows">
              <div v-for="(h, i) in np.headers ?? []" :key="i" class="inline">
                <el-input :model-value="h.key" placeholder="名称" @update:model-value="(v: string) => setHeader(i, 'key', v)" />
                <el-input :model-value="h.value" placeholder="值" @update:model-value="(v: string) => setHeader(i, 'value', v)" />
                <el-button link :icon="Delete" @click="setNode({ headers: (np.headers ?? []).filter((_, j) => j !== i) })" />
              </div>
              <el-button
                link
                type="primary"
                :icon="Plus"
                :disabled="(np.headers?.length ?? 0) >= 10"
                @click="setNode({ headers: [...(np.headers ?? []), { key: '', value: '' }] })"
              >添加请求头</el-button>
            </div>
          </el-form-item>
          <el-form-item v-if="np.method !== 'GET'" label="请求体">
            <el-input
              :model-value="np.body"
              type="textarea"
              :rows="4"
              maxlength="4096"
              placeholder='{"amount": {{amount}}}'
              @update:model-value="(v: string) => setNode({ body: v })"
            />
            <div class="tip">用 <code v-text="'{{字段标识}}'" /> 引用表单字段或流程变量</div>
          </el-form-item>
          <el-form-item label="超时与结果">
            <div class="inline">
              <el-input-number
                :model-value="np.timeoutSec ?? 10"
                :min="1"
                :max="30"
                controls-position="right"
                class="hours"
                @update:model-value="(v: number | undefined) => setNode({ timeoutSec: v ?? 10 })"
              />
              <span class="unit">秒</span>
              <el-input :model-value="np.resultVar" placeholder="结果变量名" class="grow" @update:model-value="(v: string) => setNode({ resultVar: v })" />
            </div>
            <div class="tip">响应 JSON 写入该变量，后续条件可用 变量名.字段 引用；失败时流程进入「异常」，可在流程监控中重试</div>
          </el-form-item>
        </template>

        <template v-else-if="node.type === 'wf-script'">
          <el-form-item label="计算变量">
            <div class="rows">
              <div v-for="(a, i) in np.assignments ?? []" :key="i" class="assign">
                <el-input :model-value="a.var" placeholder="变量名" class="var" @update:model-value="(v: string) => setAssignment(i, 'var', v)" />
                <span class="eq">=</span>
                <el-input :model-value="a.expr" placeholder="如 qty * price" class="grow" @update:model-value="(v: string) => setAssignment(i, 'expr', v)" />
                <el-button link :icon="Delete" @click="setNode({ assignments: (np.assignments ?? []).filter((_, j) => j !== i) })" />
              </div>
              <el-button
                link
                type="primary"
                :icon="Plus"
                :disabled="(np.assignments?.length ?? 0) >= 20"
                @click="setNode({ assignments: [...(np.assignments ?? []), { var: '', expr: '' }] })"
              >添加一行</el-button>
            </div>
            <div class="tip">按顺序计算，后面的表达式可以使用前面算出的变量；支持 + - * / 比较、and/or、三元表达式 a ? b : c</div>
          </el-form-item>
        </template>

        <template v-else-if="node.type === 'wf-decision'">
          <div class="note">
            <el-icon><InfoFilled /></el-icon>
            <span>点击从该节点连出的连线设置条件。按连线顺序依次判断，都不满足时走「默认」分支。</span>
          </div>
        </template>
        <template v-else-if="node.type === 'wf-parallel' || node.type === 'wf-join'">
          <div class="note">
            <el-icon><InfoFilled /></el-icon>
            <span>并行节点的所有分支同时进行，必须在同一个合并节点汇合；分支内可以再嵌套并行。</span>
          </div>
        </template>
      </el-form>

      <div v-if="node.type === 'wf-script' || node.type === 'wf-http' || node.type === 'wf-decision'" class="vars">
        <div class="vars-title">可用变量</div>
        <div class="vars-list">
          <el-tooltip v-for="v in variables" :key="v.name" :content="v.label" placement="top" :show-after="300">
            <code>{{ v.name }}</code>
          </el-tooltip>
        </div>
      </div>
    </template>

    <template v-else-if="edge">
      <div class="head">
        <span class="badge" :style="{ background: edge.type === 'wf-reject' ? '#f56c6c' : '#2f7cf6' }">{{ edge.type === 'wf-reject' ? '退回' : '连线' }}</span>
        <span class="head-title">{{ source ? nodeName(source) : '' }} → {{ target ? nodeName(target) : '' }}</span>
      </div>
      <div v-if="problems.length" class="problem-box">
        <div v-for="(p, i) in problems" :key="i"><el-icon><WarningFilled /></el-icon>{{ p.message }}</div>
      </div>
      <template v-if="edge.type === 'wf-reject'">
        <div class="note">
          <el-icon><InfoFilled /></el-icon>
          <span>退回连线由审批节点「{{ source ? nodeName(source) : '' }}」的「可退回到」生成，删除这条连线即取消该退回目标。</span>
        </div>
        <el-button v-if="source" class="gap" @click="emit('select', source.id)">编辑「{{ nodeName(source) }}」</el-button>
      </template>
      <el-form v-else label-position="top" @submit.prevent>
        <el-form-item label="连线文字">
          <el-input
            :model-value="textOf(edge.text)"
            maxlength="32"
            placeholder="可选，显示在连线上"
            @update:model-value="(v: string) => emit('edge', edge!.id, { text: v })"
          />
        </el-form-item>
        <template v-if="isDecisionEdge">
          <el-form-item label="默认分支">
            <el-switch :model-value="!!ep.isDefault" @update:model-value="(v: unknown) => setDefault(!!v)" />
            <span class="switch-label">其他条件都不满足时走这条</span>
          </el-form-item>
          <el-form-item v-if="!ep.isDefault">
            <template #label>
              <div class="cond-label">
                <span>分支条件</span>
                <el-switch
                  :model-value="advanced"
                  size="small"
                  inline-prompt
                  active-text="表达式"
                  inactive-text="可视化"
                  @update:model-value="(v: unknown) => toggleAdvanced(!!v)"
                />
              </div>
            </template>
            <template v-if="!advanced">
              <div v-if="!usableFields.length" class="tip">表单中还没有可用于条件的字段，请先在「表单设计」中添加，或切换为表达式</div>
              <div v-else class="rows">
                <div v-for="(rule, i) in rules" :key="i" class="rule">
                  <div class="rule-line">
                    <el-select :model-value="rule.field" placeholder="字段" class="grow" @update:model-value="(v: string) => onRuleField(rule, v)">
                      <el-option v-for="f in usableFields" :key="f.key" :value="f.key" :label="f.label" />
                    </el-select>
                    <el-select v-model="rule.op" class="op" @change="commitRules">
                      <el-option v-for="op in opsFor(fields.find((f) => f.key === rule.field))" :key="op.value" :value="op.value" :label="op.label" />
                    </el-select>
                    <el-button link :icon="Delete" @click="removeRule(i)" />
                  </div>
                  <el-select
                    v-if="fields.find((f) => f.key === rule.field)?.type === 'select'"
                    v-model="rule.value"
                    placeholder="选择值"
                    class="full"
                    @change="commitRules"
                  >
                    <el-option v-for="o in fields.find((f) => f.key === rule.field)?.options ?? []" :key="o" :value="o" :label="o" />
                  </el-select>
                  <el-date-picker
                    v-else-if="fields.find((f) => f.key === rule.field)?.type === 'date'"
                    v-model="rule.value"
                    type="date"
                    value-format="YYYY-MM-DD"
                    placeholder="选择日期"
                    class="full"
                    @change="commitRules"
                  />
                  <el-input v-else v-model="rule.value" placeholder="比较的值" @input="commitRules" />
                  <div v-if="i < rules.length - 1" class="logic">
                    <el-radio-group v-model="logic" size="small" @change="commitRules">
                      <el-radio-button value="and">并且</el-radio-button>
                      <el-radio-button value="or">或者</el-radio-button>
                    </el-radio-group>
                  </div>
                </div>
                <el-button link type="primary" :icon="Plus" :disabled="rules.length >= 10" @click="addRule">添加条件</el-button>
                <div v-if="incompleteRule" class="warn">条件未填写完整</div>
              </div>
            </template>
            <template v-else>
              <el-input
                v-model="expression"
                type="textarea"
                :rows="3"
                maxlength="500"
                placeholder='如 amount >= 5000 && dept == "研发部"'
                @input="commitCondition(expression, { advanced: true, rules: [] })"
              />
            </template>
            <div v-if="ep.condition" class="expr-preview"><code>{{ ep.condition }}</code></div>
          </el-form-item>
        </template>
        <div v-else-if="source?.type === 'wf-parallel'" class="note">
          <el-icon><InfoFilled /></el-icon><span>并行分支，所有分支都会执行，无需条件。</span>
        </div>
      </el-form>
    </template>

    <template v-else>
      <div class="head"><span class="head-title">{{ multi ? `已选中 ${multi} 个元素` : '流程概览' }}</span></div>
      <div class="stats">
        <div><b>{{ counts.nodes }}</b><span>节点</span></div>
        <div><b>{{ counts.approve }}</b><span>审批节点</span></div>
        <div><b>{{ counts.flows }}</b><span>连线</span></div>
      </div>
      <p class="desc">点击节点或连线编辑属性。一个完整的流程需要：一个开始节点、至少一个成功/失败结束节点，且所有节点都能从开始到达结束。</p>
      <div class="vars-title">快捷键</div>
      <dl class="keys">
        <template v-for="[k, v] in shortcuts" :key="k">
          <dt><kbd>{{ k }}</kbd></dt>
          <dd>{{ v }}</dd>
        </template>
      </dl>
    </template>
  </div>
</template>

<style scoped>
.panel {
  padding: 14px 16px 20px;
  font-size: 13px;
}

.head {
  display: flex;
  align-items: center;
  gap: 8px;
  margin-bottom: 10px;
}

.head-title {
  font-weight: 600;
  color: var(--el-text-color-primary);
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.badge {
  flex-shrink: 0;
  padding: 1px 8px;
  border-radius: 10px;
  color: #fff;
  font-size: 12px;
  line-height: 18px;
}

.desc {
  margin: 0 0 14px;
  line-height: 1.6;
  color: var(--el-text-color-secondary);
  font-size: 12px;
}

.problem-box {
  margin-bottom: 10px;
  padding: 8px 10px;
  border-radius: 4px;
  background: var(--el-color-danger-light-9);
  color: var(--el-color-danger);
  font-size: 12px;
  line-height: 1.6;
}

.problem-box .el-icon {
  margin-right: 4px;
  vertical-align: -2px;
}

.full,
.grow {
  width: 100%;
}

.grow {
  flex: 1;
  min-width: 0;
}

.tip {
  width: 100%;
  margin-top: 4px;
  font-size: 12px;
  line-height: 1.5;
  color: var(--el-text-color-secondary);
}

.warn {
  font-size: 12px;
  color: var(--el-color-warning);
}

.checks {
  display: flex;
  flex-direction: column;
}

.checks .el-checkbox {
  height: 26px;
}

.inline {
  display: flex;
  align-items: center;
  gap: 6px;
  width: 100%;
}

.hours {
  width: 96px;
}

.method {
  width: 88px;
  flex-shrink: 0;
}

.unit {
  flex-shrink: 0;
  color: var(--el-text-color-secondary);
}

.rows {
  display: flex;
  flex-direction: column;
  align-items: flex-start;
  gap: 8px;
  width: 100%;
}

.rows > .inline,
.rows > .rule,
.rows > .assign {
  width: 100%;
}

.assign {
  display: flex;
  align-items: center;
  gap: 4px;
}

.assign .var {
  width: 90px;
  flex-shrink: 0;
}

.eq {
  color: var(--el-text-color-secondary);
}

.rule {
  display: flex;
  flex-direction: column;
  gap: 6px;
  padding: 8px;
  border-radius: 4px;
  background: var(--el-fill-color-lighter);
}

.rule-line {
  display: flex;
  align-items: center;
  gap: 6px;
}

.rule-line .op {
  width: 100px;
  flex-shrink: 0;
}

.logic {
  display: flex;
  justify-content: center;
  margin: 2px 0 -2px;
}

.cond-label {
  display: inline-flex;
  align-items: center;
  gap: 8px;
}

.expr-preview {
  width: 100%;
  margin-top: 6px;
  padding: 4px 8px;
  border-radius: 4px;
  background: var(--el-fill-color-light);
  font-size: 12px;
  word-break: break-all;
}

.switch-label {
  margin-left: 8px;
  color: var(--el-text-color-secondary);
  font-size: 12px;
}

.option-sub {
  float: right;
  margin-left: 12px;
  font-size: 12px;
  color: var(--el-text-color-secondary);
}

.note {
  display: flex;
  gap: 6px;
  padding: 8px 10px;
  border-radius: 4px;
  background: var(--el-color-primary-light-9);
  line-height: 1.6;
  color: var(--el-text-color-regular);
  font-size: 12px;
}

.note .el-icon {
  margin-top: 3px;
  flex-shrink: 0;
  color: var(--el-color-primary);
}

.gap {
  margin: 10px 0;
}

.vars {
  margin-top: 8px;
}

.vars-title {
  margin: 12px 0 8px;
  font-size: 12px;
  font-weight: 600;
  color: var(--el-text-color-regular);
}

.vars-list {
  display: flex;
  flex-wrap: wrap;
  gap: 6px;
}

.vars-list code {
  padding: 1px 6px;
  border-radius: 3px;
  background: var(--el-fill-color);
  font-size: 12px;
  cursor: default;
}

.stats {
  display: grid;
  grid-template-columns: repeat(3, 1fr);
  gap: 8px;
  margin-bottom: 12px;
}

.stats > div {
  display: flex;
  flex-direction: column;
  align-items: center;
  padding: 10px 0;
  border-radius: 6px;
  background: var(--el-fill-color-lighter);
}

.stats b {
  font-size: 20px;
  color: var(--el-text-color-primary);
}

.stats span {
  font-size: 12px;
  color: var(--el-text-color-secondary);
}

.keys {
  display: grid;
  grid-template-columns: auto 1fr;
  gap: 6px 10px;
  margin: 0;
  font-size: 12px;
}

.keys dt {
  margin: 0;
}

.keys dd {
  margin: 0;
  color: var(--el-text-color-secondary);
}

kbd {
  padding: 1px 5px;
  border: 1px solid var(--el-border-color);
  border-bottom-width: 2px;
  border-radius: 3px;
  background: #fff;
  font-family: inherit;
  font-size: 11px;
}
</style>
