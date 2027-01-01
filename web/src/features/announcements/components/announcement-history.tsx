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
import { Button } from '@/components/ui/button'
import { Card } from '@/components/ui/card'
import { toIntlLocale } from '@/i18n/languages'
import { formatNumber } from '@/lib/format'
import { useAuthStore } from '@/stores/auth-store'

import {
  announcementHistoryKey,
  getAnnouncementHistory,
  getAnnouncementRecipients,
  retryAnnouncement,
} from '../api'
import { announcementTime, announcementTitle } from '../lib/presentation'
import type { AnnouncementHistoryItem, AnnouncementIdentity } from '../types'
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

function identity(
  person: AnnouncementIdentity | null | undefined,
  id: number,
  t: TFunction
) {
  const name = person?.display_name?.trim()
  const username = person?.username
  const label =
    name && username && name !== username
      ? `${name} (@${username})`
      : name || username || t('Account deleted or unavailable')
  return `${label} #${id}`
}

function publisher(row: AnnouncementHistoryItem, t: TFunction) {
  if (row.actor_id) {
    return t('Posted by {{name}}', {
      name: identity(row.actor, row.actor_id, t),
    })
  }
  return row.kind === 'manual' ? t('Not recorded') : t('Automatic')
}

function statusLabel(state: string, t: TFunction) {
  switch (state) {
    case 'pending':
      return t('Pending')
    case 'sending':
      return t('Sending...')
    case 'sent':
      return t('Sent')
    case 'skipped':
      return t('Skipped')
    case 'failed':
      return t('Failed')
    case 'uncertain':
      return t('Send unconfirmed')
    case 'in_app':
      return t('Only on the site')
    default:
      return t('Unknown')
  }
}

function methodLabel(channel: string, t: TFunction) {
  switch (channel) {
    case 'email':
      return t('Email')
    case 'webhook':
      return 'Webhook'
    case 'bark':
      return 'Bark'
    case 'gotify':
      return 'Gotify'
    default:
      return t('Not recorded')
  }
}

function DeliveryProgress({
  item: row,
  onSelect,
  active,
}: {
  item: AnnouncementHistoryItem
  onSelect: (state: string) => void
  active?: string
}) {
  const { t, i18n } = useTranslation()
  const locale = toIntlLocale(i18n.resolvedLanguage || i18n.language)
  const counts = row.external
    ? ['pending', 'sent', 'skipped', 'failed', 'uncertain']
    : []
  if (active !== undefined) counts.unshift('')
  if (!row.external && active === undefined) {
    return (
      <span className='text-muted-foreground text-sm'>
        {t('Only on the site')}
      </span>
    )
  }
  return (
    <div className='min-w-0 space-y-1.5'>
      {!row.expanded && (
        <p className='text-muted-foreground text-xs'>
          {t('Counting recipients')}
        </p>
      )}
      <div className='flex flex-wrap gap-1.5'>
        {counts.map((state) => {
          let value = row.delivery[state] ?? 0
          if (state === 'pending') value += row.delivery.sending ?? 0
          if (!state) value = row.audience_count
          return (
            <Button
              key={state}
              size='sm'
              variant={active === state ? 'default' : 'outline'}
              aria-pressed={active === undefined ? undefined : active === state}
              className='h-auto min-h-7 rounded-full px-2.5 py-1 text-xs'
              onClick={() => onSelect(state)}
            >
              {state ? statusLabel(state, t) : t('All')}{' '}
              {formatNumber(value, locale)}
            </Button>
          )
        })}
      </div>
      {active === undefined &&
        Object.entries(row.failure_reasons).map(([reason, count]) => (
          <p key={reason} className='text-muted-foreground text-xs'>
            {deliveryReason(reason, t)} · {formatNumber(count, locale)}
          </p>
        ))}
    </div>
  )
}

