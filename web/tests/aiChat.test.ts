import { expect, it } from 'vitest'
import { groupSessions, sessionGroup } from '@/utils/aiChat'
import { renderMarkdown } from '@/utils/markdown'
import type { ChatSession } from '@/types/aiChat'

function session(id: number, updatedAt: string): ChatSession {
  return { id, title: `对话${id}`, createdAt: updatedAt, updatedAt }
}

it('groups chats by how recently they were updated', () => {
  const now = new Date(2026, 8, 27, 15, 0, 0)
  expect(sessionGroup('2026-09-27T01:00:00', now)).toBe('今天')
  expect(sessionGroup('2026-09-26T23:00:00', now)).toBe('昨天')
  expect(sessionGroup('2026-09-22T08:00:00', now)).toBe('7 天内')
  expect(sessionGroup('2026-09-01T08:00:00', now)).toBe('30 天内')
  expect(sessionGroup('2026-01-01T08:00:00', now)).toBe('更早')

  const groups = groupSessions(
    [
      session(1, '2026-09-27T10:00:00'),
      session(2, '2026-09-26T10:00:00'),
      session(3, '2026-09-27T08:00:00'),
    ],
    now,
  )
  expect(groups.map((group) => group.label)).toEqual(['今天', '昨天'])
  expect(groups[0].items.map((item) => item.id)).toEqual([1, 3])
})

it('renders chat markdown without executable html', () => {
  const html = renderMarkdown('<script>alert(1)</script>\n\n[点我](javascript:alert(1))\n\n```ts\nconst a = 1\n```\n\n**加粗**')
  expect(html).not.toContain('<script>')
  expect(html).not.toContain('href="javascript:')
  expect(html).toContain('const a = 1')
  expect(html).toContain('data-copy')
  expect(html).toContain('<strong>加粗</strong>')
})
