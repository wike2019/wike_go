import LogicFlow, {
  CircleNode,
  CircleNodeModel,
  DiamondNode,
  DiamondNodeModel,
  PolylineEdge,
  PolylineEdgeModel,
  RectNode,
  RectNodeModel,
  h,
} from '@logicflow/core'
import { NODE_META, type NodeState, type WfNodeType } from '@/types/workflow'

/** 节点状态对应的描边：设计器校验出错为 error，查看实例时为 done / active / failed / pending */
const STATE_STROKE: Record<NodeState, string> = {
  done: '#18a058',
  active: '#f59e0b',
  failed: '#e5484d',
  canceled: '#a3a9b3',
  pending: '#c0c4cc',
  error: '#e5484d',
}

function stateOf(model: { properties: Record<string, unknown> }): NodeState | undefined {
  return model.properties?._state as NodeState | undefined
}

function nodeStyle(type: WfNodeType, state: NodeState | undefined) {
  const meta = NODE_META[type]
  const style: Record<string, unknown> = { fill: meta.color, stroke: meta.color, strokeWidth: 1 }
  if (state === 'pending' || state === 'canceled') {
    style.fill = '#dcdfe6'
    style.stroke = '#c0c4cc'
  } else if (state) {
    style.stroke = STATE_STROKE[state]
    style.strokeWidth = state === 'error' ? 3 : 2.5
    if (state === 'error') style.strokeDasharray = '4 3'
  }
  return style
}

function textStyle(state: NodeState | undefined) {
  return {
    fontSize: 12,
    color: state === 'error' ? '#e5484d' : state === 'pending' || state === 'canceled' ? '#a3a9b3' : '#303133',
    overflowMode: 'ellipsis' as const,
  }
}

/** 节点形状内显示类型名称，节点名称（可编辑的文本）显示在形状下方 */
function innerLabel(x: number, y: number, label: string, muted: boolean) {
  return h(
    'text',
    {
      x,
      y,
      fill: muted ? '#909399' : '#fff',
      fontSize: 12,
      textAnchor: 'middle',
      dominantBaseline: 'central',
      style: 'pointer-events: none; user-select: none;',
    },
    label,
  )
}

function pulse(x: number, y: number, rx: number, ry: number, active: boolean) {
  if (!active) return null
  return h('rect', {
    x: x - rx - 5,
    y: y - ry - 5,
    width: (rx + 5) * 2,
    height: (ry + 5) * 2,
    rx: 10,
    fill: 'none',
    stroke: '#f59e0b',
    strokeWidth: 2,
    class: 'wf-node-pulse',
  })
}

function placeTextBelow(model: { text: { x: number; y: number }; x: number; y: number; height: number }) {
  model.text = { ...model.text, x: model.x, y: model.y + model.height / 2 + 13 }
}

function makeCircle(type: WfNodeType) {
  class Model extends CircleNodeModel {
    initNodeData(data: LogicFlow.NodeConfig) {
      super.initNodeData(data)
      this.r = 20
      placeTextBelow(this)
      this.text.draggable = false
    }
    getNodeStyle() {
      return { ...super.getNodeStyle(), ...nodeStyle(type, stateOf(this)) }
    }
    getTextStyle() {
      return { ...super.getTextStyle(), ...textStyle(stateOf(this)) }
    }
  }
  class View extends CircleNode {
    getShape() {
      const { model } = this.props
      const state = stateOf(model)
      return h('g', {}, [
        pulse(model.x, model.y, model.r, model.r, state === 'active'),
        super.getShape(),
        innerLabel(model.x, model.y, NODE_META[type].label, state === 'pending' || state === 'canceled'),
      ])
    }
  }
  return { type, model: Model, view: View }
}

function makeRect(type: WfNodeType) {
  class Model extends RectNodeModel {
    initNodeData(data: LogicFlow.NodeConfig) {
      super.initNodeData(data)
      this.width = 72
      this.height = 40
      this.radius = 8
      placeTextBelow(this)
      this.text.draggable = false
    }
    getNodeStyle() {
      return { ...super.getNodeStyle(), ...nodeStyle(type, stateOf(this)) }
    }
    getTextStyle() {
      return { ...super.getTextStyle(), ...textStyle(stateOf(this)) }
    }
  }
  class View extends RectNode {
    getShape() {
      const { model } = this.props
      const state = stateOf(model)
      return h('g', {}, [
        pulse(model.x, model.y, model.width / 2, model.height / 2, state === 'active'),
        super.getShape(),
        innerLabel(model.x, model.y, NODE_META[type].label, state === 'pending' || state === 'canceled'),
      ])
    }
  }
  return { type, model: Model, view: View }
}

