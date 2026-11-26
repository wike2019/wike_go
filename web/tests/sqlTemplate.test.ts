import { beforeEach, expect, it, vi } from 'vitest'
import { ElMessage } from 'element-plus'
import type { SqlParam } from '@/types/sqlTemplate'
import { download } from '@/utils/request'
import { invalidateSession } from '@/utils/session'
import { setToken } from '@/utils/token'
import { extractPlaceholders, mergeColumns, syncParams } from '@/utils/sqlTemplate'

vi.mock('element-plus', () => ({ ElMessage: { error: vi.fn() } }))

// jsdom 的 Blob 没有 text()
Blob.prototype.text ??= function (this: Blob) {
  return new Promise<string>((resolve) => {
    const reader = new FileReader()
    reader.onload = () => resolve(reader.result as string)
    reader.readAsText(this)
  })
}

beforeEach(() => {
  vi.clearAllMocks()
  invalidateSession()
  setToken('token')
})

it('extracts unique placeholder names in order of first appearance', () => {
  expect(extractPlaceholders('SELECT * FROM t WHERE a >= {{ start }} AND b IN ({{ids}}) AND c < {{start}} AND {{1bad}}'))
    .toEqual(['start', 'ids'])
  expect(extractPlaceholders('SELECT 1')).toEqual([])
})

it('keeps configured params, appends new ones and drops removed ones', () => {
  const params: SqlParam[] = [
    { name: 'status', label: '状态', type: 'select', dictType: 'order_status', sort: 1 },
    { name: 'old', label: '旧参数', type: 'number', sort: 2 },
  ]
  expect(syncParams(params, ['start', 'status'])).toEqual([
    { name: 'start', label: 'start', type: 'string', sort: 1 },
    { name: 'status', label: '状态', type: 'select', dictType: 'order_status', sort: 2 },
  ])
})

it('rebuilds columns from detected fields, keeping edited titles', () => {
  const columns = [
    { field: 'NO', title: '单号' },
    { field: 'removed', title: '旧字段' },
    { field: 'amount', title: ' ' },
  ]
  expect(mergeColumns(columns, ['id', 'no', 'amount'])).toEqual([
    { field: 'id', title: 'id' },
    { field: 'no', title: '单号' },
    { field: 'amount', title: 'amount' },
  ])
})

it('downloads a file and decodes the RFC 5987 filename', async () => {
  const result = await download({
    url: '/export',
    adapter: async (config) => ({
      config,
      status: 200,
      statusText: 'OK',
      headers: { 'content-disposition': `attachment; filename="export.xlsx"; filename*=UTF-8''%E8%AE%A2%E5%8D%95_20260927.xlsx` },
      data: new Blob(['PK'], { type: 'application/vnd.openxmlformats-officedocument.spreadsheetml.sheet' }),
    }),
  })
  expect(result.filename).toBe('订单_20260927.xlsx')
  expect(result.blob.size).toBe(2)
})

it('rejects a download answered with a JSON error and shows its message', async () => {
  const pending = download({
    url: '/export',
    adapter: async (config) => ({
      config,
      status: 200,
      statusText: 'OK',
      headers: {},
      data: new Blob([JSON.stringify({ code: 400, msg: '参数错误: 请填写「开始日期」' })], { type: 'application/json' }),
    }),
  })
  await expect(pending).rejects.toThrow('请填写「开始日期」')
  expect(ElMessage.error).toHaveBeenCalledExactlyOnceWith('参数错误: 请填写「开始日期」')
})
