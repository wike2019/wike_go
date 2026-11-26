import type { PageResult } from '@/types/api'
import type { CronJob, CronJobForm, CronJobLog, CronJobLogQuery, CronJobQuery, CustomJobForm } from '@/types/cronJob'
import { request } from '@/utils/request'

export function getCronJobPage(params: CronJobQuery): Promise<PageResult<CronJob>> {
  return request<PageResult<CronJob>>({ url: '/cron-jobs', method: 'get', params })
}

export function createCustomJob(data: CustomJobForm): Promise<void> {
  return request({ url: '/cron-jobs', method: 'post', data })
}

export function updateCronJob(id: number, data: CronJobForm): Promise<void> {
  return request({ url: `/cron-jobs/${id}`, method: 'put', data })
}

export function updateCustomJob(id: number, data: CustomJobForm): Promise<void> {
  return request({ url: `/cron-jobs/${id}/script`, method: 'put', data })
}

export function deleteCustomJob(id: number): Promise<void> {
  return request({ url: `/cron-jobs/${id}`, method: 'delete' })
}

export function saveCronJobEnabled(id: number, enabled: boolean): Promise<void> {
  return request({ url: `/cron-jobs/${id}/enabled`, method: 'put', data: { enabled } })
}

export function triggerCronJob(id: number): Promise<void> {
  return request({ url: `/cron-jobs/${id}/trigger`, method: 'post' })
}

export function getCronJobLogPage(id: number, params: CronJobLogQuery): Promise<PageResult<CronJobLog>> {
  return request<PageResult<CronJobLog>>({ url: `/cron-jobs/${id}/logs`, method: 'get', params })
}
