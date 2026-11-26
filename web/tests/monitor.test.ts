import { describe, expect, it } from 'vitest'
import {
  DASHBOARD_LAYOUTS,
  alertDuration,
  formatDuration,
  formatMetricValue,
  groupMetrics,
  hasData,
  maxLatest,
  panelSeries,
  sumLatest,
  type AlertEvent,
  type MetricDef,
  type MonitorOverview,
  type SeriesResult,
} from '@/types/monitor'

describe('formatMetricValue', () => {
  it('formats by unit', () => {
    expect(formatMetricValue(12.345, 'percent')).toBe('12.3%')
    expect(formatMetricValue(12.345, 'percent', true)).toBe('12%')
    expect(formatMetricValue(1536, 'bytes')).toBe('1.5 KB')
    expect(formatMetricValue(3 * 1024 ** 3, 'bytesPerSecond')).toBe('3.0 GB/s')
    expect(formatMetricValue(512, 'bytes')).toBe('512 B')
    expect(formatMetricValue(1500, 'ms')).toBe('1.5 s')
    expect(formatMetricValue(12.34, 'ms')).toBe('12.3 ms')
    expect(formatMetricValue(90061, 'seconds')).toBe('1天 1小时')
    expect(formatMetricValue(2.5, 'count')).toBe('2.5')
  })

  it('shows a dash for missing values', () => {
    expect(formatMetricValue(null, 'percent')).toBe('—')
    expect(formatMetricValue(undefined, 'bytes')).toBe('—')
    expect(formatMetricValue(Number.NaN, 'ms')).toBe('—')
  })
})

describe('formatDuration', () => {
  it('keeps the two largest units', () => {
    expect(formatDuration(0)).toBe('0秒')
    expect(formatDuration(59)).toBe('59秒')
    expect(formatDuration(3661)).toBe('1小时 1分钟')
    expect(formatDuration(86400 * 3 + 5)).toBe('3天 5秒')
  })
})

describe('dashboard layout', () => {
  const allGroups = Object.values(DASHBOARD_LAYOUTS).flat()

  it('keeps every group within the backend limit of 30 metrics per query', () => {
    for (const group of allGroups) {
      const metrics = groupMetrics(group)
      expect(metrics.length).toBeGreaterThan(0)
      expect(metrics.length).toBeLessThanOrEqual(30)
    }
  })

  it('uses unique panel titles within a group and unique group keys within a page', () => {
    for (const group of allGroups) {
      const titles = group.panels.map((p) => p.title)
      expect(new Set(titles).size).toBe(titles.length)
    }
    for (const layout of Object.values(DASHBOARD_LAYOUTS)) {
      const keys = layout.map((g) => g.key)
      expect(new Set(keys).size).toBe(keys.length)
    }
  })
})

describe('panelSeries', () => {
  const defs = new Map<string, MetricDef>([
    ['net.rx_bps', { key: 'net.rx_bps', name: '接收', group: 'host', unit: 'bytesPerSecond', seriesTag: 'iface' }],
    ['net.tx_bps', { key: 'net.tx_bps', name: '发送', group: 'host', unit: 'bytesPerSecond', seriesTag: 'iface' }],
    ['disk.used_pct', { key: 'disk.used_pct', name: '磁盘使用率', group: 'host', unit: 'percent', seriesTag: 'mount' }],
    ['cpu.usage', { key: 'cpu.usage', name: 'CPU 使用率', group: 'host', unit: 'percent' }],
  ])
  const result = (metric: string, names: string[]): SeriesResult => ({
    metric,
    step: 15,
    source: 'tdengine',
    series: names.map((name) => ({ name, data: [[1, 1]] })),
  })

  it('names series by metric and tag', () => {
    const results = new Map([
      ['net.rx_bps', result('net.rx_bps', ['eth0'])],
      ['net.tx_bps', result('net.tx_bps', ['eth0'])],
    ])
    const series = panelSeries({ title: '网络', metrics: ['net.rx_bps', 'net.tx_bps'], unit: 'bytesPerSecond' }, results, defs)
    expect(series.map((s) => s.name)).toEqual(['接收 · eth0', '发送 · eth0'])
  })

  it('uses only the tag for single-metric panels and the metric name for single series', () => {
    const results = new Map([
      ['disk.used_pct', result('disk.used_pct', ['/', '/data'])],
      ['cpu.usage', result('cpu.usage', [''])],
    ])
    expect(panelSeries({ title: '磁盘', metrics: ['disk.used_pct'], unit: 'percent' }, results, defs).map((s) => s.name)).toEqual(
      ['/', '/data'],
    )
    expect(panelSeries({ title: 'CPU', metrics: ['cpu.usage'], unit: 'percent' }, results, defs).map((s) => s.name)).toEqual([
      'CPU 使用率',
    ])
  })

  it('treats null-only series as empty', () => {
    expect(hasData([{ name: 'a', data: [[1, null]] }])).toBe(false)
    expect(hasData([{ name: 'a', data: [[1, null], [2, 0]] }])).toBe(true)
  })
})

describe('overview helpers', () => {
  const overview = {
    metrics: {
      'disk.used_pct': [
        { series: '/', value: 40 },
        { series: '/data', value: 85 },
        { series: '/tmp', value: null },
      ],
      'net.rx_bps': [
        { series: 'eth0', value: 100 },
        { series: 'eth1', value: 50 },
      ],
    },
  } as unknown as MonitorOverview

  it('finds the fullest disk and sums traffic', () => {
    expect(maxLatest(overview, 'disk.used_pct')).toEqual({ series: '/data', value: 85 })
    expect(sumLatest(overview, 'net.rx_bps')).toBe(150)
    expect(sumLatest(overview, 'net.tx_bps')).toBeNull()
  })

  it('computes alert duration until now when unresolved', () => {
    const event = { firedAt: '2026-09-27T10:00:00Z', resolvedAt: null } as AlertEvent
    expect(alertDuration(event, Date.parse('2026-09-27T10:05:30Z'))).toBe('5分钟 30秒')
    expect(alertDuration({ ...event, resolvedAt: '2026-09-27T12:00:00Z' })).toBe('2小时')
  })
})
