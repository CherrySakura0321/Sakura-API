import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useId, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

import { Dialog } from '@/components/dialog'
import { SectionPageLayout } from '@/components/layout'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/ui/tabs'
import { toIntlLocale } from '@/i18n/languages'
import { formatQuotaWithCurrency } from '@/lib/currency'
import { formatNumber } from '@/lib/format'
import { handleServerError } from '@/lib/handle-server-error'
import { useAuthStore } from '@/stores/auth-store'

import {
  controlLottery,
  enableLottery,
  getAdminLottery,
  getAdminLotteryHistory,
  getLotteryVersions,
  lotteryKey,
} from './api'
import {
  LotteryChoice,
  LotteryConfigEditor,
  LotteryInput,
} from './config-editor'
import {
  currentLanguage,
  drawProbability,
  drawTime,
  festivalName,
} from './presentation'
import { LotteryPages, LotteryRecords } from './records'
import {
  FESTIVALS,
  type AdminSettings,
  type Config,
  type HistoryFilters,
  type Version,
} from './types'

function LotteryControlPanel({
  settings,
  openPrizePools,
}: {
  settings: AdminSettings
  openPrizePools: () => void
}) {
  const { t, i18n } = useTranslation()
  const client = useQueryClient()
  const [pool, setPool] = useState(
    settings.manual_pool || settings.pools[0]?.id || ''
  )
  const [end, setEnd] = useState('')
  const language = currentLanguage(i18n)
  const needsPrizePool = !settings.enabled && settings.active_version === 0
  const prizePoolHint = useId()
  function update(next: AdminSettings) {
    client.setQueryData([...lotteryKey, 'admin'], next)
    void client.invalidateQueries({ queryKey: lotteryKey })
  }
  const control = useMutation({
    mutationFn: (action: 'open' | 'pause') =>
      controlLottery({
        action,
        revision: settings.revision,
        pool_id: pool,
        until: action === 'open' && end ? Date.parse(`${end}+08:00`) / 1000 : 0,
      }),
    onSuccess: (next) => {
      update(next)
      setEnd('')
      toast.success(
        next.manual_pool ? t('Manual draw is open') : t('Draw paused for today')
      )
    },
    onError: (error) => handleServerError(error),
  })
  const enabled = useMutation({
    mutationFn: () => enableLottery(settings.revision, !settings.enabled),
    onSuccess: update,
    onError: (error) => handleServerError(error),
  })
  return (
    <div className='grid gap-4'>
      <Card>
        <CardHeader>
          <CardTitle>{t('Holiday draw')}</CardTitle>
        </CardHeader>
        <CardContent className='flex flex-wrap items-center gap-3'>
          <p className='text-sm'>
            {settings.enabled ? t('Draws enabled') : t('Draws disabled')}
          </p>
          {settings.draft && (
            <Button
              variant={settings.enabled ? 'outline' : 'default'}
              disabled={enabled.isPending || needsPrizePool}
              aria-describedby={needsPrizePool ? prizePoolHint : undefined}
              onClick={() => enabled.mutate()}
            >
              {settings.enabled ? t('Turn off draws') : t('Turn on draws')}
            </Button>
          )}
          {settings.draft && needsPrizePool && (
            <div className='flex basis-full flex-wrap items-center gap-x-2 gap-y-1'>
              <p id={prizePoolHint} className='text-muted-foreground text-sm'>
                {t('Save a prize pool before turning on the draw')}
              </p>
              <Button
                variant='link'
                className='h-auto p-0'
                onClick={openPrizePools}
              >
                {t('Go to prize pools')}
              </Button>
            </div>
          )}
          {settings.pending_day && (
            <p className='text-muted-foreground text-sm'>
              {t('New settings take effect on {{date}}', {
                date: settings.pending_day,
              })}
            </p>
          )}
        </CardContent>
      </Card>
      <Card>
        <CardHeader>
          <CardTitle>{t('Manual draw')}</CardTitle>
        </CardHeader>
        <CardContent className='space-y-3'>
          {settings.manual_until > 0 && (
            <p className='text-sm'>
              {t('Open until {{date}} Beijing time', {
                date: drawTime(settings.manual_until, language),
              })}
            </p>
          )}
          {settings.paused_day === settings.today && !settings.manual_pool && (
            <p className='text-sm'>{t('Draw paused for today')}</p>
          )}
          <div className='grid gap-3 sm:grid-cols-2'>
            <LotteryChoice
              label={t('Prize pool')}
              value={pool}
              options={settings.pools.map(({ id, name }) => ({
                value: id,
                label: name,
              }))}
              onChange={setPool}
            />
            <LotteryInput
              label={t('End time (Beijing)')}
              type='datetime-local'
              value={end}
              onChange={(e) => setEnd(e.target.value)}
            />
          </div>
          <div className='flex flex-wrap gap-2'>
            <Button
              disabled={
                !settings.enabled ||
                !pool ||
                control.isPending ||
                (!!end && !Number.isFinite(Date.parse(`${end}+08:00`)))
              }
              onClick={() => control.mutate('open')}
            >
              {settings.manual_pool ? t('Update manual draw') : t('Open draw')}
            </Button>
            <Button
              variant='outline'
              disabled={
                !settings.enabled ||
                control.isPending ||
                (!!settings.paused_day &&
                  settings.paused_day === settings.today &&
                  !settings.manual_pool)
              }
              onClick={() => control.mutate('pause')}
            >
              {t('Pause for today')}
            </Button>
          </div>
        </CardContent>
      </Card>
    </div>
  )
}

