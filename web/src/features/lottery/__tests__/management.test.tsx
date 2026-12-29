import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { act, render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { StrictMode } from 'react'
import { afterEach, beforeEach, expect, it, vi } from 'vitest'

import { api } from '@/lib/http-client'
import { useAuthStore } from '@/stores/auth-store'

import { LotteryManagement } from '../admin'
import { lotteryKey } from '../api'
import {
  FESTIVALS,
  WEIGHT_TOTAL,
  type AdminSettings,
  type Config,
} from '../types'

const emptySettings: AdminSettings = {
  revision: 0,
  enabled: false,
  today: '2026-12-28',
  active_version: 0,
  pending_version: 0,
  pending_day: '',
  manual_pool: '',
  manual_until: 0,
  manual_activity: 0,
  paused_day: '',
  pools: [],
  draft: {
    festivals: FESTIVALS.map(([id]) => id),
    default_pool: '',
    festival_pools: [],
    pools: [],
  },
}

const savedConfig: Config = {
  festivals: ['new-year', 'womens-day', 'christmas'],
  default_pool: 'regular',
  festival_pools: [
    { festival: 'christmas', pool_id: 'holiday' },
    { festival: 'new-year', pool_id: 'holiday' },
  ],
  pools: [
    { id: 'holiday', name: 'Festive edition', fallback: '', prizes: [] },
    { id: 'regular', name: 'Everyday pool', fallback: '', prizes: [] },
  ].map((pool) => ({
    ...pool,
    prizes: [
      {
        id: 'balance',
        name: 'Credits',
        kind: 'balance',
        weight: WEIGHT_TOTAL,
        daily_limit: 0,
        quota: 10,
        plan_id: 0,
        conflict: 'none',
        compensation: 0,
      },
    ],
  })),
}

const savedSettings: AdminSettings = {
  ...emptySettings,
  revision: 4,
  active_version: 4,
  draft: savedConfig,
  pools: savedConfig.pools.map(({ id, name }) => ({ id, name })),
}

function ok<T>(data: T) {
  return { data: { success: true, data } }
}

function mockSettings(initial: AdminSettings) {
  let settings = initial
  const read = vi.spyOn(api, 'get').mockImplementation(async (url) => {
    if (url === '/api/admin/lottery') return ok(settings)
    if (url === '/api/subscription/admin/plans') return ok([])
    throw new Error(`Unexpected GET ${url}`)
  })
  const write = vi.spyOn(api, 'put').mockImplementation(async (url) => {
    throw new Error(`Unexpected PUT ${url}`)
  })
  const post = vi.spyOn(api, 'post').mockImplementation(async (url) => {
    throw new Error(`Unexpected POST ${url}`)
  })
  return {
    read,
    write,
    post,
    replace: (next: AdminSettings) => {
      settings = next
    },
  }
}

function renderManagement() {
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false, gcTime: 0 } },
  })
  const view = render(
    <StrictMode>
      <QueryClientProvider client={client}>
        <LotteryManagement />
      </QueryClientProvider>
    </StrictMode>
  )
  return { client, unmount: view.unmount }
}

function poolName() {
  return screen.getByRole('textbox', { name: 'Prize pool name' })
}

beforeEach(() => {
  useAuthStore.setState((state) => ({
    auth: {
      ...state.auth,
      session: {
        sid: 'lottery-test-session',
        current: true,
        login_method: 'password',
        ip: '',
        user_agent: '',
        created_at: 1,
        last_active_at: 1,
        expires_at: 2,
      },
    },
  }))
})

afterEach(() => {
  window.sessionStorage.clear()
  useAuthStore.getState().auth.reset()
})

