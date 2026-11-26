import type { PageResult } from '@/types/api'
import type {
  AlertEvent,
  AlertEventQuery,
  AlertRule,
  AlertRuleForm,
  MetricDef,
  MonitorOverview,
  SeriesQuery,
  SeriesResponse,
} from '@/types/monitor'
import { request } from '@/utils/request'

export function getMonitorOverview(): Promise<MonitorOverview> {
  return request<MonitorOverview>({ url: '/monitor/overview', method: 'get' })
}

export function getMonitorMetrics(): Promise<MetricDef[]> {
  return request<MetricDef[]>({ url: '/monitor/metrics', method: 'get' })
}

export function getMonitorSeries(params: SeriesQuery): Promise<SeriesResponse> {
  return request<SeriesResponse>({ url: '/monitor/series', method: 'get', params })
}

export function getAlertRules(): Promise<AlertRule[]> {
  return request<AlertRule[]>({ url: '/monitor/alert-rules', method: 'get' })
}

export function createAlertRule(data: AlertRuleForm): Promise<AlertRule> {
  return request<AlertRule>({ url: '/monitor/alert-rules', method: 'post', data })
}

export function updateAlertRule(id: number, data: AlertRuleForm): Promise<AlertRule> {
  return request<AlertRule>({ url: `/monitor/alert-rules/${id}`, method: 'put', data })
}

export function deleteAlertRule(id: number): Promise<void> {
  return request({ url: `/monitor/alert-rules/${id}`, method: 'delete' })
}

export function testAlertRule(id: number): Promise<void> {
  return request({ url: `/monitor/alert-rules/${id}/test`, method: 'post' })
}

export function getAlertEventPage(params: AlertEventQuery): Promise<PageResult<AlertEvent>> {
  return request<PageResult<AlertEvent>>({ url: '/monitor/alert-events', method: 'get', params })
}

export function ackAlertEvent(id: number): Promise<void> {
  return request({ url: `/monitor/alert-events/${id}/ack`, method: 'put' })
}
