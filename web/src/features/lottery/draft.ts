import { v4 as uuid } from 'uuid'
import { createStore } from 'zustand/vanilla'

import type { Config, Pool, Prize } from './types'

export type PrizeDraft = Prize & { percent: string }
export type PoolDraft = Omit<Pool, 'prizes'> & { prizes: PrizeDraft[] }
export type ConfigDraft = Omit<Config, 'pools'> & { pools: PoolDraft[] }

type LotteryEdit = {
  version: number
  config: ConfigDraft
  poolId: string
}

function readEdit(key: string): LotteryEdit | null {
  try {
    const raw = window.sessionStorage.getItem(key)
    if (!raw) return null
    const edit = JSON.parse(raw) as LotteryEdit | null
    return edit && Array.isArray(edit.config?.pools) ? edit : null
  } catch {
    return null
  }
}

export function createLotteryDraftStore(session: string | undefined) {
  const key = session ? `lottery-pool-draft-v1:${session}` : ''

  return createStore<{
    edit: LotteryEdit | null
    setEdit: (edit: LotteryEdit | null) => void
  }>((set) => ({
    edit: key ? readEdit(key) : null,
    setEdit: (edit) => {
      set({ edit })
      if (!key) return
      try {
        if (edit) window.sessionStorage.setItem(key, JSON.stringify(edit))
        else window.sessionStorage.removeItem(key)
      } catch {
        // Keep the draft in memory when storage is unavailable.
      }
    },
  }))
}

export function newPrize(): PrizeDraft {
  return {
    id: uuid(),
    name: '',
    kind: 'balance',
    weight: 0,
    percent: '0',
    daily_limit: 0,
    quota: 0,
    plan_id: 0,
    conflict: 'renew',
    compensation: 0,
  }
}

export function newPool(name = ''): PoolDraft {
  return {
    id: uuid(),
    name,
    fallback: '',
    prizes: [{ ...newPrize(), percent: '100' }],
  }
}

export function addPool(config: ConfigDraft, pool: PoolDraft): ConfigDraft {
  return {
    ...config,
    default_pool: config.default_pool || pool.id,
    pools: [...config.pools, pool],
  }
}

export function prepareDraft(
  config: Config,
  version: number,
  defaultName: string
): ConfigDraft {
  const draft = {
    ...config,
    festivals: config.festivals ?? [],
    festival_pools: config.festival_pools ?? [],
    pools: (config.pools ?? []).map((pool) => ({
      ...pool,
      prizes: pool.prizes.map((prize) => ({
        ...prize,
        percent: String(prize.weight / 10_000),
      })),
    })),
  }
  if (
    !version &&
    !draft.default_pool &&
    !draft.pools.length &&
    !draft.festival_pools.length
  ) {
    return addPool(draft, newPool(defaultName))
  }
  return draft
}
