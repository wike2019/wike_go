export type SqlParamType = 'string' | 'number' | 'date' | 'datetime' | 'select' | 'list'

/** SQL 中 {{name}} 占位符对应的参数配置 */
export interface SqlParam {
  name: string
  label: string
  type: SqlParamType
  /** 仅 type 为 select 时有效，下拉选项取该字典启用的字典项 */
  dictType?: string
  sort: number
}

/** 导出时把查询结果中的字段（忽略大小写）显示为 title */
export interface SqlColumn {
  field: string
  title: string
}

export interface SqlTemplate {
  id: number
  name: string
  sql: string
  params: SqlParam[]
  /** 未配置的字段沿用查询结果中的字段名 */
  columns: SqlColumn[]
  remark: string
  createdBy: number
  updatedAt: string
}

export type SqlTemplateForm = Pick<SqlTemplate, 'name' | 'sql' | 'params' | 'columns' | 'remark'> & { id?: number }

/** list 类型为数组，其余为字符串或数字 */
export type SqlParamValue = string | number | string[]

export interface SqlPreview {
  columns: string[]
  rows: unknown[][]
}

export const sqlParamTypeOptions: { value: SqlParamType; label: string }[] = [
  { value: 'string', label: '文本' },
  { value: 'number', label: '数字' },
  { value: 'date', label: '日期' },
  { value: 'datetime', label: '日期时间' },
  { value: 'select', label: '字典下拉' },
  { value: 'list', label: '多个值' },
]

export function createEmptySqlTemplateForm(): SqlTemplateForm {
  return { name: '', sql: '', params: [], columns: [], remark: '' }
}
