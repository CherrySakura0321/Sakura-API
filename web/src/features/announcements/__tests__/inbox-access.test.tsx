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
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { act, renderHook, waitFor } from '@testing-library/react'
import type { ReactNode } from 'react'
import { afterEach, expect, it, vi } from 'vitest'

import { api } from '@/lib/http-client'
import { useAuthStore } from '@/stores/auth-store'

import { useAnnouncementInbox } from '../hooks/use-announcement-inbox'

function setMember(id: number) {
  const auth = useAuthStore.getState().auth
  useAuthStore.setState({
    auth: {
      ...auth,
      user: { id, username: `member-${id}`, role: 1 },
      session: {
        sid: `session-${id}`,
        current: true,
        login_method: 'password',
        ip: '',
        user_agent: '',
        created_at: 1,
        last_active_at: 1,
        expires_at: 2,
      },
    },
  })
}

afterEach(() => useAuthStore.getState().auth.reset())

it('does not show another member’s announcement or unread count during an account switch', async () => {
  setMember(1)
  const empty = {
    data: { success: true, data: { items: [], unread: 0, next: 0 } },
  }
  let finish!: (response: typeof empty) => void
  const next = new Promise<typeof empty>((resolve) => {
    finish = resolve
  })
  const get = vi
    .spyOn(api, 'get')
    .mockResolvedValueOnce({
      data: {
        success: true,
        data: {
          items: [
            {
              id: 1,
              title: 'Private announcement for member 1',
              kind: 'manual',
              read_at: 0,
              created_at: 1,
            },
          ],
          unread: 1,
          next: 0,
        },
      },
    })
    .mockReturnValueOnce(next)
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false, gcTime: 0 } },
  })
  const { result } = renderHook(() => useAnnouncementInbox(), {
    wrapper: ({ children }: { children: ReactNode }) => (
      <QueryClientProvider client={client}>{children}</QueryClientProvider>
    ),
  })
  await waitFor(() => expect(result.current.data?.unread).toBe(1))
  act(() => setMember(2))
  expect(result.current.data).toBeUndefined()
  finish(empty)
  await waitFor(() => expect(result.current.data?.unread).toBe(0))
  expect(result.current.data?.items).toEqual([])
  expect(get).toHaveBeenLastCalledWith(
    '/api/announcements',
    expect.objectContaining({
      dashboardSessionID: 'session-2',
    })
  )
})