function RecipientList({
  row,
  initial,
}: {
  row: AnnouncementHistoryItem
  initial: string
}) {
  const { t } = useTranslation()
  const actor = useAuthStore((s) => s.auth.user?.id)
  const session = useAuthStore((s) => s.auth.session?.sid)
  const [state, setState] = useState(initial)
  const [pages, setPages] = useState([0])
  const before = pages.at(-1) ?? 0
  const query = useQuery({
    queryKey: [
      ...announcementHistoryKey,
      actor,
      session,
      'recipients',
      row.id,
      state,
      before,
    ],
    queryFn: ({ signal }) =>
      getAnnouncementRecipients(row.id, state, before, signal, session),
    gcTime: 0,
    refetchInterval:
      !row.expanded || row.delivery.pending || row.delivery.sending
        ? 30000
        : false,
    meta: { errorToast: false },
  })
  const page = query.data
  const recorded = Object.values(row.delivery).reduce((sum, n) => sum + n, 0)
  return (
    <section className='mb-4 space-y-3 border-b pb-4 text-sm'>
      <div className='flex flex-wrap justify-between gap-2'>
        <h3 className='font-semibold'>
          {t('Announcement recipients')} · {audienceLabel(row, t)}
        </h3>
        <span className='text-muted-foreground wrap-anywhere'>
          {publisher(row, t)}
        </span>
      </div>
      <DeliveryProgress
        item={row}
        active={state}
        onSelect={(value) => {
          setState(value)
          setPages([0])
        }}
      />
      {row.external && (
        <p className='text-muted-foreground text-xs'>
          {t(
            'Sent does not confirm receipt. Read status applies only to the site.'
          )}
        </p>
      )}
      {row.expanded &&
        (recorded !== row.audience_count ||
          (!row.external && row.audience === 'all' && recorded === 0)) && (
          <p className='text-muted-foreground text-xs'>
            {t(
              'Only saved records are shown. The original recipient list may be incomplete.'
            )}
          </p>
        )}
      {query.isPending && <LoadingState />}
      {query.isError && (
        <ErrorState
          title={t('Could not load announcements')}
          onRetry={() => void query.refetch()}
        />
      )}
      {page && !page.items.length && <EmptyState title={t('No records')} />}
      {page && (
        <>
          <ul className='divide-y'>
            {page.items.map((r) => (
              <li
                key={r.user_id}
                className='grid gap-x-3 gap-y-1 py-2 wrap-anywhere sm:grid-cols-[minmax(0,1fr)_minmax(0,1fr)]'
              >
                <div>
                  <p className='font-medium'>
                    {identity(r.member, r.user_id, t)}
                  </p>
                  <p className='text-muted-foreground text-xs'>
                    {r.read ? t('Read on site') : t('Unread on site')}
                  </p>
                </div>
                <div>
                  {row.external ? (
                    <p>
                      {t('External reminder')} · {methodLabel(r.channel, t)} ·{' '}
                      <span className='font-medium'>
                        {statusLabel(r.state, t)}
                      </span>
                    </p>
                  ) : (
                    t('Only on the site')
                  )}
                  {r.reason && (
                    <p className='text-muted-foreground text-xs'>
                      {deliveryReason(r.reason, t)}
                    </p>
                  )}
                </div>
              </li>
            ))}
          </ul>
          <AnnouncementPagination
            hasNewer={pages.length > 1}
            hasOlder={Boolean(page.next)}
            onNewer={() => setPages((p) => p.slice(0, -1))}
            onOlder={() => setPages((p) => [...p, page.next])}
          />
        </>
      )}
    </section>
  )
}

export function AnnouncementHistory() {
  const { t, i18n } = useTranslation()
  const locale = toIntlLocale(i18n.resolvedLanguage || i18n.language)
  const actor = useAuthStore((state) => state.auth.user?.id)
  const session = useAuthStore((state) => state.auth.session?.sid)
  const client = useQueryClient()
  const [pages, setPages] = useState([0])
  const [selected, select] = useState<{ id: number; state: string } | null>(
    null
  )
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
  const current = items.find((row) => row.id === selected?.id)
  const open = (row: AnnouncementHistoryItem, state = '') =>
    select({ id: row.id, state })
  const actions = (row: AnnouncementHistoryItem) => (
    <div className='flex flex-wrap gap-1'>
      <Button size='sm' variant='ghost' onClick={() => open(row)}>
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
        {announcementTime(row)} · {publisher(row, t)}
      </p>
    </div>
  )
  const audience = (row: AnnouncementHistoryItem) => (
    <Button
      variant='link'
      className='h-auto max-w-full justify-start p-0 text-left whitespace-normal'
      onClick={() => open(row)}
    >
      {audienceLabel(row, t)} · {formatNumber(row.audience_count, locale)}
    </Button>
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
      cell: (row) => (
        <DeliveryProgress item={row} onSelect={(state) => open(row, state)} />
      ),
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
                <DeliveryProgress
                  item={row}
                  onSelect={(state) => open(row, state)}
                />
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
      {selected && current && (
        <AnnouncementDetails
          item={current}
          recipients={<RecipientList row={current} initial={selected.state} />}
          onClose={() => select(null)}
        />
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
