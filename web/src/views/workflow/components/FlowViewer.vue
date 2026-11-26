<script setup lang="ts">
import { onBeforeUnmount, onMounted, useTemplateRef, watch } from 'vue'
import { FullScreen, ZoomIn, ZoomOut } from '@element-plus/icons-vue'
import LogicFlow from '@logicflow/core'
import '@logicflow/core/lib/style/index.css'
import type { WfGraph } from '@/types/workflow'
import { registerWorkflowElements } from './lf/register'

const props = defineProps<{
  graph: WfGraph
  /** 不传时按设计稿显示；传入时未到达的节点显示为灰色 */
  nodeStates?: Record<string, string>
  doneEdges?: string[]
  /** 借用节点状态表达其他含义（如 AI 方案的改动）时隐藏实例状态图例 */
  hideLegend?: boolean
}>()

const canvasRef = useTemplateRef('canvasRef')
let lf: LogicFlow | undefined
let observer: ResizeObserver | undefined

function decorate(): WfGraph {
  const states = props.nodeStates
  const done = new Set(props.doneEdges ?? [])
  const nodes = props.graph.nodes.map((n) => {
    const properties = { ...n.properties }
    delete properties._state
    if (states) properties._state = (states[n.id] as never) ?? 'pending'
    return { ...n, properties }
  })
  const edges = props.graph.edges.map((e) => {
    const properties = { ...e.properties }
    delete properties._state
    if (states) properties._state = e.type === 'wf-flow' && done.has(e.id) ? 'done' : 'pending'
    return { ...e, properties }
  })
  return { nodes, edges }
}

function draw() {
  if (!lf) return
  lf.render(decorate() as unknown as LogicFlow.GraphConfigData)
  requestAnimationFrame(fit)
}

function fit() {
  if (!lf) return
  lf.fitView(30, 30)
  if (lf.getTransform().SCALE_X > 1) {
    lf.resetZoom()
    lf.translateCenter()
  }
}

onMounted(() => {
  if (!canvasRef.value) return
  lf = new LogicFlow({
    container: canvasRef.value,
    isSilentMode: true,
    grid: { size: 16, visible: true, type: 'dot', config: { color: '#d3d7de', thickness: 1.2 } },
    background: { backgroundColor: '#fafbfc' },
    keyboard: { enabled: false },
    history: false,
    stopScrollGraph: true,
    stopZoomGraph: false,
    hoverOutline: false,
    nodeSelectedOutline: false,
    edgeSelectedOutline: false,
  })
  lf.setTheme({ arrow: { offset: 8, verticalLength: 4 } })
  registerWorkflowElements(lf)
  draw()
  let last = 0
  observer = new ResizeObserver(([entry]) => {
    const w = Math.round(entry?.contentRect.width ?? 0)
    if (w && w !== last) {
      last = w
      fit()
    }
  })
  observer.observe(canvasRef.value)
})

watch(() => [props.graph, props.nodeStates, props.doneEdges], draw)

onBeforeUnmount(() => {
  observer?.disconnect()
  lf?.destroy()
  lf = undefined
})
</script>

<template>
  <div class="viewer">
    <div ref="canvasRef" class="canvas" />
    <div class="tools">
      <el-button-group size="small">
        <el-button :icon="ZoomOut" title="缩小" @click="lf?.zoom(false)" />
        <el-button :icon="ZoomIn" title="放大" @click="lf?.zoom(true)" />
        <el-button :icon="FullScreen" title="适应" @click="fit" />
      </el-button-group>
    </div>
    <div v-if="nodeStates && !hideLegend" class="legend">
      <span><i class="done" />已完成</span>
      <span><i class="active" />进行中</span>
      <span><i class="failed" />异常</span>
      <span><i class="pending" />未到达</span>
    </div>
  </div>
</template>

<style scoped>
.viewer {
  position: relative;
  height: 100%;
  min-height: 240px;
  border: 1px solid var(--el-border-color-lighter);
  border-radius: 6px;
  overflow: hidden;
}

.canvas {
  width: 100%;
  height: 100%;
}

.tools {
  position: absolute;
  top: 8px;
  right: 8px;
}

.legend {
  position: absolute;
  left: 10px;
  bottom: 8px;
  display: flex;
  gap: 12px;
  padding: 3px 10px;
  border-radius: 12px;
  background: rgb(255 255 255 / 90%);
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
  border-radius: 2px;
  border: 2px solid;
}

.legend .done {
  border-color: #18a058;
}

.legend .active {
  border-color: #f59e0b;
}

.legend .failed {
  border-color: #e5484d;
}

.legend .pending {
  border-color: #c0c4cc;
  background: #dcdfe6;
}

:deep(.wf-node-pulse) {
  animation: wf-viewer-pulse 1.4s ease-in-out infinite;
}

@keyframes wf-viewer-pulse {
  0%,
  100% {
    opacity: 0.25;
  }

  50% {
    opacity: 1;
  }
}
</style>
