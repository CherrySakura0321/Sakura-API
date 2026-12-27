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
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import type { TFunction } from 'i18next'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

import { ConfirmDialog } from '@/components/confirm-dialog'
import {
  StaticDataTable,
  type StaticDataTableColumn,
} from '@/components/data-table'
import { EmptyState } from '@/components/empty-state'
import { ErrorState } from '@/components/error-state'
import { LoadingState } from '@/components/loading-state'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Card } from '@/components/ui/card'
import { toIntlLocale } from '@/i18n/languages'
import { formatNumber } from '@/lib/format'
import { useAuthStore } from '@/stores/auth-store'

import {
  announcementHistoryKey,
  getAnnouncementHistory,
  retryAnnouncement,
} from '../api'
import { announcementTime, announcementTitle } from '../lib/presentation'
import type { AnnouncementHistoryItem } from '../types'
import { AnnouncementDetails } from './announcement-content'
import { AnnouncementPagination } from './announcement-pagination'

function audienceLabel(row: AnnouncementHistoryItem, t: TFunction): string {
  if (row.audience === 'members') return t('Selected members')
  if (row.audience === 'group') {
    return `${t('Subscribers')} · ${row.viewer_group ?? ''}`
  }
  return t('All enabled accounts')
}

function deliveryReason(reason: string, t: TFunction): string {
  switch (reason) {
    case 'inactive':
      return t('The recipient’s account is unavailable')
    case 'admin_announcements_off':
      return t('Admin announcement reminders are off')
    case 'model_updates_off':
      return t('The member has not subscribed to this type of model update')
    case 'enabled_after_publication':
      return t('Reminders were turned on after the announcement')
    case 'member_group_changed':
      return t('The member moved to another group')
    case 'model_group_unavailable':
      return t('The member can no longer use this model group')
    case 'site_only':
      return t('Only on the site')
    case 'no_destination':
      return t('No address for reminders')
    case 'no_email_address':
      return t('The member has no email address')
    case 'no_reminder_address':
      return t('No address for the chosen reminder method')
    case 'invalid_destination':
      return t('Reminder address is invalid')
    case 'invalid_email':
      return t('Email address is invalid')
    case 'invalid_content':
      return t('The announcement could not be read')
    case 'email_configuration':
      return t('Email sending is not set up')
    case 'provider_rejected':
      return t('The email or reminder service rejected the message')
    case 'interrupted':
    case 'unconfirmed':
      return t('Could not confirm whether the reminder was sent')
    case 'rate_limited':
      return t('Too many reminders in a short time')
    case 'account_lookup':
      return t('Could not check the recipient’s account')
    case 'rate_limit_unavailable':
      return t('Could not check how many reminders were sent')
    case 'preference_or_access':
    default:
      return t('Reason not recorded')
  }
}

function DeliveryProgress(props: { item: AnnouncementHistoryItem }) {
  const { t, i18n } = useTranslation()
  const locale = toIntlLocale(i18n.resolvedLanguage || i18n.language)
  const row = props.item
  if (!row.external) {
    return (
      <span className='text-muted-foreground text-sm'>
        {t('Only on the site')}
      </span>
    )
  }
  const pending = (row.delivery.pending ?? 0) + (row.delivery.sending ?? 0)
  const counts = [
    [t('Pending'), pending],
    [t('Sent'), row.delivery.sent ?? 0],
    [t('Skipped'), row.delivery.skipped ?? 0],
    [t('Failed'), row.delivery.failed ?? 0],
    [t('Send unconfirmed'), row.delivery.uncertain ?? 0],
  ] as const
  return (
    <div className='min-w-0 space-y-1.5'>
      {!row.expanded && (
        <p className='text-muted-foreground text-xs'>
          {t('Counting recipients')}
        </p>
      )}
      <div className='flex flex-wrap gap-1.5'>
        {counts.map(([label, value]) => (
          <Badge key={label} variant='outline'>
            {label} {formatNumber(value, locale)}
          </Badge>
        ))}
      </div>
      {Object.entries(row.failure_reasons).map(([reason, count]) => (
        <p key={reason} className='text-muted-foreground text-xs'>
          {deliveryReason(reason, t)} · {formatNumber(count, locale)}
        </p>
      ))}
    </div>
  )
}

