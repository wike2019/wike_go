import type { PageResult } from '@/types/api'
import type {
  ActInput,
  AssistMessage,
  AssistStreamEvent,
  CatalogItem,
  Definition,
  DefinitionForm,
  FormSchema,
  Instance,
  InstanceDetail,
  Problem,
  RoleOption,
  StartInfo,
  TaskRow,
  UserOption,
  WfGraph,
  WfVersion,
} from '@/types/workflow'
import { request } from '@/utils/request'
import { postEventStream } from '@/utils/sse'

export interface WfListQuery {
  page: number
  count: number
  status?: string
  keyword?: string
  definitionId?: number
}

export function getDefinitions(params: { keyword?: string; category?: string } = {}): Promise<Definition[]> {
  return request<Definition[]>({ url: '/workflow/definitions', method: 'get', params })
}

export function getDefinition(id: number): Promise<Definition> {
  return request<Definition>({ url: `/workflow/definitions/${id}`, method: 'get' })
}

export function createDefinition(data: DefinitionForm): Promise<{ id: number }> {
  return request({ url: '/workflow/definitions', method: 'post', data })
}

export function updateDefinition(id: number, data: DefinitionForm): Promise<{ id: number; dirty: boolean; updatedAt: string }> {
  return request({ url: `/workflow/definitions/${id}`, method: 'put', data })
}

export function deleteDefinition(id: number): Promise<void> {
  return request({ url: `/workflow/definitions/${id}`, method: 'delete' })
}

/** 返回全部问题，空数组表示通过 */
export function validateDefinition(data: Pick<DefinitionForm, 'graph' | 'form'>): Promise<Problem[]> {
  return request<Problem[]>({ url: '/workflow/definitions/validate', method: 'post', data })
}

const ASSIST_EVENTS = new Set<string>(['delta', 'attempt', 'result', 'error'])

/** 按对话修改设计器中当前的流程图和表单，方案以 result 事件返回，不保存 */
export function streamWorkflowAssist(
  body: { name: string; messages: AssistMessage[]; graph: WfGraph; form: FormSchema },
  onEvent: (event: AssistStreamEvent) => void,
  signal: AbortSignal,
): Promise<void> {
  return postEventStream('/workflow/definitions/assistant', body, onEvent, signal, ASSIST_EVENTS, 6 * 60 * 1000)
}

export function publishDefinition(id: number, remark: string): Promise<WfVersion> {
  return request<WfVersion>({ url: `/workflow/definitions/${id}/publish`, method: 'post', data: { remark } })
}

export function setDefinitionEnabled(id: number, enabled: boolean): Promise<void> {
  return request({ url: `/workflow/definitions/${id}/enabled`, method: 'put', data: { enabled } })
}

export function copyDefinition(id: number): Promise<{ id: number; name: string }> {
  return request({ url: `/workflow/definitions/${id}/copy`, method: 'post' })
}

export function getVersions(id: number): Promise<WfVersion[]> {
  return request<WfVersion[]>({ url: `/workflow/definitions/${id}/versions`, method: 'get' })
}

export function getVersion(versionId: number): Promise<WfVersion & Pick<Definition, 'graph' | 'form'>> {
  return request({ url: `/workflow/definitions/versions/${versionId}`, method: 'get' })
}

export function getRoleOptions(): Promise<RoleOption[]> {
  return request<RoleOption[]>({ url: '/workflow/definitions/options/roles', method: 'get' })
}

export function getCatalog(): Promise<CatalogItem[]> {
  return request<CatalogItem[]>({ url: '/workflow/catalog', method: 'get' })
}

export function getStartInfo(id: number): Promise<StartInfo> {
  return request<StartInfo>({ url: `/workflow/catalog/${id}`, method: 'get' })
}

export function startInstance(data: {
  definitionId: number
  form: Record<string, unknown>
  assignees?: Record<string, number[]>
  deptId?: number
}): Promise<{ id: number; title: string }> {
  return request({ url: '/workflow/instances', method: 'post', data })
}

export function getMyInstances(params: WfListQuery): Promise<PageResult<Instance>> {
  return request<PageResult<Instance>>({ url: '/workflow/instances/mine', method: 'get', params })
}

export function getInstance(id: number): Promise<InstanceDetail> {
  return request<InstanceDetail>({ url: `/workflow/instances/${id}`, method: 'get' })
}

export function withdrawInstance(id: number, comment = ''): Promise<void> {
  return request({ url: `/workflow/instances/${id}/withdraw`, method: 'post', data: { comment } })
}

export function cancelInstance(id: number, comment = ''): Promise<void> {
  return request({ url: `/workflow/instances/${id}/cancel`, method: 'post', data: { comment } })
}

export function resubmitInstance(
  id: number,
  data: { form: Record<string, unknown>; assignees?: Record<string, number[]>; comment?: string },
): Promise<void> {
  return request({ url: `/workflow/instances/${id}/resubmit`, method: 'post', data })
}

export function getTodoTasks(params: WfListQuery): Promise<PageResult<TaskRow>> {
  return request<PageResult<TaskRow>>({ url: '/workflow/tasks/todo', method: 'get', params })
}

export function getDoneTasks(params: WfListQuery): Promise<PageResult<TaskRow>> {
  return request<PageResult<TaskRow>>({ url: '/workflow/tasks/done', method: 'get', params })
}

export function getTodoCount(): Promise<{ count: number }> {
  return request({ url: '/workflow/tasks/count', method: 'get' })
}

export function actTask(id: number, data: ActInput): Promise<void> {
  return request({ url: `/workflow/tasks/${id}/action`, method: 'post', data })
}

export function batchApprove(taskIds: number[], comment: string): Promise<{ taskId: number; ok: boolean; msg?: string }[]> {
  return request({ url: '/workflow/tasks/batch-approve', method: 'post', data: { taskIds, comment }, timeout: 60000 })
}

export function getUserOptions(keyword = ''): Promise<UserOption[]> {
  return request<UserOption[]>({ url: '/workflow/options/users', method: 'get', params: { keyword } })
}

export function getMonitorInstances(params: WfListQuery): Promise<PageResult<Instance>> {
  return request<PageResult<Instance>>({ url: '/workflow/monitor/instances', method: 'get', params })
}

export function getMonitorInstance(id: number): Promise<InstanceDetail> {
  return request<InstanceDetail>({ url: `/workflow/monitor/instances/${id}`, method: 'get' })
}

export function forceCancelInstance(id: number, comment = ''): Promise<void> {
  return request({ url: `/workflow/monitor/instances/${id}/cancel`, method: 'post', data: { comment } })
}

export function retryInstance(id: number): Promise<void> {
  return request({ url: `/workflow/monitor/instances/${id}/retry`, method: 'post' })
}
