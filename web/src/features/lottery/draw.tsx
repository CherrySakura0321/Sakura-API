import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Gift } from 'lucide-react'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'

import { Dialog } from '@/components/dialog'
import { Button } from '@/components/ui/button'
import { Card, CardContent } from '@/components/ui/card'
import {
  SidebarGroup,
  SidebarMenu,
  SidebarMenuButton,
  SidebarMenuItem,
} from '@/components/ui/sidebar'
import { toIntlLocale } from '@/i18n/languages'
import { handleServerError } from '@/lib/handle-server-error'

import { drawLottery, getLottery, lotteryKey } from './api'
import {
  currentLanguage,
  drawStatus,
  festivalName,
  lotteryWheel,
  rewardText,
} from './presentation'
import { LotteryOdds } from './records'
import type { Draw } from './types'

export function LotteryDrawEntry({ sidebar = false }: { sidebar?: boolean }) {
  const { t, i18n } = useTranslation()
  const client = useQueryClient()
  const [open, setOpen] = useState(false)
  const [result, setResult] = useState<Draw>()
  const status = useQuery({
    queryKey: [...lotteryKey, 'current'],
    queryFn: getLottery,
    staleTime: 5_000,
    refetchInterval: (query) => {
      const closesAt = query.state.data?.closes_at
      return closesAt
        ? Math.min(30_000, Math.max(1000, closesAt * 1000 - Date.now()))
        : 30_000
    },
    meta: { errorToast: false },
  })
  const draw = useMutation({
    mutationFn: drawLottery,
    onSuccess: (received) => {
      setResult(received)
      void client.invalidateQueries({ queryKey: lotteryKey })
    },
    onError: (error) => {
      handleServerError(error)
      void client.invalidateQueries({ queryKey: lotteryKey })
    },
  })
  const preview = status.data
  const today = result?.day === preview?.day ? result : preview?.today
  if (!preview?.open && !(open && today)) return null

  const offers = today?.odds ?? preview?.offers ?? []
  const dialog = (
    <Dialog
      open={open}
      onOpenChange={setOpen}
      title={t('Holiday draw')}
      description={t('One free draw per day, Beijing time.')}
      trigger={
        sidebar ? (
          <SidebarMenuButton
            tooltip={t('Holiday draw')}
            className='text-primary font-medium'
          >
            <Gift className='shrink-0' aria-hidden />
            <span className='min-w-0 flex-1 truncate'>{t('Holiday draw')}</span>
          </SidebarMenuButton>
        ) : (
          <Button>{today ? t('View result') : t('See prizes')}</Button>
        )
      }
      footer={
        <Button
          disabled={
            !preview?.can_draw ||
            !!today ||
            draw.isPending ||
            (draw.isError && status.isFetching)
          }
          onClick={() => preview?.quote && draw.mutate(preview.quote)}
        >
          {draw.isPending ? t('Drawing…') : t('Draw now')}
        </Button>
      }
    >
      <div
        className={
          preview?.open
            ? 'grid items-start gap-4 sm:grid-cols-[0.85fr_1fr]'
            : undefined
        }
      >
        {preview?.open && (
          <div
            className='relative mx-auto aspect-square w-full max-w-56 pt-2'
            aria-hidden
          >
            <span className='border-t-foreground absolute start-1/2 top-0 z-10 -translate-x-1/2 border-x-8 border-t-14 border-x-transparent rtl:translate-x-1/2' />
            <div
              className='relative aspect-square rounded-full shadow-md motion-safe:transition-transform motion-safe:duration-1000 motion-safe:ease-out'
              style={lotteryWheel(offers, today?.prize_id)}
            >
              <span className='bg-card absolute inset-[41%] grid place-items-center rounded-full shadow-sm'>
                <Gift className='size-5' />
              </span>
            </div>
          </div>
        )}
        <div className='min-w-0'>
          {today && (
            <div
              className='bg-primary/10 mb-2 rounded-lg p-3 text-sm'
              role='status'
            >
              <p className='font-semibold'>
                {rewardText(today, t, toIntlLocale(currentLanguage(i18n)))}
              </p>
              <p>{drawStatus(today, t)}</p>
              {today.status === 'pending' && (
                <p>{t('You can claim again from your draw history.')}</p>
              )}
            </div>
          )}
          {!today && !preview?.can_draw && (
            <p className='text-muted-foreground text-sm'>
              {t('There are no prizes you can win right now')}
            </p>
          )}
          <LotteryOdds offers={offers} />
        </div>
      </div>
    </Dialog>
  )

  if (sidebar) {
    return (
      <SidebarGroup className='px-2 py-1' hidden={!preview?.open}>
        <SidebarMenu>
          <SidebarMenuItem>{dialog}</SidebarMenuItem>
        </SidebarMenu>
      </SidebarGroup>
    )
  }

  return (
    <Card className='border-primary/20 from-primary/5 to-card bg-gradient-to-r'>
      <CardContent className='flex flex-wrap items-center justify-between gap-3'>
        <div className='flex min-w-0 items-center gap-3'>
          <div className='bg-primary/10 text-primary grid size-10 shrink-0 place-items-center rounded-full'>
            <Gift className='size-5' aria-hidden />
          </div>
          <div className='min-w-0 break-words'>
            <p className='font-semibold'>{t('Holiday draw')}</p>
            <p className='text-muted-foreground text-sm'>
              {today
                ? drawStatus(today, t)
                : festivalName(preview?.activity ?? '', t)}
            </p>
          </div>
        </div>
        {dialog}
      </CardContent>
    </Card>
  )
}
