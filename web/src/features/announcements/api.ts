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
import { api } from '@/lib/http-client'
import { requireServerSuccess } from '@/lib/server-error-message'

import type { AnnouncementDraft } from './lib/draft'
import type {
  AnnouncementHistoryItem,
  AnnouncementInbox,
  AnnouncementPage,
  AnnouncementReceipt,
} from './types'

type Result<T> = { success: boolean; message: string; data: T }

export const announcementInboxKey = ['announcements', 'inbox'] as const
export const announcementHistoryKey = ['announcements', 'history'] as const
const adminPath = '/api/admin/announcements'

export function announcementSession(session: string | undefined): {
  dashboardSessionID: string
} {
  // A queued request with no session must not pick up a different account
  // that signs in before Axios dispatches it.
  return { dashboardSessionID: session ?? '' }
}

export async function getAnnouncementInbox(
  before: number,
  signal: AbortSignal,
  session: string | undefined
): Promise<AnnouncementInbox> {
  const response = await api.get<Result<AnnouncementInbox>>(
    '/api/announcements',
    {
      signal,
      ...announcementSession(session),
      params: { before },
    }
  )
  return requireServerSuccess(response.data).data
}

export async function markAnnouncementRead(
  id: number,
  session: string | undefined
): Promise<void> {
  const response = await api.put<Result<null>>(
    `/api/announcements/${id}/read`,
    undefined,
    announcementSession(session)
  )
  requireServerSuccess(response.data)
}

export async function previewAnnouncement(
  draft: AnnouncementDraft,
  session: string | undefined
): Promise<{ count: number }> {
  const response = await api.post<Result<{ count: number }>>(
    `${adminPath}/preview`,
    draft,
    announcementSession(session)
  )
  return requireServerSuccess(response.data).data
}

export async function publishAnnouncement(
  draft: AnnouncementDraft & { request_key: string; expected_count: number },
  session: string | undefined
): Promise<{ id: number; audience_count: number }> {
  const response = await api.post<
    Result<{ id: number; audience_count: number }>
  >(adminPath, draft, announcementSession(session))
  return requireServerSuccess(response.data).data
}

export async function getAnnouncementHistory(
  before: number,
  signal: AbortSignal,
  session: string | undefined
): Promise<AnnouncementPage<AnnouncementHistoryItem>> {
  const response = await api.get<
    Result<AnnouncementPage<AnnouncementHistoryItem>>
  >(adminPath, {
    signal,
    ...announcementSession(session),
    params: { before },
  })
  return requireServerSuccess(response.data).data
}

export async function getAnnouncementRecipients(
  id: number,
  state: string,
  before: number,
  signal: AbortSignal,
  session: string | undefined
): Promise<AnnouncementPage<AnnouncementReceipt>> {
  const response = await api.get<Result<AnnouncementPage<AnnouncementReceipt>>>(
    `${adminPath}/${id}/recipients`,
    {
      signal,
      ...announcementSession(session),
      params: { before, state },
    }
  )
  return requireServerSuccess(response.data).data
}

export async function retryAnnouncement(
  id: number,
  session: string | undefined
): Promise<{ queued: number }> {
  const response = await api.post<Result<{ queued: number }>>(
    `${adminPath}/${id}/retry`,
    undefined,
    announcementSession(session)
  )
  return requireServerSuccess(response.data).data
}
