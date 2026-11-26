import type { ChatSession } from '@/types/aiChat'

const GROUP_ORDER = ['今天', '昨天', '7 天内', '30 天内', '更早'] as const

export type SessionGroup = (typeof GROUP_ORDER)[number]

function startOfDay(date: Date): number {
  return new Date(date.getFullYear(), date.getMonth(), date.getDate()).getTime()
}

/** 按更新时间把对话分成今天、昨天、7 天内、30 天内和更早 */
export function sessionGroup(updatedAt: string, now = new Date()): SessionGroup {
  const time = new Date(updatedAt).getTime()
  if (Number.isNaN(time)) return '更早'
  const days = Math.round((startOfDay(now) - startOfDay(new Date(time))) / 86_400_000)
  if (days <= 0) return '今天'
  if (days === 1) return '昨天'
  if (days < 7) return '7 天内'
  if (days < 30) return '30 天内'
  return '更早'
}

export function groupSessions(sessions: ChatSession[], now = new Date()): Array<{ label: SessionGroup; items: ChatSession[] }> {
  const buckets = new Map<SessionGroup, ChatSession[]>()
  for (const session of sessions) {
    const label = sessionGroup(session.updatedAt, now)
    const list = buckets.get(label)
    if (list) list.push(session)
    else buckets.set(label, [session])
  }
  return GROUP_ORDER.flatMap((label) => {
    const items = buckets.get(label)
    return items?.length ? [{ label, items }] : []
  })
}
