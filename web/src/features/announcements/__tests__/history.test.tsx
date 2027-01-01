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
import { fireEvent, render, screen, within } from '@testing-library/react'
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

it('opens recorded recipients and switches between sent and skipped reminders', async ({
  onTestFinished,
}) => {
  // jsdom does not expose the Web Animations API used by ScrollArea.
  if (!HTMLElement.prototype.getAnimations) {
    Object.defineProperty(HTMLElement.prototype, 'getAnimations', {
      configurable: true,
      value: () => [],
    })
    onTestFinished(() => {
      Reflect.deleteProperty(HTMLElement.prototype, 'getAnimations')
    })
  }
  const actor = { id: 1, username: 'spring', display_name: 'Spring' }
  const item: AnnouncementHistoryItem = {
    id: 18,
    kind: 'manual',
    title: 'Maintenance',
    audience: 'all',
    external: true,
    expanded: true,
    actor_id: 1,
    actor,
    audience_count: 6,
    created_at: 1800000000,
    delivery: { sent: 5, skipped: 1 },
    failure_reasons: { no_email_address: 1 },
    retryable: 0,
  }
  const sent = Array.from({ length: 5 }, (_, i) => ({
    user_id: i + 1,
    member: { id: i + 1, username: `member${i}`, display_name: '' },
    state: 'sent',
    channel: '',
    reason: '',
    read: i === 0,
  }))
  const skipped = {
    user_id: 6,
    member: null,
    state: 'skipped',
    channel: 'email',
    reason: 'no_email_address',
    read: false,
  }
  const response = (items: unknown[]) => ({
    data: { success: true, data: { items, next: 0 } },
  })
  const get = vi
    .spyOn(api, 'get')
    .mockResolvedValueOnce(response([item]))
    .mockResolvedValueOnce(response([...sent, skipped]))
    .mockResolvedValueOnce(response(sent))
    .mockResolvedValueOnce(response([skipped]))
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false, gcTime: 0 } },
  })
  render(
    <QueryClientProvider client={client}>
      <AnnouncementHistory />
    </QueryClientProvider>
  )
  expect(
    (await screen.findAllByText(/Spring \(@spring\) #1/)).length
  ).toBeGreaterThan(0)
  fireEvent.click(screen.getAllByText('All enabled accounts · 6')[0])
  const dialog = within(await screen.findByRole('dialog'))
  expect(await dialog.findAllByRole('listitem')).toHaveLength(6)
  expect(dialog.getByText('Read on site')).toBeInTheDocument()
  fireEvent.click(dialog.getByText('Sent 5'))
  expect(await dialog.findAllByRole('listitem')).toHaveLength(5)
  expect(dialog.getAllByText(/Not recorded/)).toHaveLength(5)
  fireEvent.click(dialog.getByText('Skipped 1'))
  expect(
    await dialog.findByText('Account deleted or unavailable #6')
  ).toBeInTheDocument()
  expect(
    dialog.getByText('The member has no email address')
  ).toBeInTheDocument()
  expect(get).toHaveBeenLastCalledWith(
    '/api/admin/announcements/18/recipients',
    expect.objectContaining({ params: { before: 0, state: 'skipped' } })
  )
})
