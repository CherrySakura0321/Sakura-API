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
import { getRouteApi, Link } from '@tanstack/react-router'
import { Bell } from 'lucide-react'
import { useEffect, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'

import { EmptyState } from '@/components/empty-state'
import { ErrorState } from '@/components/error-state'
import { Main } from '@/components/layout'
import { LoadingState } from '@/components/loading-state'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Card } from '@/components/ui/card'
import { AnnouncementsPanel } from '@/features/dashboard/components/overview/announcements-panel'

import { AnnouncementDetails } from './components/announcement-content'
import { AnnouncementPagination } from './components/announcement-pagination'
import {
  useAnnouncementInbox,
  useReadAnnouncement,
} from './hooks/use-announcement-inbox'
import { announcementTime, announcementTitle } from './lib/presentation'

const route = getRouteApi('/_authenticated/announcements/')

export function AnnouncementInboxPage() {
  const { t } = useTranslation()
  const search = route.useSearch()
  const navigate = route.useNavigate()
  const [pages, setPages] = useState([0])
  const before = pages.at(-1) ?? 0
  const inbox = useAnnouncementInbox(before)
  const read = useReadAnnouncement()
  const markRead = read.mutate
  const selected = inbox.data?.items.find(
    (item) => item.id === search.announcement
  )
  const attempted = useRef<number | undefined>(undefined)
  const selectionID = selected?.id
  const readAt = selected?.read_at

  useEffect(() => {
    if (!selectionID) {
      attempted.current = undefined
    } else if (!readAt && attempted.current !== selectionID) {
      attempted.current = selectionID
      markRead(selectionID)
    }
  }, [selectionID, readAt, markRead])

  function closeDetails() {
    read.reset()
    void navigate({ search: {}, replace: true })
  }

  return (
    <Main>
      <div className='min-h-0 flex-1 overflow-auto px-3 py-4 sm:px-6 sm:py-6'>
        <div className='mx-auto flex max-w-4xl flex-col gap-5'>
          <header className='flex flex-wrap items-start justify-between gap-3'>
            <h1 className='text-2xl font-semibold'>
              {t('Announcement center')}
            </h1>
            <Button
              variant='outline'
              size='sm'
              nativeButton={false}
              render={<Link to='/profile' />}
            >
              {t('Manage notification preferences')}
            </Button>
          </header>
          {inbox.isPending && <LoadingState />}
          {inbox.isError && (
            <ErrorState
              title={t('Could not load or save announcements')}
              onRetry={() => void inbox.refetch()}
            />
          )}
          {inbox.data && (
            <>
              {!inbox.data.items.length ? (
                <EmptyState
                  icon={Bell}
                  title={t('No announcements at this time')}
                />
              ) : (
                <Card className='gap-0 divide-y py-0'>
                  {inbox.data.items.map((item) => (
                    <Button
                      key={item.id}
                      variant='ghost'
                      className='h-auto w-full justify-between gap-3 rounded-none px-4 py-3 text-start whitespace-normal first:rounded-t-lg last:rounded-b-lg'
                      onClick={() => {
                        read.reset()
                        void navigate({
                          search: { announcement: item.id },
                          replace: true,
                        })
                      }}
                    >
                      <span className='min-w-0 flex-1'>
                        <span className='block font-medium break-words'>
                          {announcementTitle(item, t)}
                        </span>
                        <time className='text-muted-foreground text-xs'>
                          {announcementTime(item)}
                        </time>
                      </span>
                      {!item.read_at && (
                        <Badge variant='secondary'>{t('Unread')}</Badge>
                      )}
                    </Button>
                  ))}
                </Card>
              )}
              <AnnouncementPagination
                hasNewer={pages.length > 1}
                hasOlder={Boolean(inbox.data.next)}
                onNewer={() => {
                  closeDetails()
                  setPages((values) => values.slice(0, -1))
                }}
                onOlder={() => {
                  const next = inbox.data.next
                  closeDetails()
                  setPages((values) => [...values, next])
                }}
              />
            </>
          )}
          <AnnouncementsPanel legacyOnly />
        </div>
      </div>
      {selected && (
        <AnnouncementDetails
          item={selected}
          onClose={closeDetails}
          action={
            read.isError && !selected.read_at ? (
              <Button
                variant='outline'
                size='sm'
                onClick={() => markRead(selected.id)}
              >
                {t('Mark as read')}
              </Button>
            ) : undefined
          }
        />
      )}
    </Main>
  )
}