function makeDiamond(type: WfNodeType) {
  class Model extends DiamondNodeModel {
    initNodeData(data: LogicFlow.NodeConfig) {
      super.initNodeData(data)
      this.rx = 26
      this.ry = 26
      placeTextBelow(this)
      this.text.draggable = false
    }
    getNodeStyle() {
      return { ...super.getNodeStyle(), ...nodeStyle(type, stateOf(this)) }
    }
    getTextStyle() {
      return { ...super.getTextStyle(), ...textStyle(stateOf(this)) }
    }
  }
  class View extends DiamondNode {
    getShape() {
      const { model } = this.props
      const state = stateOf(model)
      return h('g', {}, [
        pulse(model.x, model.y, model.rx, model.ry, state === 'active'),
        super.getShape(),
        innerLabel(model.x, model.y, NODE_META[type].label, state === 'pending' || state === 'canceled'),
      ])
    }
  }
  return { type, model: Model, view: View }
}

/** 流转连线：蓝色虚线流动动画；查看实例时已走过的连线为绿色，未走过为灰色 */
class FlowEdgeModel extends PolylineEdgeModel {
  setAttributes() {
    super.setAttributes()
    const state = this.properties?._state as string | undefined
    this.isAnimation = state !== 'pending'
  }
  getEdgeStyle() {
    const style = super.getEdgeStyle()
    const state = this.properties?._state as string | undefined
    const stroke = state === 'done' ? '#18a058' : state === 'pending' ? '#c0c4cc' : state === 'error' ? '#e5484d' : '#2f7cf6'
    return { ...style, stroke, strokeWidth: state === 'error' ? 2.5 : 1.5, strokeDasharray: '4 4' }
  }
  getEdgeAnimationStyle() {
    const style = super.getEdgeAnimationStyle()
    const state = this.properties?._state as string | undefined
    return {
      ...style,
      stroke: state === 'done' ? '#18a058' : '#2f7cf6',
      strokeDasharray: '4 4',
      animationDuration: '18s' as const,
      animationDirection: 'reverse',
    }
  }
  getTextStyle() {
    const style = super.getTextStyle()
    return {
      ...style,
      fontSize: 12,
      color: '#303133',
      background: { ...style.background, fill: '#fff', stroke: 'transparent', radius: 3 },
    }
  }
}

/** 退回连线：红色虚线，由审批节点的退回目标生成 */
class RejectEdgeModel extends PolylineEdgeModel {
  initEdgeData(data: LogicFlow.EdgeConfig) {
    super.initEdgeData(data)
    this.offset = 40
    this.text.editable = false
  }
  getEdgeStyle() {
    const style = super.getEdgeStyle()
    const muted = this.properties?._state === 'pending'
    return { ...style, stroke: muted ? '#f3c5c5' : '#f56c6c', strokeWidth: 1, strokeDasharray: '5 4' }
  }
  getTextStyle() {
    const style = super.getTextStyle()
    return {
      ...style,
      fontSize: 11,
      color: '#e5484d',
      background: { ...style.background, fill: '#fef0f0', stroke: '#fbc4c4', radius: 3 },
    }
  }
  getOutlineStyle() {
    return { ...super.getOutlineStyle(), stroke: '#f56c6c' }
  }
}

export function registerWorkflowElements(lf: LogicFlow) {
  lf.batchRegister([
    makeCircle('wf-start'),
    makeRect('wf-approve'),
    makeRect('wf-http'),
    makeRect('wf-script'),
    makeCircle('wf-success'),
    makeCircle('wf-fail'),
    makeDiamond('wf-decision'),
    makeDiamond('wf-parallel'),
    makeDiamond('wf-join'),
    { type: 'wf-flow', view: PolylineEdge, model: FlowEdgeModel },
    { type: 'wf-reject', view: PolylineEdge, model: RejectEdgeModel },
  ])
}
