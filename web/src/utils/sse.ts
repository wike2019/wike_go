import { notifyUnauthorized } from './request'
import { assertSession, sessionSignal, sessionVersion } from './session'
import { getToken } from './token'

/**
 * 以 POST 发起 SSE 请求，按到达顺序回调 events 中列出的事件；参数错误等非 SSE 响应按错误抛出。
 * signal 之外还会在登录会话变化或超过 timeout 时中止
 */
export async function postEventStream<T extends { type: string }>(
  path: string,
  body: unknown,
  onEvent: (event: T) => void,
  signal: AbortSignal,
  events: ReadonlySet<string>,
  timeout: number,
): Promise<void> {
  const version = sessionVersion()
  const res = await fetch(`${import.meta.env.VITE_API_BASE}${path}`, {
    method: 'POST',
    headers: {
      'Content-Type': 'application/json',
      Authorization: `Bearer ${getToken()}`,
    },
    body: JSON.stringify(body),
    signal: AbortSignal.any([signal, sessionSignal(), AbortSignal.timeout(timeout)]),
  })
  assertSession(version)
  if (res.status === 401) {
    const msg = await errorMessage(res)
    notifyUnauthorized(msg)
    throw new Error(msg)
  }
  const type = res.headers.get('content-type') ?? ''
  if (!res.ok || !type.includes('text/event-stream')) {
    throw new Error(await errorMessage(res))
  }
  if (!res.body) throw new Error('当前浏览器不支持流式读取')

  const reader = res.body.getReader()
  const decoder = new TextDecoder()
  let pending = ''
  while (true) {
    const { done, value } = await reader.read()
    if (done) break
    assertSession(version)
    pending += decoder.decode(value, { stream: true })
    const blocks = pending.split('\n\n')
    pending = blocks.pop() ?? ''
    for (const block of blocks) {
      const event = parseSSE<T>(block, events)
      if (event) onEvent(event)
    }
  }
}

async function errorMessage(res: Response): Promise<string> {
  try {
    const data = (await res.json()) as { msg?: string; message?: string }
    return data.msg || data.message || '请求失败'
  } catch {
    return res.status ? `请求失败（${res.status}）` : '请求失败'
  }
}

function parseSSE<T extends { type: string }>(block: string, events: ReadonlySet<string>): T | undefined {
  let event = ''
  const data: string[] = []
  for (const line of block.split('\n')) {
    if (line.startsWith(':')) continue
    if (line.startsWith('event:')) event = line.slice(6).trim()
    else if (line.startsWith('data:')) data.push(line.slice(5).trim())
  }
  if (!data.length || !events.has(event)) return
  const payload = JSON.parse(data.join('\n')) as Omit<T, 'type'>
  return { type: event, ...payload } as T
}
