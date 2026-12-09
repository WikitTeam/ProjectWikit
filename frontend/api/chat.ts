import { wFetch } from '../util/fetch-util'
import { UserData } from './user'

export interface ChatMessage {
  id: number
  author: UserData
  body: string
  mentions: number[]
  created_at: string
}

export interface ChatRoomInfo {
  id: number
  title: string
  speak: boolean
  moderate: boolean
}

export interface ChatMessagesResponse {
  room: ChatRoomInfo
  me: { id: number; username: string } | null
  more: boolean
  last_mention: number
  messages: ChatMessage[]
}

export function fetchChatMessages(roomId: number, query: { before?: number; from?: number } = {}) {
  const params = new URLSearchParams()
  if (query.before) params.set('before', String(query.before))
  if (query.from) params.set('from', String(query.from))
  const qs = params.toString()
  return wFetch<ChatMessagesResponse>(`/pw-api/chat/${roomId}${qs ? `?${qs}` : ''}`)
}

export function sendChatMessage(roomId: number, body: string, page: string) {
  return wFetch(`/pw-api/chat/${roomId}`, { method: 'POST', sendJson: true, body: { body, page } })
}

export function deleteChatMessage(roomId: number, messageId: number) {
  return wFetch(`/pw-api/chat/${roomId}/${messageId}`, { method: 'DELETE' })
}

export function chatStreamUrl(roomId: number) {
  return `/pw-api/chat-stream?room=${roomId}`
}

const streams = new Map<number, { source: EventSource; listeners: Set<() => void> }>()

export function watchChatRoom(roomId: number, onChange: () => void): () => void {
  if (typeof EventSource === 'undefined') return () => {}
  let entry = streams.get(roomId)
  if (!entry) {
    const source = new EventSource(chatStreamUrl(roomId))
    const listeners = new Set<() => void>()
    source.addEventListener('chat', () => listeners.forEach(listener => listener()))
    entry = { source, listeners }
    streams.set(roomId, entry)
  }
  entry.listeners.add(onChange)
  return () => {
    const current = streams.get(roomId)
    if (!current) return
    current.listeners.delete(onChange)
    if (!current.listeners.size) {
      current.source.close()
      streams.delete(roomId)
    }
  }
}
