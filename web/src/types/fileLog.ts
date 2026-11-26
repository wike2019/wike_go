/** 日志文件，位于日志根目录下以日期命名的子目录中 */
export interface LogFile {
  name: string
  /** 字节 */
  size: number
  modTime: string
}

export interface LogContentQuery {
  /** 格式 YYYY-MM-DD */
  date: string
  file: string
  /** 从该字节偏移处向前读取，不传则从文件末尾读取 */
  end?: number
  lines?: number
}

/** 文件 [start, end) 区间内的完整行，start 大于 0 时表示还有更早的内容 */
export interface LogContent {
  lines: string[]
  start: number
  end: number
  size: number
}

export const LOG_PAGE_LINES = 500

export type LogLevel = 'debug' | 'info' | 'warn' | 'error'

export interface LogLine {
  raw: string
  text: string
  level?: LogLevel
  stacktrace?: string
}

const ERROR_LEVELS = ['error', 'dpanic', 'panic', 'fatal']

function toLevel(level: string): LogLevel | undefined {
  if (ERROR_LEVELS.includes(level)) return 'error'
  return (['debug', 'info', 'warn'] as const).find((l) => l === level)
}

/** 把 zap 输出的 JSON 行整理成「时间 级别 位置 消息 其余字段」，非 JSON 行原样展示 */
export function parseLogLine(raw: string): LogLine {
  let entry: unknown
  try {
    entry = JSON.parse(raw)
  } catch {
    return { raw, text: raw }
  }
  if (typeof entry !== 'object' || entry === null || !('msg' in entry)) return { raw, text: raw }

  const { ts, level, caller, msg, stacktrace, ...rest } = entry as Record<string, unknown>
  const lv = String(level ?? '').toLowerCase()
  const parts = [ts, lv.toUpperCase(), caller, msg].filter((v) => v !== undefined && v !== '').map(String)
  if (Object.keys(rest).length) parts.push(JSON.stringify(rest))
  return {
    raw,
    text: parts.join('  '),
    level: toLevel(lv),
    stacktrace: typeof stacktrace === 'string' ? stacktrace : undefined,
  }
}

export function formatSize(bytes: number) {
  if (bytes < 1024) return `${bytes} B`
  if (bytes < 1024 ** 2) return `${(bytes / 1024).toFixed(1)} KB`
  if (bytes < 1024 ** 3) return `${(bytes / 1024 ** 2).toFixed(1)} MB`
  return `${(bytes / 1024 ** 3).toFixed(2)} GB`
}

export function toDateKey(d: Date) {
  const pad = (n: number) => String(n).padStart(2, '0')
  return `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())}`
}
