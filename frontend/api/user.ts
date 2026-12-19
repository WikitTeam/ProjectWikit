import { wFetch } from '../util/fetch-util'

export interface UserData {
  type: 'system' | 'anonymous' | 'bot' | 'normal' | 'wikidot' | 'deleted'
  id?: number
  avatar?: string
  name: string
  username: string
  urlName?: string
  showAvatar: boolean
  editor?: boolean
  staff?: boolean
  admin?: boolean
  roles?: string
}

export function fetchAllUsers(): Promise<UserData[]> {
  return wFetch<UserData[]>('/pw-api/users')
}

export function lookupUser(username: string): Promise<UserData> {
  return wFetch<UserData>(`/pw-api/users/lookup?username=${encodeURIComponent(username)}`)
}

export interface AdminSusUser {
  user: {
    id: number
    name: string
  }
  ip: string
}

export function fetchAdminSusUsers(): Promise<AdminSusUser[]> {
  return wFetch<AdminSusUser[]>('/pw-api/admin/sus')
}
