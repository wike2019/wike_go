import { connect, use } from 'echarts/core'
import { LineChart } from 'echarts/charts'
import { GridComponent, LegendComponent, TooltipComponent } from 'echarts/components'
import { CanvasRenderer } from 'echarts/renderers'

use([LineChart, GridComponent, LegendComponent, TooltipComponent, CanvasRenderer])

/** 同组图表共享悬停位置，鼠标移到任一图表时其余图表同步显示同一时刻的数值 */
export const MONITOR_CHART_GROUP = 'monitor-dashboard'
connect(MONITOR_CHART_GROUP)
