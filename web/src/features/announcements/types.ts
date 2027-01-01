/*
Copyright (C) 2023-2026 QuantumNous

This program is free software: you can redistribute it and/or modify
it under the terms of the GNU Affero General Public License as
published by the Free Software Foundation, either version 3 of the
License, or (at your option) any later version.

This program is distributed in the hope that it will be useful,
but WITHOUT ANY WARRANTY; without even the implied warranty of
MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE. See the
GNU Affero General Public License for more details.

You should have received a copy of the GNU Affero General Public License
along with this program. If not, see <https://www.gnu.org/licenses/>.

For commercial licensing, please contact support@quantumnous.com
*/
export type AnnouncementKind =
  | 'manual'
  | 'model_listed'
  | 'model_delisted'
  | 'model_price'

export type AnnouncementPriceCard = {
  variant?: string
  rates?: Record<string, { unit: string; amount: string }>
  expression?: string
  multiplier?: string
  task?: boolean
  usage_units?: Record<string, string>
}

export type AnnouncementContent = {
  id: number
  kind: AnnouncementKind
  title?: string
  body?: string
  route_group?: string
  created_at: number
  changes?: {
    model: string
    before?: AnnouncementPriceCard[]
    after?: AnnouncementPriceCard[]
  }[]
}

export type InboxAnnouncement = AnnouncementContent & { read_at: number }

export type AnnouncementIdentity = {
  id: number
  username: string
  display_name: string
}
export type AnnouncementReceipt = {
  user_id: number
  member: AnnouncementIdentity | null
  state: string
  channel: string
  reason: string
  read: boolean
}

export type AnnouncementHistoryItem = AnnouncementContent & {
  audience: 'all' | 'members' | 'group'
  audience_count: number
  viewer_group?: string
  external: boolean
  expanded: boolean
  actor_id?: number
  actor?: AnnouncementIdentity | null
  delivery: Record<string, number>
  failure_reasons: Record<string, number>
  retryable: number
}

export type AnnouncementPage<T> = { items: T[]; next: number }
export type AnnouncementInbox = AnnouncementPage<InboxAnnouncement> & {
  unread: number
}
