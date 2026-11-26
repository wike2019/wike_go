import { describe, expect, it } from 'vitest'
import type { FormField, WfGraph } from '@/types/workflow'
import {
  buildCondition,
  cleanGraph,
  describeCondition,
  diffRejectEdges,
  formatFieldValue,
  parseCondition,
  rejectEdgeId,
  upstreamApprovers,
} from '@/utils/workflow'

const fields: FormField[] = [
  { key: 'days', label: '请假天数', type: 'number', required: true },
  { key: 'leaveType', label: '请假类型', type: 'select', required: true, options: ['年假', '事假'] },
  { key: 'reason', label: '事由', type: 'textarea', required: false },
]

function graph(returnTargets: string[] = []): WfGraph {
  return {
    nodes: [
      { id: 'start', type: 'wf-start', x: 0, y: 0, properties: {} },
      { id: 'a', type: 'wf-approve', x: 0, y: 0, text: '部门审批', properties: {} },
      { id: 'b', type: 'wf-approve', x: 0, y: 0, text: { value: '人事复核' }, properties: { returnTargets } },
      { id: 'ok', type: 'wf-success', x: 0, y: 0, properties: {} },
    ],
    edges: [
      { id: 'e1', type: 'wf-flow', sourceNodeId: 'start', targetNodeId: 'a', properties: {} },
      { id: 'e2', type: 'wf-flow', sourceNodeId: 'a', targetNodeId: 'b', properties: {} },
      { id: 'e3', type: 'wf-flow', sourceNodeId: 'b', targetNodeId: 'ok', properties: {} },
    ],
  }
}

describe('workflow conditions', () => {
  it('builds expressions from rules and quotes strings', () => {
    expect(buildCondition([{ field: 'days', op: '>', value: '3' }], 'and', fields)).toBe('days > 3')
    expect(
      buildCondition(
        [
          { field: 'days', op: '>=', value: '1.5' },
          { field: 'leaveType', op: '==', value: '年"假' },
        ],
        'or',
        fields,
      ),
    ).toBe('days >= 1.5 || leaveType == "年\\"假"')
  })

  it('returns null for incomplete rules', () => {
    expect(buildCondition([{ field: 'days', op: '>', value: '' }], 'and', fields)).toBeNull()
    expect(buildCondition([{ field: 'days', op: '>', value: 'abc' }], 'and', fields)).toBeNull()
    expect(buildCondition([{ field: 'missing', op: '==', value: '1' }], 'and', fields)).toBeNull()
  })

  it('parses simple expressions back to rules and falls back for complex ones', () => {
    expect(parseCondition('days > 3 && leaveType == "年假"', fields)).toEqual({
      logic: 'and',
      rules: [
        { field: 'days', op: '>', value: '3' },
        { field: 'leaveType', op: '==', value: '年假' },
      ],
    })
    expect(parseCondition('(days > 3) || leaveType == "事假"', fields)).toBeNull()
    expect(parseCondition('days > 3 && days < 5 || days == 9', fields)).toBeNull()
    expect(parseCondition('amount > 3', fields)).toBeNull()
    expect(parseCondition('days != 2', fields)?.rules[0]).toEqual({ field: 'days', op: '!=', value: '2' })
  })

  it('describes conditions with field labels', () => {
    expect(describeCondition('days > 3', fields)).toBe('请假天数 > 3')
    expect(describeCondition('days >= 1 || leaveType == "年假"', fields)).toBe('请假天数 ≥ 1 或 请假类型 = 年假')
    expect(describeCondition('len(reason) > 10', fields)).toBe('len(reason) > 10')
  })
})

describe('reject edges', () => {
  it('lists upstream approvers only', () => {
    expect(upstreamApprovers(graph(), 'b').map((n) => n.id)).toEqual(['a'])
    expect(upstreamApprovers(graph(), 'a')).toEqual([])
  })

  it('adds, renames and removes reject edges from return targets', () => {
    const g = graph(['a'])
    const diff = diffRejectEdges(g)
    expect(diff.add).toHaveLength(1)
    expect(diff.add[0]).toMatchObject({ id: rejectEdgeId('b', 'a'), type: 'wf-reject', sourceNodeId: 'b', targetNodeId: 'a', text: '驳回至：部门审批' })

    g.edges.push({ ...diff.add[0]!, text: '驳回至：旧名称' })
    expect(diffRejectEdges(g)).toMatchObject({ add: [], remove: [], rename: [{ id: 'r_b_a', text: '驳回至：部门审批' }] })

    g.nodes[2]!.properties.returnTargets = []
    expect(diffRejectEdges(g).remove).toEqual(['r_b_a'])
  })

  it('drops return targets that are no longer upstream', () => {
    const g = graph(['a', 'ok', 'gone'])
    const diff = diffRejectEdges(g)
    expect(diff.props).toEqual({ b: ['a'] })
    expect(diff.add.map((e) => e.targetNodeId)).toEqual(['a'])
  })

  it('strips display-only state before saving', () => {
    const g = graph()
    g.nodes[1]!.properties._state = 'error'
    expect(cleanGraph(g).nodes[1]!.properties).toEqual({})
  })
})

describe('formatFieldValue', () => {
  it('formats by field type', () => {
    expect(formatFieldValue({ key: 'x', label: 'x', type: 'number', required: false, precision: 2 }, 12345.678)).toBe('12,345.68')
    expect(formatFieldValue({ key: 'x', label: 'x', type: 'daterange', required: false }, ['2026-10-01', '2026-10-03'])).toBe(
      '2026-10-01 至 2026-10-03',
    )
    expect(formatFieldValue({ key: 'x', label: 'x', type: 'user', required: false, multiple: true }, [1, 2], { 1: '张三' })).toBe('张三、用户2')
    expect(formatFieldValue({ key: 'x', label: 'x', type: 'text', required: false }, '')).toBe('-')
  })
})
