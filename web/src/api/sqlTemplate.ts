import type { SqlParam, SqlParamValue, SqlPreview, SqlTemplate, SqlTemplateForm } from '@/types/sqlTemplate'
import { download, request, type DownloadResult } from '@/utils/request'

/** 查询可能较慢，预览和导出单独放宽超时，后端默认 5 分钟超时 */
const QUERY_TIMEOUT = 10 * 60 * 1000

export function getSqlTemplates(keyword?: string): Promise<SqlTemplate[]> {
  return request<SqlTemplate[]>({ url: '/sql-templates', method: 'get', params: { keyword } })
}

export function createSqlTemplate(data: SqlTemplateForm): Promise<void> {
  return request({ url: '/sql-templates', method: 'post', data })
}

export function updateSqlTemplate(id: number, data: SqlTemplateForm): Promise<void> {
  return request({ url: `/sql-templates/${id}`, method: 'put', data })
}

export function deleteSqlTemplate(id: number): Promise<void> {
  return request({ url: `/sql-templates/${id}`, method: 'delete' })
}

/** 识别 SQL 查询结果的字段名，参数按类型绑定占位值，不读取数据 */
export function detectSqlColumns(sql: string, params: SqlParam[]): Promise<string[]> {
  return request<string[]>({ url: '/sql-templates/columns', method: 'post', data: { sql, params }, timeout: QUERY_TIMEOUT })
}

export function previewSqlTemplate(id: number, params: Record<string, SqlParamValue>): Promise<SqlPreview> {
  return request<SqlPreview>({
    url: `/sql-templates/${id}/preview`,
    method: 'post',
    data: { params },
    timeout: QUERY_TIMEOUT,
  })
}

export function exportSqlTemplate(id: number, params: Record<string, SqlParamValue>): Promise<DownloadResult> {
  return download({ url: `/sql-templates/${id}/export`, method: 'post', data: { params }, timeout: QUERY_TIMEOUT })
}