function LotteryAdminHistory({ today }: { today: string }) {
  const { t, i18n } = useTranslation()
  const [draft, setDraft] = useState<HistoryFilters>({
    day: today,
    activity: '',
    prize: '',
    user: '',
  })
  const [filter, setFilter] = useState(draft)
  const [page, setPage] = useState(1)
  const records = useQuery({
    queryKey: [...lotteryKey, 'admin-history', page, filter],
    queryFn: () => getAdminLotteryHistory(page, filter),
  })
  const manual = new Set(
    (records.data?.page.items ?? [])
      .map((row) => row.activity)
      .filter((activity) => activity.startsWith('manual-'))
  )
  if (draft.activity.startsWith('manual-')) manual.add(draft.activity)
  const locale = toIntlLocale(currentLanguage(i18n))
  const stats = records.data?.stats
  const totalBalance = Number(stats?.balance ?? 0)
  return (
    <Card>
      <CardHeader>
        <CardTitle>{t('Draw records')}</CardTitle>
      </CardHeader>
      <CardContent className='space-y-4'>
        <form
          className='grid items-end gap-3 sm:grid-cols-2 lg:grid-cols-[1fr_1fr_1fr_1fr_auto]'
          onSubmit={(event) => {
            event.preventDefault()
            setFilter({ ...draft })
            setPage(1)
          }}
        >
          <LotteryInput
            label={t('Date')}
            type='date'
            required
            value={draft.day}
            onChange={(e) => setDraft({ ...draft, day: e.target.value })}
          />
          <LotteryChoice
            label={t('Activity')}
            value={draft.activity}
            options={[
              { value: '', label: t('All activities') },
              { value: 'manual', label: t('Manual draw') },
              ...Array.from(manual, (value) => ({
                value,
                label: festivalName(value, t, true),
              })),
              ...FESTIVALS.map(([value, title]) => ({
                value,
                label: t(title),
              })),
            ]}
            onChange={(activity) => setDraft({ ...draft, activity })}
          />
          <LotteryInput
            label={t('Username or user ID')}
            value={draft.user}
            onChange={(e) => setDraft({ ...draft, user: e.target.value })}
          />
          <LotteryInput
            label={t('Prize name')}
            value={draft.prize}
            onChange={(e) => setDraft({ ...draft, prize: e.target.value })}
          />
          <Button type='submit'>{t('Search')}</Button>
        </form>
        {stats && (
          <dl className='bg-muted/45 grid gap-3 rounded-lg p-3 text-sm sm:grid-cols-3'>
            <div>
              <dt className='text-muted-foreground'>{t('Participants')}</dt>
              <dd className='font-semibold'>
                {formatNumber(stats.participants, locale)}
              </dd>
            </div>
            <div>
              <dt className='text-muted-foreground'>{t('Balance sent')}</dt>
              <dd className='font-semibold'>
                {Number.isSafeInteger(totalBalance)
                  ? formatQuotaWithCurrency(totalBalance, { locale })
                  : t('{{amount}} quota', {
                      amount: new Intl.NumberFormat(locale).format(
                        BigInt(stats.balance)
                      ),
                    })}
              </dd>
            </div>
            <div>
              <dt className='text-muted-foreground'>
                {t('Subscriptions sent')}
              </dt>
              <dd className='font-semibold'>
                {formatNumber(stats.subscriptions, locale)}
              </dd>
            </div>
          </dl>
        )}
        {records.isPending && (
          <p className='text-muted-foreground text-sm'>{t('Loading...')}</p>
        )}
        {records.data && (
          <LotteryRecords records={records.data.page.items} admin />
        )}
        <LotteryPages
          page={page}
          result={records.data?.page}
          setPage={setPage}
        />
      </CardContent>
    </Card>
  )
}

function lotteryVersionConfig(version: Version): Config | null {
  return version.config ? (JSON.parse(version.config) as Config) : null
}

