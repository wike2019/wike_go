import type { MeetingRoom, MeetingTicket } from '@/types/meeting'
import { request } from '@/utils/request'
import { sessionSignal } from '@/utils/session'

export function getMeetingRooms(): Promise<MeetingRoom[]> {
  return request<MeetingRoom[]>({ url: '/meeting/rooms', method: 'get' })
}

export function createMeetingRoom(name: string): Promise<MeetingRoom> {
  return request<MeetingRoom>({ url: '/meeting/rooms', method: 'post', data: { name } })
}

export function getMeetingRoom(id: string): Promise<MeetingRoom> {
  return request<MeetingRoom>({ url: `/meeting/rooms/${id}`, method: 'get' })
}

export function endMeetingRoom(id: string): Promise<void> {
  return request({ url: `/meeting/rooms/${id}`, method: 'delete' })
}

export function getMeetingTicket(id: string, signal?: AbortSignal): Promise<MeetingTicket> {
  return request<MeetingTicket>({ url: `/meeting/rooms/${id}/ticket`, method: 'post', signal: signal && AbortSignal.any([signal, sessionSignal()]) })
}

/** 信令地址与 API 同源，VITE_API_BASE 可以是相对路径或完整地址 */
export function meetingSocketUrl(ticket: string): string {
  const url = new URL(`${import.meta.env.VITE_API_BASE}/meeting/ws`, window.location.href)
  url.protocol = url.protocol === 'https:' ? 'wss:' : 'ws:'
  url.searchParams.set('ticket', ticket)
  return url.toString()
}
