import type { TFunction } from 'i18next'

import { toIntlLocale } from '@/i18n/languages'
import { formatQuotaWithCurrency } from '@/lib/currency'

import { FESTIVALS, WEIGHT_TOTAL, type Draw, type Offer } from './types'

export function festivalName(
  activity: string,
  t: TFunction,
  showManualNumber = false
) {
  if (showManualNumber && activity.startsWith('manual-')) {
    return t('Manual draw {{id}}', { id: activity.slice('manual-'.length) })
  }
  if (activity.startsWith('manual-') || activity === 'manual') {
    return t('Manual draw')
  }
  const festival = FESTIVALS.find(([id]) => id === activity)
  return festival ? t(festival[1]) : activity
}

export function drawTime(timestamp: number, language: string) {
  return new Intl.DateTimeFormat(toIntlLocale(language), {
    dateStyle: 'medium',
    timeStyle: 'short',
    timeZone: 'Asia/Shanghai',
  }).format(new Date(timestamp * 1000))
}

export function drawProbability(weight: number, language: string) {
  return new Intl.NumberFormat(toIntlLocale(language), {
    style: 'percent',
    maximumFractionDigits: 4,
  }).format(weight / WEIGHT_TOTAL)
}

export function parseLotteryPercent(percent: string) {
  const match = /^(\d{1,3})(?:[.,](\d{1,4}))?$/.exec(percent.trim())
  if (!match) return -1
  return Number(match[1]) * 10_000 + Number((match[2] ?? '').padEnd(4, '0'))
}

const wheelColors = [
  'var(--chart-1)',
  'var(--chart-2)',
  'var(--chart-3)',
  'var(--chart-4)',
  'var(--chart-5)',
]

export function lotteryWheel(offers: Offer[], winner?: string) {
  const stops: string[] = []
  let start = 0
  let rotation = 0
  for (const offer of offers) {
    if (offer.weight <= 0) continue
    const end = start + (offer.weight / WEIGHT_TOTAL) * 360
    stops.push(
      `${wheelColors[stops.length % wheelColors.length]} ${start}deg ${end}deg`
    )
    if (offer.id === winner) rotation = 360 * 5 - (start + end) / 2
    start = end
  }
  return {
    background: stops.length
      ? `conic-gradient(${stops.join(', ')})`
      : 'var(--muted)',
    transform: `rotate(${rotation}deg)`,
  }
}

export function rewardText(
  reward: Draw | Offer,
  t: TFunction,
  locale?: string
) {
  switch (reward.kind) {
    case 'balance':
      return t('{{amount}} in balance', {
        amount: formatQuotaWithCurrency(
          'quota' in reward ? reward.quota : reward.balance,
          { locale }
        ),
      })
    case 'subscription':
      return reward.plan_title || t('Subscription')
    case 'renewal':
      return t('Extend {{plan}}', { plan: reward.plan_title })
    case 'redistribute':
      return t('Odds moved to other prizes')
    default:
      return t('No prize')
  }
}

export function currentLanguage(i18n: {
  resolvedLanguage?: string
  language: string
}) {
  return i18n.resolvedLanguage || i18n.language
}

export function drawStatus(draw: Draw, t: TFunction) {
  if (draw.kind === 'none') return t('No prize')
  return draw.status === 'sent' ? t('Prize received') : t('Prize still pending')
}
