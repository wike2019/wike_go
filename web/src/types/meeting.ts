/** 与后端 server/meeting.RoomInfo 保持一致 */
export interface MeetingRoom {
  /** 9位数字会议号 */
  id: string
  name: string
  hostId: number
  hostName: string
  createdAt: string
  count: number
  capacity: number
}

export interface MeetingTicket {
  ticket: string
  iceServers: RTCIceServer[]
}

/** 参会者的音视频状态，streamId/screenStreamId 用于区分收到的摄像头流和屏幕共享流 */
export interface MediaState {
  audio: boolean
  video: boolean
  screen: boolean
  streamId: string
  screenStreamId: string
}

export interface MeetingPeer {
  id: string
  userId: number
  name: string
  isHost: boolean
  joinedAt: string
  state: MediaState
}

export interface ChatMessage {
  id: number
  from: string
  name: string
  text: string
  time: string
  self: boolean
}

export type SignalPayload = { description: RTCSessionDescriptionInit } | { candidate: RTCIceCandidateInit }

/** 信令服务下发的消息 */
export type ServerMessage =
  | { type: 'welcome'; data: { self: MeetingPeer; room: MeetingRoom; peers: MeetingPeer[] } }
  | { type: 'join'; data: MeetingPeer }
  | { type: 'leave'; from: string }
  | { type: 'signal'; from: string; data: SignalPayload }
  | { type: 'state'; from: string; data: MediaState }
  | { type: 'chat'; from: string; data: { name: string; text: string; time: string } }
  | { type: 'screen-denied' | 'error' | 'rejected' | 'kicked' | 'ended'; data: { msg: string } }

export const MEETING_CAPACITY = 10

/** 会议号按 3-3-3 分组展示 */
export function formatRoomId(id: string) {
  return id.replace(/(\d{3})(?=\d)/g, '$1 ')
}
