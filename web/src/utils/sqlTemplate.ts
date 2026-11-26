import type { SqlColumn, SqlParam } from '@/types/sqlTemplate'

const placeholderPattern = /\{\{\s*([A-Za-z][A-Za-z0-9_]{0,63})\s*\}\}/g

/** 按首次出现的顺序提取 SQL 中 {{name}} 占位符的参数名（去重） */
export function extractPlaceholders(sql: string): string[] {
  const names = new Set<string>()
  for (const match of sql.matchAll(placeholderPattern)) names.add(match[1]!)
  return [...names]
}

/**
 * 让参数配置与占位符保持一致：新占位符追加默认配置，已删除的占位符移除对应配置，
 * 仍存在的参数保留已填写的配置；sort 按占位符在 SQL 中首次出现的顺序
 */
/**
 * 按识别出的字段重建列名配置：顺序与查询结果一致，已填写的列名（字段名忽略大小写）保留，
 * 新字段默认使用字段名；结果中已不存在的字段被移除
 */
export function mergeColumns(columns: SqlColumn[], fields: string[]): SqlColumn[] {
  const titles = new Map(columns.map((c) => [c.field.trim().toLowerCase(), c.title.trim()]))
  return fields.map((field) => ({ field, title: titles.get(field.toLowerCase()) || field }))
}

export function syncParams(params: SqlParam[], names: string[]): SqlParam[] {
  const existing = new Map(params.map((p) => [p.name, p]))
  return names.map((name, i) => ({ ...(existing.get(name) ?? { name, label: name, type: 'string' }), sort: i + 1 }))
}
