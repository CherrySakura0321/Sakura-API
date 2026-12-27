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
import { useState } from 'react'
import { useTranslation } from 'react-i18next'

import { Main } from '@/components/layout'
import { Button } from '@/components/ui/button'
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/ui/tabs'
import { ROLE } from '@/lib/roles'
import { useAuthStore } from '@/stores/auth-store'

import { AnnouncementComposer } from './components/announcement-composer'
import { AnnouncementHistory } from './components/announcement-history'

export function AnnouncementManagement() {
  const session = useAuthStore((state) => state.auth.session?.sid)
  return <AnnouncementManagementLayout key={session} />
}

function AnnouncementManagementLayout() {
  const { t } = useTranslation()
  const [tab, setTab] = useState<string>('compose')
  const role = useAuthStore((state) => state.auth.user?.role ?? 0)
  return (
    <Main>
      <div className='min-h-0 flex-1 overflow-auto px-3 py-4 sm:px-6 sm:py-6'>
        <div className='mx-auto max-w-6xl space-y-5'>
          <header className='flex flex-wrap items-start justify-between gap-3'>
            <h1 className='text-2xl font-semibold'>
              {t('Announcement management')}
            </h1>
            {role >= ROLE.SUPER_ADMIN && (
              <Button
                nativeButton={false}
                variant='outline'
                size='sm'
                render={
                  <Link
                    to='/system-settings/content/$section'
                    params={{ section: 'announcements' }}
                  />
                }
              >
                {t('Public announcement settings')}
              </Button>
            )}
          </header>
          <Tabs value={tab} onValueChange={setTab}>
            <TabsList className='mb-3'>
              <TabsTrigger value='compose'>{t('Compose')}</TabsTrigger>
              <TabsTrigger value='history'>
                {t('Announcement history')}
              </TabsTrigger>
            </TabsList>
            <TabsContent value='compose' className='max-w-3xl' keepMounted>
              <AnnouncementComposer onPublished={() => setTab('history')} />
            </TabsContent>
            <TabsContent value='history'>
              <AnnouncementHistory />
            </TabsContent>
          </Tabs>
        </div>
      </div>
    </Main>
  )
}
