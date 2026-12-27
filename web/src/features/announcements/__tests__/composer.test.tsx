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
import { render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { beforeEach, expect, it, vi } from 'vitest'

import { api } from '@/lib/http-client'
import { useAuthStore } from '@/stores/auth-store'

import { AnnouncementComposer } from '../components/announcement-composer'

beforeEach(() => {
  const auth = useAuthStore.getState().auth
  useAuthStore.setState({
    auth: {
      ...auth,
      user: { id: 1, username: 'operator', role: 10 },
      session: {
        sid: 'announcement-operator',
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
  return () => useAuthStore.getState().auth.reset()
})

function renderComposer() {
  const onPublished = vi.fn()
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false, gcTime: 0 } },
  })
  render(
    <QueryClientProvider client={client}>
      <AnnouncementComposer onPublished={onPublished} />
    </QueryClientProvider>
  )
  return onPublished
}

async function enterMessage(user: ReturnType<typeof userEvent.setup>) {
  await user.type(screen.getByRole('textbox', { name: 'Title' }), 'Maintenance')
  await user.type(
    screen.getByRole('textbox', { name: 'Message' }),
    'Service window at noon'
  )
}

it('does not preview a targeted draft until a member is selected', async () => {
  const user = userEvent.setup()
  const post = vi.spyOn(api, 'post')
  vi.spyOn(api, 'get').mockResolvedValue({
    data: { success: true, data: { items: [] } },
  })
  renderComposer()
  await enterMessage(user)
  await user.click(screen.getByRole('button', { name: 'Selected members' }))
  await user.click(screen.getByRole('button', { name: 'Preview announcement' }))

  expect(await screen.findByText('Select at least one member')).toBeVisible()
  expect(post).not.toHaveBeenCalled()
})

it('previews the chosen member and submits the confirmed draft once', async () => {
  const user = userEvent.setup()
  const search = vi.spyOn(api, 'get').mockResolvedValue({
    data: { success: true, data: { items: [{ id: 42, username: 'member' }] } },
  })
  const published = { data: { success: true, data: { id: 1 } } }
  let finish!: (response: typeof published) => void
  const completion = new Promise<typeof published>((resolve) => {
    finish = resolve
  })
  const post = vi
    .spyOn(api, 'post')
    .mockResolvedValueOnce({ data: { success: true, data: { count: 1 } } })
    .mockReturnValueOnce(completion)
  const onPublished = renderComposer()

  await enterMessage(user)
  await user.click(screen.getByRole('button', { name: 'Selected members' }))
  const picker = screen.getByRole('combobox', { name: 'Search members' })
  await user.click(picker)
  await user.click(await screen.findByRole('option', { name: 'member' }))
  await user.keyboard('{Escape}')
  expect(picker).toHaveAttribute('aria-expanded', 'false')
  expect(search).toHaveBeenCalledWith(
    expect.stringContaining('status=1'),
    expect.objectContaining({
      dashboardSessionID: 'announcement-operator',
    })
  )

  await user.click(screen.getByRole('button', { name: 'Preview announcement' }))
  const dialog = await screen.findByRole('alertdialog', {
    name: 'Publish announcement',
  })
  expect(within(dialog).getByText(/Site recipients \(1\)/)).toBeVisible()
  expect(within(dialog).getByText('Only on the site')).toBeVisible()
  expect(within(dialog).getByText('Service window at noon')).toBeVisible()
  const send = within(dialog).getByRole('button', { name: 'Publish' })
  await user.dblClick(send)
  await waitFor(() => expect(send).toBeDisabled())
  expect(post).toHaveBeenCalledTimes(2)
  expect(post).toHaveBeenLastCalledWith(
    '/api/admin/announcements',
    expect.objectContaining({
      audience: 'members',
      member_ids: [42],
      expected_count: 1,
      external: false,
      request_key: expect.any(String),
    }),
    { dashboardSessionID: 'announcement-operator' }
  )
  finish(published)
  await waitFor(() => expect(onPublished).toHaveBeenCalledTimes(1))
})
