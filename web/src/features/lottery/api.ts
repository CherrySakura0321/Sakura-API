import { api } from '@/lib/http-client'
import { requireServerSuccess } from '@/lib/server-error-message'

import type {
  AdminHistory,
  AdminSettings,
  Config,
  Draw,
  HistoryFilters,
  LotteryPage,
  Preview,
  Version,
} from './types'

type Response<T> = { success: boolean; data: T; message?: string }

function data<T>(response: { data: Response<T> }) {
  return requireServerSuccess(response.data).data
}

export const lotteryKey = ['holiday-lottery'] as const

export async function getLottery() {
  return data(await api.get<Response<Preview>>('/api/lottery'))
}

export async function drawLottery(quote: string) {
  return data(await api.post<Response<Draw>>('/api/lottery/draw', { quote }))
}

export async function getLotteryHistory(page: number) {
  return data(
    await api.get<Response<LotteryPage<Draw>>>('/api/lottery/history', {
      params: { p: page },
    })
  )
}

export async function retryLottery(id: number, admin: boolean) {
  const prefix = admin ? '/api/admin/lottery' : '/api/lottery'
  return data(await api.post<Response<Draw>>(`${prefix}/history/${id}/retry`))
}

export async function getAdminLottery() {
  return data(await api.get<Response<AdminSettings>>('/api/admin/lottery'))
}

export async function controlLottery(request: {
  revision: number
  action: 'open' | 'pause'
  pool_id?: string
  until?: number
}) {
  return data(
    await api.post<Response<AdminSettings>>(
      '/api/admin/lottery/control',
      request
    )
  )
}

export async function saveLotteryConfig(revision: number, config: Config) {
  return data(
    await api.put<Response<AdminSettings>>('/api/admin/lottery/settings', {
      revision,
      config,
    })
  )
}

export async function enableLottery(revision: number, enabled: boolean) {
  return data(
    await api.put<Response<AdminSettings>>('/api/admin/lottery/enabled', {
      revision,
      enabled,
    })
  )
}

export async function getAdminLotteryHistory(
  page: number,
  filters: HistoryFilters
) {
  return data(
    await api.get<Response<AdminHistory>>('/api/admin/lottery/history', {
      params: { ...filters, p: page },
    })
  )
}

export async function getLotteryVersions(page: number) {
  return data(
    await api.get<Response<LotteryPage<Version>>>(
      '/api/admin/lottery/versions',
      {
        params: { p: page },
      }
    )
  )
}