it('opens a single default draft from the activity tab and saves only when asked', async () => {
  const server = mockSettings(emptySettings)
  let finishRead!: (response: ReturnType<typeof ok<AdminSettings>>) => void
  const firstRead = new Promise<ReturnType<typeof ok<AdminSettings>>>(
    (resolve) => {
      finishRead = resolve
    }
  )
  server.read.mockReturnValueOnce(firstRead)
  server.write.mockImplementationOnce(async (_url, payload) => {
    const { config } = payload as { config: Config }
    const next = {
      ...emptySettings,
      active_version: 1,
      revision: 1,
      draft: config,
      pools: config.pools.map(({ id, name }) => ({ id, name })),
    }
    server.replace(next)
    return ok(next)
  })
  const user = userEvent.setup()
  renderManagement()
  expect(
    screen.queryByRole('tab', { name: 'Prize pools' })
  ).not.toBeInTheDocument()
  await act(async () => finishRead(ok(emptySettings)))

  expect(
    await screen.findByRole('button', { name: 'Turn on draws' })
  ).toBeDisabled()
  expect(
    screen.getByText('Save a prize pool before turning on the draw')
  ).toBeVisible()
  await user.click(screen.getByRole('button', { name: 'Go to prize pools' }))

  expect(
    screen.getByRole('tab', { name: 'Prize pools', selected: true })
  ).toHaveFocus()
  expect(poolName()).toHaveValue('Default prize pool')
  expect(
    screen.getByRole('combobox', { name: 'Default prize pool' })
  ).toHaveValue('Default prize pool')
  expect(screen.getByRole('spinbutton', { name: 'Balance quota' })).toHaveValue(
    null
  )
  const add = screen.getByRole('button', { name: 'Add prize pool' })
  const save = screen.getByRole('button', { name: 'Save prize pools' })
  const schedule = screen.getByText('Holiday schedule')
  for (const field of [
    add,
    save,
    poolName(),
    screen.getByRole('textbox', { name: 'Probability (%)' }),
  ]) {
    expect(
      field.compareDocumentPosition(schedule) & Node.DOCUMENT_POSITION_FOLLOWING
    ).toBeTruthy()
  }
  expect(server.write).not.toHaveBeenCalled()
  expect(server.post).not.toHaveBeenCalled()

  await user.type(
    screen.getByRole('textbox', { name: 'Prize name' }),
    'Test credits'
  )
  await user.type(
    screen.getByRole('spinbutton', { name: 'Balance quota' }),
    '12'
  )
  const probability = screen.getByRole('textbox', { name: 'Probability (%)' })
  await user.clear(probability)
  await user.type(probability, '99')
  await user.click(save)
  expect(server.write).not.toHaveBeenCalled()
  await user.clear(probability)
  await user.type(probability, '100')
  await user.click(save)

  expect(server.write).toHaveBeenCalledExactlyOnceWith(
    '/api/admin/lottery/settings',
    {
      revision: 0,
      config: {
        ...emptySettings.draft,
        default_pool: expect.any(String),
        pools: [
          expect.objectContaining({
            id: expect.any(String),
            name: 'Default prize pool',
            prizes: [
              expect.objectContaining({
                name: 'Test credits',
                quota: 12,
                weight: WEIGHT_TOTAL,
              }),
            ],
          }),
        ],
      },
    }
  )
  const { config } = server.write.mock.calls[0][1] as { config: Config }
  expect(config.default_pool).toBe(config.pools[0].id)
  await user.click(screen.getByRole('tab', { name: 'Activity' }))
  await waitFor(() =>
    expect(screen.getByRole('button', { name: 'Turn on draws' })).toBeEnabled()
  )
  expect(server.post).not.toHaveBeenCalled()
})

it.each([false, true])(
  'keeps the saved default and pool order when pending settings are present: %s',
  async (pending) => {
    const config = pending
      ? {
          ...savedConfig,
          default_pool: 'holiday',
          pools: savedConfig.pools.map((pool) => ({
            ...pool,
            name: `${pool.name} tomorrow`,
          })),
        }
      : savedConfig
    const server = mockSettings({
      ...savedSettings,
      draft: config,
      revision: pending ? 5 : savedSettings.revision,
      pending_version: pending ? 5 : 0,
      pending_day: pending ? '2026-12-29' : '',
    })
    const user = userEvent.setup()
    renderManagement()
    await user.click(await screen.findByRole('tab', { name: 'Prize pools' }))

    expect(poolName()).toHaveValue(
      pending ? 'Festive edition tomorrow' : 'Everyday pool'
    )
    const editor = screen.getByRole('combobox', { name: 'Pool to edit' })
    await user.click(editor)
    expect(
      screen.getAllByRole('option').map((option) => option.textContent)
    ).toEqual(config.pools.map((pool) => pool.name))
    await user.click(
      screen.getByRole('option', {
        name: pending ? 'Everyday pool tomorrow' : 'Festive edition',
      })
    )
    expect(poolName()).toHaveValue(
      pending ? 'Everyday pool tomorrow' : 'Festive edition'
    )
    expect(
      screen.getByRole('combobox', { name: 'Default prize pool' })
    ).toHaveValue(pending ? 'Festive edition tomorrow' : 'Everyday pool')
    expect(
      screen.getByRole('button', { name: 'Save for tomorrow' })
    ).toBeEnabled()
    expect(server.write).not.toHaveBeenCalled()
  }
)

it('opens a newly added pool without making it the default or losing other edits', async () => {
  const server = mockSettings(savedSettings)
  const user = userEvent.setup()
  renderManagement()
  await user.click(await screen.findByRole('tab', { name: 'Prize pools' }))
  await user.type(
    screen.getByRole('textbox', { name: 'Prize name' }),
    ' updated'
  )
  await user.click(screen.getByRole('button', { name: 'Add prize pool' }))
  expect(poolName()).toHaveValue('')
  expect(
    screen.getByRole('combobox', { name: 'Default prize pool' })
  ).toHaveValue('Everyday pool')
  await user.type(poolName(), 'Extra pool')
  await user.click(screen.getByRole('combobox', { name: 'Pool to edit' }))
  expect(
    screen.getAllByRole('option').map((option) => option.textContent)
  ).toEqual(['Festive edition', 'Everyday pool', 'Extra pool'])
  await user.click(screen.getByRole('option', { name: 'Everyday pool' }))
  expect(screen.getByRole('textbox', { name: 'Prize name' })).toHaveValue(
    'Credits updated'
  )
  expect(server.write).not.toHaveBeenCalled()
})

