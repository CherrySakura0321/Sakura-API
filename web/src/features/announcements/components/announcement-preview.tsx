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
import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'

import { Button } from '@/components/ui/button'
import { useAuthStore } from '@/stores/auth-store'

import { useAnnouncementInbox } from '../hooks/use-announcement-inbox'
import { announcementTime, announcementTitle } from '../lib/presentation'

export function AnnouncementPreview() {
  const { t } = useTranslation()
  const userId = useAuthStore((state) => state.auth.user?.id)
  const inbox = useAnnouncementInbox()
  if (userId === undefined) return null

  return (
    <div className='border-b px-1 py-2'>
      {inbox.isError && (
        <p className='text-muted-foreground px-2 pb-2 text-sm'>
          {t('Could not load or save announcements')}
        </p>
      )}
      {inbox.data?.items.slice(0, 3).map((item) => (
        <Link
          key={item.id}
          to='/announcements'
          search={{ announcement: item.id }}
          className='hover:bg-muted focus-visible:ring-ring block rounded-md px-2 py-2 text-sm outline-none focus-visible:ring-2'
        >
          <span className='flex items-baseline gap-2'>
            <span className='min-w-0 grow truncate font-medium'>
              {announcementTitle(item, t)}
            </span>
            {!item.read_at && (
              <span className='text-muted-foreground shrink-0 text-xs'>
                {t('Unread')}
              </span>
            )}
          </span>
          <time className='text-muted-foreground text-xs'>
            {announcementTime(item)}
          </time>
        </Link>
      ))}
      <Button
        variant='link'
        size='sm'
        nativeButton={false}
        render={<Link to='/announcements' />}
      >
        {t('Open announcement center')}
      </Button>
    </div>
  )
}