function LotteryVersions() {
  const { t, i18n } = useTranslation()
  const [page, setPage] = useState(1)
  const versions = useQuery({
    queryKey: [...lotteryKey, 'versions', page],
    queryFn: () => getLotteryVersions(page),
  })
  const language = currentLanguage(i18n)
  const actions: Record<string, string> = {
    settings: t('Draw settings saved'),
    enable: t('Draws enabled'),
    disable: t('Draws disabled'),
    open: t('Manual draw is open'),
    pause: t('Draw paused for today'),
  }
  return (
    <Card>
      <CardHeader>
        <CardTitle>{t('Draw settings history')}</CardTitle>
      </CardHeader>
      <CardContent className='space-y-3'>
        {!versions.data?.items?.length && (
          <p className='text-muted-foreground text-sm'>
            {versions.isPending ? t('Loading...') : t('No changes yet')}
          </p>
        )}
        <ul className='divide-border divide-y'>
          {versions.data?.items?.map((version) => {
            const config = lotteryVersionConfig(version)
            return (
              <li
                key={version.id}
                className='flex flex-wrap items-center justify-between gap-2 py-3 text-sm'
              >
                <div>
                  <p>{actions[version.action]}</p>
                  <p className='text-muted-foreground'>
                    {t('Pool version {{version}}', { version: version.id })} ·{' '}
                    {drawTime(version.created_at, language)} ·{' '}
                    {t('Operator ID {{id}}', { id: version.actor_id })}
                  </p>
                </div>
                {config && (
                  <Dialog
                    title={t('Pool version {{version}}', {
                      version: version.id,
                    })}
                    trigger={
                      <Button variant='outline' size='sm'>
                        {t('Details')}
                      </Button>
                    }
                  >
                    <p className='mb-3 text-sm'>
                      {(config.festivals ?? [])
                        .map((festival) => festivalName(festival, t))
                        .join(' · ')}
                    </p>
                    <div className='grid gap-3'>
                      {config.pools.map((pool) => (
                        <div
                          key={pool.id}
                          className='border-border rounded-md border p-3 text-sm'
                        >
                          <p className='font-medium'>{pool.name}</p>
                          <ul className='mt-2 space-y-1'>
                            {pool.prizes.map((prize) => (
                              <li
                                className='flex justify-between gap-2'
                                key={prize.id}
                              >
                                <span>{prize.name}</span>
                                <span>
                                  {drawProbability(prize.weight, language)}
                                </span>
                              </li>
                            ))}
                          </ul>
                        </div>
                      ))}
                    </div>
                  </Dialog>
                )}
              </li>
            )
          })}
        </ul>
        <LotteryPages page={page} result={versions.data} setPage={setPage} />
      </CardContent>
    </Card>
  )
}

export function LotteryManagement() {
  const { t } = useTranslation()
  const session = useAuthStore((state) => state.auth.session?.sid)
  const [tab, setTab] = useState('activity')
  const prizePoolsTab = useRef<HTMLButtonElement>(null)
  const settings = useQuery({
    queryKey: [...lotteryKey, 'admin'],
    queryFn: getAdminLottery,
  })
  const current = settings.data
  const activeTab =
    !current?.draft && (tab === 'settings' || tab === 'versions')
      ? 'activity'
      : tab

  function openPrizePools() {
    setTab('settings')
    prizePoolsTab.current?.focus()
  }

  return (
    <SectionPageLayout>
      <SectionPageLayout.Title>{t('Draw management')}</SectionPageLayout.Title>
      <SectionPageLayout.Content>
        {current && (
          <Tabs value={activeTab} onValueChange={setTab}>
            <TabsList className='max-w-full flex-wrap justify-start group-data-horizontal/tabs:h-auto'>
              <TabsTrigger value='activity'>{t('Activity')}</TabsTrigger>
              <TabsTrigger value='records'>{t('Draw records')}</TabsTrigger>
              {current.draft && (
                <TabsTrigger ref={prizePoolsTab} value='settings'>
                  {t('Prize pools')}
                </TabsTrigger>
              )}
              {current.draft && (
                <TabsTrigger value='versions'>
                  {t('Draw settings history')}
                </TabsTrigger>
              )}
            </TabsList>
            <TabsContent value='activity' className='mt-4'>
              <LotteryControlPanel
                key={current.revision}
                settings={current}
                openPrizePools={openPrizePools}
              />
            </TabsContent>
            <TabsContent value='records' className='mt-4'>
              <LotteryAdminHistory today={current.today} />
            </TabsContent>
            {current.draft && (
              <TabsContent value='settings' className='mt-4' keepMounted>
                <LotteryConfigEditor
                  key={session}
                  session={session}
                  config={current.draft}
                  version={current.pending_version || current.active_version}
                  revision={current.revision}
                  startsTomorrow={current.active_version !== 0}
                />
              </TabsContent>
            )}
            {current.draft && (
              <TabsContent value='versions' className='mt-4'>
                <LotteryVersions />
              </TabsContent>
            )}
          </Tabs>
        )}
        {settings.isPending && (
          <p className='text-muted-foreground text-sm'>{t('Loading...')}</p>
        )}
        {!current && settings.isError && (
          <Button variant='outline' onClick={() => void settings.refetch()}>
            {t('Try again')}
          </Button>
        )}
      </SectionPageLayout.Content>
    </SectionPageLayout>
  )
}
