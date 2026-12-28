import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import {
  act,
  cleanup,
  fireEvent,
  render,
  screen,
  waitFor,
} from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'

import { SidebarProvider } from '@/components/ui/sidebar'

import { drawLottery, getLottery } from '../api'
import { LotteryDrawEntry } from '../draw'
import { lotteryWheel, parseLotteryPercent } from '../presentation'
import { WEIGHT_TOTAL, type Draw, type Offer, type Preview } from '../types'

vi.mock('../api', () => ({
  getLottery: vi.fn(),
  drawLottery: vi.fn(),
  lotteryKey: ['holiday-lottery'],
}))
vi.mock('react-i18next', () => ({
  useTranslation: () => ({
    t: (key: string, values?: Record<string, string>) =>
      key.replaceAll(
        /\{\{([^}]+)\}\}/g,
        (_match, name: string) => values?.[name] ?? ''
      ),
    i18n: { language: 'en' },
  }),
}))

const offer: Offer = {
  id: 'credit',
  name: 'Festive balance',
  kind: 'balance',
  weight: WEIGHT_TOTAL,
  sold_out: false,
  quota: 500_000,
  plan_title: '',
  conflict: '',
  compensation: 0,
}
const preview: Preview = {
  day: '2026-01-01',
  open: true,
  can_draw: true,
  activity: 'new-year',
  pool_name: 'Default',
  closes_at: 1_767_283_200,
  quote: 'current-odds',
  offers: [offer],
}

function renderEntry(sidebar = false) {
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  })
  render(
    <QueryClientProvider client={client}>
      <SidebarProvider>
        <LotteryDrawEntry sidebar={sidebar} />
      </SidebarProvider>
    </QueryClientProvider>
  )
  return client
}

afterEach(() => {
  cleanup()
  vi.useRealTimers()
  vi.clearAllMocks()
})

describe('holiday draw', () => {
  it('opens the wheel from the sidebar without spending a draw', async () => {
    vi.mocked(getLottery).mockResolvedValue(preview)
    renderEntry(true)
    fireEvent.click(await screen.findByRole('button', { name: 'Holiday draw' }))
    expect(
      await screen.findByRole('button', { name: 'Draw now' })
    ).toBeEnabled()
    expect(screen.getByText(offer.name)).toBeInTheDocument()
    expect(drawLottery).not.toHaveBeenCalled()
  })

  it('removes the sidebar entry at closing time without a page reload', async () => {
    vi.useFakeTimers()
    vi.setSystemTime(new Date((preview.closes_at - 3) * 1000))
    vi.mocked(getLottery)
      .mockResolvedValueOnce(preview)
      .mockResolvedValue({ ...preview, open: false, can_draw: false })
    renderEntry(true)
    await act(() => vi.advanceTimersByTimeAsync(100))
    expect(screen.getByRole('button', { name: 'Holiday draw' })).toBeVisible()
    await act(() => vi.advanceTimersByTimeAsync(3000))
    expect(screen.queryByRole('button', { name: 'Holiday draw' })).toBeNull()
  })

  it('shows the result returned by the server and does not issue another draw', async () => {
    const result: Draw = {
      id: 7,
      user_id: 5,
      username: 'member',
      day: preview.day,
      pool_id: 'default',
      pool_name: 'Default',
      activity: preview.activity,
      version: 1,
      revision: 2,
      prize_id: offer.id,
      prize_name: offer.name,
      kind: 'balance',
      status: 'sent',
      balance: offer.quota,
      plan_title: '',
      ends_at: 0,
      created_at: 1_767_225_600,
      sent_at: 1_767_225_600,
      odds: [offer],
    }
    vi.mocked(getLottery).mockResolvedValue(preview)
    vi.mocked(drawLottery).mockResolvedValue(result)
    renderEntry()
    fireEvent.click(await screen.findByRole('button', { name: 'See prizes' }))
    const draw = await screen.findByRole('button', { name: 'Draw now' })
    fireEvent.click(draw)
    expect(await screen.findByRole('status')).toHaveTextContent(
      'Prize received'
    )
    expect(drawLottery).toHaveBeenCalledTimes(1)
    expect(vi.mocked(drawLottery).mock.calls[0]?.[0]).toBe(preview.quote)
    expect(draw).toBeDisabled()
  })

  it('hides the entry when the draw is closed', async () => {
    vi.mocked(getLottery).mockResolvedValue({
      ...preview,
      open: false,
      can_draw: false,
    })
    const client = renderEntry()
    await waitFor(() =>
      expect(client.getQueryState(['holiday-lottery', 'current'])?.status).toBe(
        'success'
      )
    )
    expect(screen.queryByText('Holiday draw')).not.toBeInTheDocument()
  })

  it('uses the server odds and winning segment without rounding prize weights', () => {
    const offers = [
      { ...offer, weight: 250_000 },
      { ...offer, id: 'other', weight: 750_000 },
    ]
    expect(lotteryWheel(offers, 'other')).toEqual({
      background:
        'conic-gradient(var(--chart-1) 0deg 90deg, var(--chart-2) 90deg 360deg)',
      transform: 'rotate(1575deg)',
    })
    expect(parseLotteryPercent('0.0001')).toBe(1)
    expect(parseLotteryPercent('99,9999')).toBe(999_999)
    expect(parseLotteryPercent('0.00001')).toBe(-1)
  })
})
