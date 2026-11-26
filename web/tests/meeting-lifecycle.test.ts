import { afterEach, beforeEach, expect, it, vi } from 'vitest'
import { flushPromises } from '@vue/test-utils'
import { useMeeting } from '@/composables/useMeeting'
import { getMeetingTicket } from '@/api/meeting'
import type { MeetingTicket } from '@/types/meeting'

vi.mock('@/api/meeting', () => ({ getMeetingTicket: vi.fn(), meetingSocketUrl: () => 'ws://localhost/test' }))
vi.mock('element-plus', () => ({ ElMessage: { error: vi.fn(), warning: vi.fn() } }))

function deferred<T>() {
  let resolve!: (value: T) => void, reject!: (error: unknown) => void
  const promise = new Promise<T>((yes, no) => { resolve = yes; reject = no })
  return { promise, resolve, reject }
}
class Track extends EventTarget {
  enabled = true
  contentHint = ''
  stop = vi.fn()
  constructor(public kind: string) { super() }
}
class Stream {
  id = String(Math.random())
  constructor(private tracks: Track[] = []) {}
  getTracks() { return [...this.tracks] }
  getAudioTracks() { return this.tracks.filter(t => t.kind === 'audio') }
  getVideoTracks() { return this.tracks.filter(t => t.kind === 'video') }
  addTrack(t: Track) { this.tracks.push(t) }
  removeTrack(t: Track) { this.tracks = this.tracks.filter(other => other !== t) }
}
class Socket {
  static OPEN = 1
  static instances: Socket[] = []
  readyState = 1
  onmessage?: (event: { data: string }) => void
  onclose?: () => void
  send = vi.fn()
  close = vi.fn(() => { this.readyState = 3; this.onclose?.() })
  constructor() { Socket.instances.push(this) }
}
const ticket: MeetingTicket = { ticket: 'test', iceServers: [] }
const userMedia = vi.fn(), displayMedia = vi.fn()
const meetings: ReturnType<typeof useMeeting>[] = []
function createMeeting() { const m = useMeeting(); meetings.push(m); return m }

beforeEach(() => {
  vi.resetAllMocks()
  Socket.instances = []
  vi.stubGlobal('MediaStream', Stream)
  vi.stubGlobal('WebSocket', Socket)
  vi.stubGlobal('navigator', { mediaDevices: { getUserMedia: userMedia, getDisplayMedia: displayMedia } })
  vi.mocked(getMeetingTicket).mockResolvedValue(ticket)
})
afterEach(() => {
  meetings.splice(0).forEach(m => m.close())
  vi.useRealTimers()
  vi.unstubAllGlobals()
})

it('stops late device permissions and never connects after leaving during join', async () => {
  const permission = deferred<Stream>()
  userMedia.mockReturnValue(permission.promise)
  const m = createMeeting()
  const joining = m.join('123456789', { audio: true, video: true })
  m.close()
  const track = new Track('audio')
  permission.resolve(new Stream([track]))
  await joining
  expect(track.stop).toHaveBeenCalledOnce()
  expect(m.local.audio).toBe(false)
  expect(m.status.value).toBe('closed')
  expect(userMedia).toHaveBeenCalledTimes(1)
  expect(getMeetingTicket).not.toHaveBeenCalled()
  expect(Socket.instances).toHaveLength(0)
})

it('cancels outstanding tickets and rejects late results after closing', async () => {
  const pending = deferred<MeetingTicket>()
  vi.mocked(getMeetingTicket).mockReturnValue(pending.promise)
  const m = createMeeting()
  const joining = m.join('123456789', { audio: false, video: false })
  m.close()
  expect(vi.mocked(getMeetingTicket).mock.calls[0][1]?.aborted).toBe(true)
  pending.resolve(ticket)
  await joining
  expect(Socket.instances).toHaveLength(0)
})

it.each(['camera', 'screen'] as const)('deduplicates %s requests and stops tracks received after close', async kind => {
  const permission = deferred<Stream>()
  userMedia.mockReturnValue(permission.promise)
  displayMedia.mockReturnValue(permission.promise)
  const m = createMeeting()
  await m.join('123456789', { audio: false, video: false })
  const toggle = kind === 'camera' ? m.toggleCamera : m.toggleScreen
  toggle(); toggle()
  expect(kind === 'camera' ? userMedia : displayMedia).toHaveBeenCalledOnce()
  m.close()
  const track = new Track('video')
  permission.resolve(new Stream([track]))
  await flushPromises()
  expect(track.stop).toHaveBeenCalledOnce()
  expect(m.local.video).toBe(false)
  expect(m.local.screen).toBe(false)
})

it('does not let a previous join attach devices to a new meeting', async () => {
  const permission = deferred<Stream>()
  userMedia.mockReturnValue(permission.promise)
  const m = createMeeting()
  const first = m.join('111111111', { audio: true, video: false })
  m.close()
  await m.join('222222222', { audio: false, video: false })
  const track = new Track('audio')
  permission.resolve(new Stream([track]))
  await first
  expect(track.stop).toHaveBeenCalledOnce()
  expect(m.local.audio).toBe(false)
  expect(Socket.instances).toHaveLength(1)
  expect(getMeetingTicket).toHaveBeenCalledTimes(1)
  expect(vi.mocked(getMeetingTicket).mock.calls[0][0]).toBe('222222222')
})

it('does not restart reconnection when an outstanding retry rejects after leaving', async () => {
  vi.useFakeTimers()
  const pending = deferred<MeetingTicket>()
  vi.mocked(getMeetingTicket).mockResolvedValueOnce(ticket).mockReturnValueOnce(pending.promise)
  const m = createMeeting()
  await m.join('123456789', { audio: false, video: false })
  Socket.instances[0].onclose?.()
  await vi.advanceTimersByTimeAsync(1000)
  expect(getMeetingTicket).toHaveBeenCalledTimes(2)
  m.close()
  pending.reject(new Error('offline'))
  await vi.advanceTimersByTimeAsync(30_000)
  expect(m.status.value).toBe('closed')
  expect(getMeetingTicket).toHaveBeenCalledTimes(2)
  expect(vi.getTimerCount()).toBe(0)
})