export function AnnouncementHistory() {
  const { t, i18n } = useTranslation()
  const locale = toIntlLocale(i18n.resolvedLanguage || i18n.language)
  const actor = useAuthStore((state) => state.auth.user?.id)
  const session = useAuthStore((state) => state.auth.session?.sid)
  const client = useQueryClient()
  const [pages, setPages] = useState([0])
  const [selected, select] = useState<AnnouncementHistoryItem | null>(null)
  const [retryTarget, setRetryTarget] =
    useState<AnnouncementHistoryItem | null>(null)
  const before = pages.at(-1) ?? 0
  const history = useQuery({
    queryKey: [...announcementHistoryKey, actor, session, before],
    queryFn: ({ signal }) => getAnnouncementHistory(before, signal, session),
    refetchInterval: (query) =>
      query.state.data?.items.some(
        (item) =>
          !item.expanded || item.delivery.pending || item.delivery.sending
      )
        ? 30_000
        : false,
    meta: { errorToast: false },
  })
  const retry = useMutation({
    mutationFn: (id: number) => retryAnnouncement(id, session),
    onSuccess: ({ queued }) => {
      setRetryTarget(null)
      void client.invalidateQueries({ queryKey: announcementHistoryKey })
      toast.success(
        t('Will retry reminders ({{amount}})', {
          amount: formatNumber(queued, locale),
        })
      )
    },
  })
  if (history.isPending) return <LoadingState />
  if (history.isError) {
    return (
      <ErrorState
        title={t('Could not load announcements')}
        onRetry={() => void history.refetch()}
      />
    )
  }
  const items = history.data.items
  const actions = (row: AnnouncementHistoryItem) => (
    <div className='flex flex-wrap gap-1'>
      <Button size='sm' variant='ghost' onClick={() => select(row)}>
        {t('Details')}
      </Button>
      {row.retryable > 0 && (
        <Button size='sm' variant='outline' onClick={() => setRetryTarget(row)}>
          {t('Retry failed reminders')}
        </Button>
      )}
    </div>
  )
  const title = (row: AnnouncementHistoryItem) => (
    <div className='space-y-1'>
      <p className='font-medium break-words'>{announcementTitle(row, t)}</p>
      <p className='text-muted-foreground text-xs'>
        {announcementTime(row)} ·{' '}
        {row.actor_id
          ? t('Posted by user #{{amount}}', {
              amount: formatNumber(row.actor_id, locale),
            })
          : t('Automatic')}
      </p>
    </div>
  )
  const audience = (row: AnnouncementHistoryItem) => (
    <p className='text-muted-foreground text-sm break-words'>
      {audienceLabel(row, t)} · {formatNumber(row.audience_count, locale)}
    </p>
  )
  const columns: StaticDataTableColumn<AnnouncementHistoryItem>[] = [
    {
      id: 'title',
      header: t('Announcement'),
      cell: title,
      cellClassName: 'w-1/3 whitespace-normal',
    },
    {
      id: 'audience',
      header: t('Announcement recipients'),
      cell: audience,
      cellClassName: 'w-1/5 whitespace-normal',
    },
    {
      id: 'delivery',
      header: t('Email and other reminders'),
      cell: (row) => <DeliveryProgress item={row} />,
      cellClassName: 'whitespace-normal',
    },
    { id: 'actions', header: t('Actions'), cell: actions },
  ]
  return (
    <div className='space-y-4'>
      {items.length === 0 && <EmptyState title={t('No announcements yet')} />}
      {items.length > 0 && (
        <>
          <StaticDataTable
            data={items}
            columns={columns}
            getRowKey={(row) => row.id}
            className='hidden lg:block'
          />
          <div className='grid gap-3 lg:hidden'>
            {items.map((row) => (
              <Card key={row.id} className='gap-3 p-4'>
                {title(row)}
                {audience(row)}
                <DeliveryProgress item={row} />
                {actions(row)}
              </Card>
            ))}
          </div>
        </>
      )}
      <AnnouncementPagination
        hasNewer={pages.length > 1}
        hasOlder={Boolean(history.data.next)}
        onNewer={() => setPages((values) => values.slice(0, -1))}
        onOlder={() => setPages((values) => [...values, history.data.next])}
      />
      {selected && (
        <AnnouncementDetails item={selected} onClose={() => select(null)} />
      )}
      {retryTarget && (
        <ConfirmDialog
          open
          onOpenChange={(open) => {
            if (!open && !retry.isPending) setRetryTarget(null)
          }}
          title={t('Retry failed reminders')}
          desc={t('Try the failed reminders again (up to {{amount}})?', {
            amount: formatNumber(retryTarget.retryable, locale),
          })}
          confirmText={t('Retry')}
          handleConfirm={() => retry.mutate(retryTarget.id)}
          isLoading={retry.isPending}
        />
      )}
    </div>
  )
}
