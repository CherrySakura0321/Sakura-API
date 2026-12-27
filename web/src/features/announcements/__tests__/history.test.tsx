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
import { render, screen } from '@testing-library/react'
import { expect, it, vi } from 'vitest'

import { api } from '@/lib/http-client'

import { AnnouncementHistory } from '../components/announcement-history'
import type { AnnouncementHistoryItem } from '../types'

it('shows known skip reasons and keeps old unknown reasons and send counts distinct', async () => {
  const item: AnnouncementHistoryItem = {
    id: 1,
    kind: 'manual',
    title: 'Planned work',
    audience: 'members',
    external: true,
    expanded: true,
    actor_id: 4,
    audience_count: 4,
    created_at: 1800000000,
    delivery: { sent: 1, skipped: 2, uncertain: 1 },
    failure_reasons: {
      admin_announcements_off: 1,
      preference_or_access: 1,
      unconfirmed: 1,
    },
    retryable: 0,
  }
  vi.spyOn(api, 'get').mockResolvedValue({
    data: { success: true, data: { items: [item], next: 0 } },
  })
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false, gcTime: 0 } },
  })
  render(
    <QueryClientProvider client={client}>
      <AnnouncementHistory />
    </QueryClientProvider>
  )

  expect(
    await screen.findAllByText('Admin announcement reminders are off · 1')
  ).not.toHaveLength(0)
  expect(screen.getAllByText('Reason not recorded · 1')).not.toHaveLength(0)
  expect(screen.getAllByText('Sent 1')).not.toHaveLength(0)
  expect(screen.getAllByText('Send unconfirmed 1')).not.toHaveLength(0)
  expect(
    screen.queryByText('Preference or access changed')
  ).not.toBeInTheDocument()
  expect(
    screen.queryByRole('button', { name: 'Retry failed reminders' })
  ).not.toBeInTheDocument()
})
