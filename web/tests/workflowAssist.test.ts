import { describe, expect, it } from 'vitest'
import type { FormField, WfGraph } from '@/types/workflow'
import { assistMessages, diffGraph, hasChanges, prepareProposal, sameForm } from '@/utils/workflowAssist'

const fields: FormField[] = [{ key: 'days', label: '请假天数', type: 'number', required: true }]

function current(): WfGraph {
  return {
    nodes: [
      { id: 'start', type: 'wf-start', x: 100, y: 200, text: '发起', properties: {} },
      { id: 'a', type: 'wf-approve', x: 300, y: 200, text: '部门审批', properties: { mode: 'or', assignees: [{ type: 'leader' }] } },
      { id: 'ok', type: 'wf-success', x: 500, y: 200, text: '通过', properties: {} },
    ],
    edges: [
      { id: 'e1', type: 'wf-flow', sourceNodeId: 'start', targetNodeId: 'a', properties: {} },
      { id: 'e2', type: 'wf-flow', sourceNodeId: 'a', targetNodeId: 'ok', properties: {} },
      { id: 'r1', type: 'wf-reject', sourceNodeId: 'a', targetNodeId: 'start', properties: {} },
    ],
  }
}

describe('workflow assistant diff', () => {
  it('ignores coordinates, empty values and display-only properties', () => {
    const next = current()
    next.nodes[1]!.x = 999
    next.nodes[1]!.properties = { ...next.nodes[1]!.properties, _state: 'done', returnTargets: [], timeout: 0 }
    next.edges.pop()
    const c = diffGraph(current(), next)
    expect(hasChanges(c)).toBe(false)
  })

  it('reports added, modified and removed nodes and edges', () => {
    const next = current()
    next.nodes[1]!.text = '主管审批'
    next.nodes.push({ id: 'fin', type: 'wf-approve', x: 0, y: 0, text: '财务审批', properties: {} })
    next.edges = [
      next.edges[0]!,
      { id: 'e2', type: 'wf-flow', sourceNodeId: 'a', targetNodeId: 'fin', properties: {} },
      { id: 'e3', type: 'wf-flow', sourceNodeId: 'fin', targetNodeId: 'ok', properties: {} },
    ]
    const c = diffGraph(current(), next)
    expect(c.added.map((n) => n.id)).toEqual(['fin'])
    expect(c.modified.map((n) => n.id)).toEqual(['a'])
    expect(c.removed).toEqual([])
    expect([c.addedEdges, c.removedEdges, c.modifiedEdges]).toEqual([2, 1, 0])
    expect(c.changedEdges).toEqual(['e2', 'e3'])

    const shrunk = diffGraph(current(), { nodes: current().nodes.filter((n) => n.id !== 'a'), edges: [] })
    expect(shrunk.removed.map((n) => n.id)).toEqual(['a'])
    expect(shrunk.removedEdges).toBe(2)
  })

  it('detects condition changes on kept edges', () => {
    const before = current()
    before.edges[1]!.properties = { condition: 'days > 3' }
    const after = current()
    after.edges[1]!.properties = { condition: 'days > 5' }
    const c = diffGraph(before, after)
    expect(c.modifiedEdges).toBe(1)
    expect(c.changedEdges).toEqual(['e2'])
  })

  it('compares forms regardless of omitted empty values', () => {
    const a = { fields: [{ key: 'days', label: '请假天数', type: 'number' as const, required: true, min: 0 }] }
    expect(sameForm(a, { fields: [{ ...a.fields[0]!, options: [], placeholder: '' }] })).toBe(true)
    expect(sameForm(a, { fields: [{ key: 'days', label: '请假天数', type: 'number', required: true }] })).toBe(false)
    expect(sameForm(a, { fields: [{ ...a.fields[0]!, required: false }] })).toBe(false)
  })
})

describe('prepareProposal', () => {
  it('keeps visual condition rules when the expression is unchanged and labels decision branches', () => {
    const cur: WfGraph = {
      nodes: [{ id: 'd', type: 'wf-decision', x: 0, y: 0, properties: {} }],
      edges: [
        {
          id: 'e1',
          type: 'wf-flow',
          sourceNodeId: 'd',
          targetNodeId: 'a',
          text: '超过3天',
          properties: { condition: 'days > 3', rules: [{ field: 'days', op: '>', value: '3' }], logic: 'and' },
        },
      ],
    }
    const proposed: WfGraph = {
      nodes: cur.nodes,
      edges: [
        { id: 'e1', type: 'wf-flow', sourceNodeId: 'd', targetNodeId: 'a', text: '超过3天', properties: { condition: 'days > 3' } },
        { id: 'e2', type: 'wf-flow', sourceNodeId: 'd', targetNodeId: 'b', properties: { condition: 'days > 10' } },
        { id: 'e3', type: 'wf-flow', sourceNodeId: 'd', targetNodeId: 'c', properties: { isDefault: true } },
      ],
    }
    const out = prepareProposal(cur, proposed, fields)
    expect(out.edges[0]!.properties).toEqual(cur.edges[0]!.properties)
    expect(out.edges[1]!.text).toBe('请假天数 > 10')
    expect(out.edges[1]!.properties?.rules).toBeUndefined()
    expect(out.edges[2]!.text).toBe('默认')
    expect(proposed.edges[0]!.properties).toEqual({ condition: 'days > 3' })
  })
})

describe('assistMessages', () => {
  it('pairs questions with finished replies and notes proposal state', () => {
    const msgs = assistMessages([
      { role: 'user', content: '建一个请假流程' },
      { role: 'assistant', content: '已生成', state: 'applied' },
      { role: 'user', content: '加财务审批' },
      { role: 'assistant', content: '已加入', state: 'discarded' },
      { role: 'user', content: '失败的提问' },
      { role: 'assistant', content: '', error: '请求失败' },
      { role: 'user', content: '进行中' },
      { role: 'assistant', content: '', pending: true },
    ])
    expect(msgs).toEqual([
      { role: 'user', content: '建一个请假流程' },
      { role: 'assistant', content: '已生成' },
      { role: 'user', content: '加财务审批' },
      { role: 'assistant', content: '已加入（用户放弃了这个方案）' },
    ])
  })

  it('keeps only the most recent history', () => {
    const turns = Array.from({ length: 30 }, (_, i) => [
      { role: 'user' as const, content: `q${i}` },
      { role: 'assistant' as const, content: `a${i}` },
    ]).flat()
    const msgs = assistMessages(turns)
    expect(msgs).toHaveLength(18)
    expect(msgs[0]).toEqual({ role: 'user', content: 'q21' })
  })
})