it('preserves edits on a failed save, across tabs, and after reopening the page', async () => {
  const server = mockSettings(emptySettings)
  server.read.mockRejectedValueOnce(new Error('First load failed'))
  const user = userEvent.setup()
  const page = renderManagement()
  const retry = await screen.findByRole('button', { name: 'Try again' })
  expect(
    screen.queryByRole('tab', { name: 'Prize pools' })
  ).not.toBeInTheDocument()
  await user.click(retry)
  await user.click(await screen.findByRole('tab', { name: 'Prize pools' }))
  await user.type(
    screen.getByRole('textbox', { name: 'Prize name' }),
    'My draft prize'
  )
  await user.type(
    screen.getByRole('spinbutton', { name: 'Balance quota' }),
    '10'
  )
  await user.click(screen.getByRole('button', { name: 'Save prize pools' }))
  await waitFor(() => expect(server.write).toHaveBeenCalledTimes(1))
  await waitFor(() =>
    expect(
      screen.getByRole('button', { name: 'Save prize pools' })
    ).toBeEnabled()
  )

  await user.click(screen.getByRole('tab', { name: 'Activity' }))
  await user.click(screen.getByRole('tab', { name: 'Prize pools' }))
  expect(screen.getByRole('textbox', { name: 'Prize name' })).toHaveValue(
    'My draft prize'
  )

  page.unmount()
  renderManagement()
  await user.click(await screen.findByRole('tab', { name: 'Prize pools' }))
  expect(poolName()).toHaveValue('Default prize pool')
  expect(screen.getAllByRole('textbox', { name: 'Prize name' })).toHaveLength(1)
  expect(screen.getByRole('textbox', { name: 'Prize name' })).toHaveValue(
    'My draft prize'
  )
  expect(server.write).toHaveBeenCalledTimes(1)
})

it('blocks a draft from replacing a newly saved version on refresh', async () => {
  const server = mockSettings(emptySettings)
  const user = userEvent.setup()
  const { client } = renderManagement()
  await user.click(await screen.findByRole('tab', { name: 'Prize pools' }))
  await user.type(
    screen.getByRole('textbox', { name: 'Prize name' }),
    'Keep my edit'
  )

  server.replace(savedSettings)
  await act(() =>
    client.invalidateQueries({ queryKey: [...lotteryKey, 'admin'] })
  )

  expect(screen.getByRole('textbox', { name: 'Prize name' })).toHaveValue(
    'Keep my edit'
  )
  expect(
    await screen.findByRole('button', { name: 'Save for tomorrow' })
  ).toBeDisabled()
  expect(server.write).not.toHaveBeenCalled()
  await user.click(screen.getByRole('button', { name: 'Discard changes' }))
  expect(poolName()).toHaveValue('Everyday pool')
})

it('saves holiday bindings in the priority order shown in the grid', async () => {
  const server = mockSettings(savedSettings)
  const user = userEvent.setup()
  renderManagement()
  await user.click(await screen.findByRole('tab', { name: 'Prize pools' }))
  const bindings = within(
    screen.getByRole('list', { name: 'Holiday prize pools' })
  )
  const names = [/Christmas Day/, /New Year’s Day/, /International Women’s Day/]
  const fields = names.map((name) => bindings.getByRole('combobox', { name }))
  expect(bindings.getAllByRole('combobox')).toEqual(fields)
  expect(
    bindings.getByRole('button', { name: 'Move Christmas Day up' })
  ).toBeDisabled()
  await user.click(
    bindings.getByRole('button', { name: 'Move New Year’s Day up' })
  )
  expect(bindings.getAllByRole('combobox')).toEqual([
    fields[1],
    fields[0],
    fields[2],
  ])

  await user.click(fields[2])
  expect(fields[2]).toHaveAttribute('aria-expanded', 'true')
  await user.keyboard('{Escape}')
  expect(fields[2]).toHaveAttribute('aria-expanded', 'false')
  await user.click(fields[2])
  await user.click(screen.getByRole('option', { name: 'Everyday pool' }))
  await user.click(screen.getByRole('button', { name: 'Save for tomorrow' }))

  expect(server.write).toHaveBeenCalledExactlyOnceWith(
    '/api/admin/lottery/settings',
    {
      revision: 4,
      config: {
        ...savedConfig,
        festival_pools: [
          { festival: 'new-year', pool_id: 'holiday' },
          { festival: 'christmas', pool_id: 'holiday' },
          { festival: 'womens-day', pool_id: 'regular' },
        ],
      },
    }
  )
})

it('does not offer settings to an administrator without access to the prize pools', async () => {
  const server = mockSettings({ ...emptySettings, draft: undefined })
  renderManagement()
  expect(await screen.findByText('Draws disabled')).toBeVisible()
  expect(
    screen.queryByRole('tab', { name: 'Prize pools' })
  ).not.toBeInTheDocument()
  expect(
    screen.queryByRole('button', { name: 'Go to prize pools' })
  ).not.toBeInTheDocument()
  expect(
    screen.queryByRole('button', { name: 'Turn on draws' })
  ).not.toBeInTheDocument()
  expect(server.write).not.toHaveBeenCalled()
})
