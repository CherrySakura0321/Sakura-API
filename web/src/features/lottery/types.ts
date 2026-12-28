import type { SubscriptionPlan } from '@/features/subscriptions/types'

export const WEIGHT_TOTAL = 1_000_000

export const FESTIVALS = [
  ['new-year', 'New Year’s Day'],
  ['spring-festival', 'Spring Festival'],
  ['lantern-festival', 'Lantern Festival'],
  ['qingming', 'Qingming Festival'],
  ['labour-day', 'Labour Day'],
  ['dragon-boat', 'Dragon Boat Festival'],
  ['mid-autumn', 'Mid-Autumn Festival'],
  ['national-day', 'China National Day'],
  ['womens-day', 'International Women’s Day'],
  ['childrens-day', 'Children’s Day'],
  ['christmas', 'Christmas Day'],
] as const

export type PrizeKind = 'balance' | 'subscription' | 'none'
export type Conflict = 'renew' | 'balance' | 'redistribute' | 'none'
export type RewardKind = PrizeKind | 'renewal' | 'redistribute'

export type Prize = {
  id: string
  name: string
  kind: PrizeKind
  weight: number
  daily_limit: number
  quota: number
  plan_id: number
  conflict: Conflict
  compensation: number
}

export type Pool = {
  id: string
  name: string
  fallback: string
  prizes: Prize[]
}

export type Config = {
  festivals: string[]
  default_pool: string
  festival_pools: { festival: string; pool_id: string }[]
  pools: Pool[]
}

export type Offer = {
  id: string
  name: string
  kind: RewardKind
  weight: number
  sold_out: boolean
  quota: number
  plan_title: string
  duration_unit?: SubscriptionPlan['duration_unit']
  duration_value?: number
  custom_seconds?: number
  conflict: Conflict | ''
  compensation: number
}

export type Draw = {
  id: number
  user_id: number
  username: string
  day: string
  pool_id: string
  pool_name: string
  activity: string
  version: number
  revision: number
  prize_id: string
  prize_name: string
  kind: RewardKind
  status: 'sent' | 'pending'
  balance: number
  plan_title: string
  ends_at: number
  created_at: number
  sent_at: number
  odds: Offer[]
}

export type Preview = {
  day: string
  open: boolean
  can_draw: boolean
  activity: string
  pool_name: string
  closes_at: number
  offers: Offer[]
  quote: string
  today?: Draw
}

export type AdminSettings = {
  revision: number
  enabled: boolean
  today: string
  active_version: number
  pending_version: number
  pending_day: string
  manual_pool: string
  manual_until: number
  manual_activity: number
  paused_day: string
  pools: { id: string; name: string }[]
  draft?: Config
}

export type LotteryPage<T> = {
  page: number
  page_size: number
  total: number
  items: T[]
}

export type AdminHistory = {
  page: LotteryPage<Draw>
  stats: { participants: number; balance: string; subscriptions: number }
}

export type HistoryFilters = {
  day: string
  user: string
  activity: string
  prize: string
}

export type Version = {
  id: number
  actor_id: number
  action: string
  state: string
  config: string
  created_at: number
}
