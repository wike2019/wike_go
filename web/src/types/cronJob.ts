/** 定时任务的一次执行记录，createdAt 为开始时间，duration 单位毫秒 */
export interface CronJobLog {
  id: number
  createdAt: string
  jobId: number
  jobName: string
  /** 是否为手动触发 */
  manual: boolean
  success: boolean
  error: string
  /** 脚本的标准输出和标准错误，或 Webhook 的响应状态行和响应体，超过 64KB 会被截断；函数任务为空 */
  output: string
  duration: number
}

/** func 为代码中注册的函数任务；script、webhook 为页面上创建的脚本任务和 Webhook 任务 */
export type CronJobType = 'func' | 'script' | 'webhook'

/** 页面上可创建的任务类型 */
export type CustomJobType = Exclude<CronJobType, 'func'>

/** 脚本任务可选的解释器，需与后端 kernel.ScriptInterpreters 保持一致 */
export const SCRIPT_INTERPRETERS = ['bash', 'sh', 'python3', 'node'] as const

/** Webhook 任务可选的请求方法，需与后端 kernel.WebhookMethods 保持一致 */
export const WEBHOOK_METHODS = ['GET', 'POST', 'PUT', 'PATCH', 'DELETE'] as const

/**
 * 定时任务。函数任务只能编辑表达式、说明和启用状态；
 * 脚本和 Webhook 任务还可编辑任务名、执行内容和超时时间，也可删除（仅超级管理员），类型创建后不可修改
 */
export interface CronJob {
  id: number
  name: string
  type: CronJobType
  remark: string
  /** 函数任务注册的执行函数全名 */
  func: string
  interpreter: string
  script: string
  method: string
  url: string
  /** 每行一个，格式为 Name: Value */
  headers: string
  body: string
  /** 脚本或 Webhook 的超时时间，单位秒 */
  timeout: number
  cron: string
  enabled: boolean
  /** 停用或表达式永不触发时为 null */
  nextRunAt: string | null
  lastRun: CronJobLog | null
}

export interface CronJobForm {
  cron: string
  remark: string
}

/** 只提交与 type 对应的字段，其余字段后端会清空 */
export interface CustomJobForm extends CronJobForm {
  /** 仅新增时生效 */
  type: CustomJobType
  name: string
  /** 仅新增时生效，编辑时通过列表上的开关修改 */
  enabled: boolean
  interpreter: string
  script: string
  method: string
  url: string
  headers: string
  body: string
  timeout: number
}

export interface CronJobQuery {
  name?: string
  type?: CronJobType
  enabled?: boolean
  page: number
  count: number
}

export interface CronJobLogQuery {
  success?: boolean
  /** 格式 YYYY-MM-DD HH:mm:ss */
  startTime?: string
  endTime?: string
  page: number
  count: number
}

/** 去掉包路径，只保留函数名，如 (*CronJobController).cleanExpiredLogs */
export function shortFuncName(func: string) {
  return func.slice(func.lastIndexOf('/') + 1).replace(/^[^.]+\./, '').replace(/-fm$/, '')
}
