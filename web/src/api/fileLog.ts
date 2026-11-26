import type { LogContent, LogContentQuery, LogFile } from '@/types/fileLog'
import { request } from '@/utils/request'

/** 按日期倒序返回有日志的日期 */
export function getLogDates(): Promise<string[]> {
  return request<string[]>({ url: '/file-logs/dates', method: 'get' })
}

export function getLogFiles(date: string): Promise<LogFile[]> {
  return request<LogFile[]>({ url: '/file-logs/files', method: 'get', params: { date } })
}

export function getLogContent(params: LogContentQuery): Promise<LogContent> {
  return request<LogContent>({ url: '/file-logs/content', method: 'get', params })
}
