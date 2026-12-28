import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'

import { Dialog } from '@/components/dialog'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
import { formatDuration } from '@/features/subscriptions/lib'
import { toIntlLocale } from '@/i18n/languages'
import { formatQuotaWithCurrency } from '@/lib/currency'
import { handleServerError } from '@/lib/handle-server-error'

import { getLotteryHistory, lotteryKey, retryLottery } from './api'
import {
  currentLanguage,
  drawProbability,
  drawStatus,
  drawTime,
  festivalName,
  rewardText,
} from './presentation'
import type { Draw, LotteryPage, Offer } from './types'

export function LotteryOdds({ offers }: { offers: Offer[] }) {
  const { t, i18n } = useTranslation()
  const language = currentLanguage(i18n)
  return (
    <ul className='divide-border divide-y text-sm'>
      {offers.map((offer) => (
        <li
          key={offer.id}
          className='flex items-center justify-between gap-3 py-2'
        >
          <span className='min-w-0 break-words'>
            <span className='block font-medium'>{offer.name}</span>
            {!offer.sold_out && (
              <span className='text-muted-foreground'>
                {rewardText(offer, t, toIntlLocale(language))}
                {offer.duration_unit
                  ? ` · ${formatDuration(
                      {
                        duration_unit: offer.duration_unit,
                        duration_value: offer.duration_value,
                        custom_seconds: offer.custom_seconds,
                      },
                      t
                    )}`
                  : ''}
              </span>
            )}
            {!offer.sold_out && offer.plan_title && offer.compensation > 0 && (
              <span className='text-muted-foreground block'>
                {t('If unavailable before drawing: {{amount}} in balance', {
                  amount: formatQuotaWithCurrency(offer.compensation, {
                    locale: toIntlLocale(language),
                  }),
                })}
              </span>
            )}
          </span>
          <span className='shrink-0 text-end tabular-nums'>
            {drawProbability(offer.weight, language)}
            {offer.sold_out && (
              <span className='text-muted-foreground block'>
                {t('Sold out today')}
              </span>
            )}
          </span>
        </li>
      ))}
    </ul>
  )
}

export function LotteryPages(props: {
  page: number
  result?: Pick<LotteryPage<unknown>, 'total' | 'page_size'>
  setPage: (page: number) => void
}) {
  const { t } = useTranslation()
  const next =
    (props.result?.total ?? 0) > props.page * (props.result?.page_size ?? 1)
  if (props.page === 1 && !next) return null
  return (
    <nav aria-label={t('Draw record pages')} className='flex justify-end gap-2'>
      <Button
        variant='outline'
        size='sm'
        disabled={props.page === 1}
        onClick={() => props.setPage(props.page - 1)}
      >
        {t('Previous')}
      </Button>
      <Button
        variant='outline'
        size='sm'
        disabled={!next}
        onClick={() => props.setPage(props.page + 1)}
      >
        {t('Next')}
      </Button>
    </nav>
  )
}

export function LotteryRecords({
  records,
  admin = false,
}: {
  records: Draw[]
  admin?: boolean
}) {
  const { t, i18n } = useTranslation()
  const client = useQueryClient()
  const language = currentLanguage(i18n)
  const retry = useMutation({
    mutationFn: (id: number) => retryLottery(id, admin),
    onSuccess: () => client.invalidateQueries({ queryKey: lotteryKey }),
    onError: (error) => handleServerError(error),
  })
  if (records.length === 0) {
    return <p className='text-muted-foreground text-sm'>{t('No draws yet')}</p>
  }
  return (
    <ul className='divide-border divide-y'>
      {records.map((record) => (
        <li
          key={record.id}
          className='grid gap-2 py-3 text-sm sm:grid-cols-[minmax(0,1fr)_auto] sm:items-center'
        >
          <div className='min-w-0 space-y-1 break-words'>
            <p className='font-medium'>{record.prize_name}</p>
            <p>
              {rewardText(record, t, toIntlLocale(language))} ·{' '}
              {drawStatus(record, t)}
            </p>
            <p className='text-muted-foreground'>
              {drawTime(record.created_at, language)} ·{' '}
              {festivalName(record.activity, t, admin)} · {record.pool_name}
            </p>
            {admin && (
              <p className='text-muted-foreground'>
                {record.username} · {record.user_id} ·{' '}
                {t('Pool version {{version}}', { version: record.version })}
              </p>
            )}
          </div>
          <div className='flex flex-wrap items-center gap-2 sm:justify-end'>
            <Dialog
              title={t('Odds at the time of the draw')}
              trigger={
                <Button variant='ghost' size='sm'>
                  {t('Details')}
                </Button>
              }
            >
              <LotteryOdds offers={record.odds} />
              {record.ends_at > 0 && (
                <p className='mt-2 text-sm'>
                  {t('Subscription ends {{date}}', {
                    date: drawTime(record.ends_at, language),
                  })}
                </p>
              )}
            </Dialog>
            {record.status === 'pending' && (
              <Button
                variant='outline'
                size='sm'
                disabled={retry.isPending}
                onClick={() => retry.mutate(record.id)}
              >
                {admin ? t('Resend prize') : t('Claim again')}
              </Button>
            )}
          </div>
        </li>
      ))}
    </ul>
  )
}

export function PersonalLotteryHistory() {
  const { t } = useTranslation()
  const [open, setOpen] = useState(false)
  const [page, setPage] = useState(1)
  const history = useQuery({
    queryKey: [...lotteryKey, 'history', page],
    queryFn: () => getLotteryHistory(page),
    enabled: open,
  })
  return (
    <Card>
      <CardHeader>
        <CardTitle>{t('Draw history')}</CardTitle>
      </CardHeader>
      <CardContent>
        <Dialog
          open={open}
          onOpenChange={setOpen}
          title={t('Draw history')}
          trigger={<Button variant='outline'>{t('View draw history')}</Button>}
        >
          {history.isPending && (
            <p className='text-muted-foreground text-sm'>{t('Loading...')}</p>
          )}
          {history.data && <LotteryRecords records={history.data.items} />}
          <LotteryPages page={page} result={history.data} setPage={setPage} />
        </Dialog>
      </CardContent>
    </Card>
  )
}
