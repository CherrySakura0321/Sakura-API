import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { ArrowDown, ArrowUp, Plus, Trash2 } from 'lucide-react'
import {
  useId,
  useMemo,
  useState,
  type ComponentProps,
  type ReactNode,
} from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'
import { useStore } from 'zustand'

import { Button } from '@/components/ui/button'
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
import { Checkbox } from '@/components/ui/checkbox'
import { Combobox } from '@/components/ui/combobox'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { getAdminPlans } from '@/features/subscriptions/api'
import { handleServerError } from '@/lib/handle-server-error'
import { requireServerSuccess } from '@/lib/server-error-message'

import { lotteryKey, saveLotteryConfig } from './api'
import {
  addPool,
  createLotteryDraftStore,
  newPool,
  newPrize,
  prepareDraft,
  type ConfigDraft,
  type PoolDraft,
  type PrizeDraft,
} from './draft'
import { parseLotteryPercent } from './presentation'
import { FESTIVALS, WEIGHT_TOTAL, type Config, type Prize } from './types'

type Choice = { label: string; value: string }

export function LotteryChoice(props: {
  label: string
  value: string
  options: Choice[]
  onChange: (value: string) => void
  actions?: ReactNode
}) {
  const id = useId()
  return (
    <div className='min-w-0 space-y-1.5'>
      <div className='flex min-w-0 items-center justify-between gap-1'>
        <Label htmlFor={id} className='min-w-0 leading-snug wrap-anywhere'>
          {props.label}
        </Label>
        {props.actions}
      </div>
      <Combobox
        id={id}
        options={props.options}
        value={props.value}
        onValueChange={(value) => props.onChange(value ?? '')}
        placeholder={props.label}
        className='w-full min-w-0'
      />
    </div>
  )
}

export function LotteryInput(
  props: ComponentProps<typeof Input> & { label: string }
) {
  const id = useId()
  const { label, ...input } = props
  return (
    <div className='min-w-0 space-y-1.5'>
      <Label htmlFor={id}>{label}</Label>
      <Input id={id} {...input} />
    </div>
  )
}

function PrizeEditor(props: {
  prize: PrizeDraft
  plans: Choice[]
  update: (change: Partial<PrizeDraft>) => void
  remove: () => void
}) {
  const { t } = useTranslation()
  const { prize, update } = props
  return (
    <div className='border-border space-y-3 rounded-lg border p-3'>
      <div className='grid items-end gap-3 sm:grid-cols-2 lg:grid-cols-[1.4fr_1fr_0.8fr_0.8fr_auto]'>
        <LotteryInput
          label={t('Prize name')}
          maxLength={100}
          value={prize.name}
          onChange={(e) => update({ name: e.target.value })}
        />
        <LotteryChoice
          label={t('Prize type')}
          value={prize.kind}
          options={[
            { value: 'balance', label: t('Balance') },
            { value: 'subscription', label: t('Subscription') },
            { value: 'none', label: t('No prize') },
          ]}
          onChange={(kind) => update({ kind: kind as Prize['kind'] })}
        />
        <LotteryInput
          label={t('Probability (%)')}
          inputMode='decimal'
          value={prize.percent}
          onChange={(e) => update({ percent: e.target.value })}
        />
        <LotteryInput
          label={t('Daily limit')}
          type='number'
          min={0}
          value={prize.daily_limit || ''}
          placeholder={t('Unlimited')}
          onChange={(e) => update({ daily_limit: Number(e.target.value) })}
        />
        <Button
          variant='ghost'
          size='icon'
          aria-label={t('Remove prize')}
          onClick={props.remove}
        >
          <Trash2 />
        </Button>
      </div>
      {prize.kind === 'balance' && (
        <LotteryInput
          label={t('Balance quota')}
          type='number'
          min={1}
          value={prize.quota || ''}
          onChange={(e) => update({ quota: Number(e.target.value) })}
        />
      )}
      {prize.kind === 'subscription' && (
        <div className='grid gap-3 sm:grid-cols-2 lg:grid-cols-3'>
          <LotteryChoice
            label={t('Subscription plan')}
            value={String(prize.plan_id || '')}
            options={props.plans}
            onChange={(value) => update({ plan_id: Number(value) })}
          />
          <LotteryChoice
            label={t('If the subscription cannot be issued')}
            value={prize.conflict}
            options={[
              { value: 'renew', label: t('Try extending, then give balance') },
              { value: 'balance', label: t('Give balance') },
              { value: 'redistribute', label: t('Move odds to other prizes') },
              { value: 'none', label: t('No prize') },
            ]}
            onChange={(value) => update({ conflict: value as ConflictChoice })}
          />
          {(prize.conflict === 'renew' || prize.conflict === 'balance') && (
            <LotteryInput
              label={t('Replacement balance quota')}
              type='number'
              min={1}
              value={prize.compensation || ''}
              onChange={(e) => update({ compensation: Number(e.target.value) })}
            />
          )}
        </div>
      )}
    </div>
  )
}

type ConflictChoice = Prize['conflict']

export function LotteryConfigEditor(props: {
  config: Config
  session: string | undefined
  version: number
  revision: number
  startsTomorrow: boolean
}) {
  const { t } = useTranslation()
  const client = useQueryClient()
  const [store] = useState(() => createLotteryDraftStore(props.session))
  const edit = useStore(store, (state) => state.edit)
  const setEdit = useStore(store, (state) => state.setEdit)
  const [selectedPool, setSelectedPool] = useState(edit?.poolId ?? '')
  const defaultName = t('Default prize pool')
  const savedDraft = useMemo(
    () => prepareDraft(props.config, props.version, defaultName),
    [props.config, props.version, defaultName]
  )
  const draft = edit?.config ?? savedDraft
  const outdated = edit !== null && edit.version !== props.version
  const pool =
    draft.pools.find((item) => item.id === selectedPool) ??
    draft.pools.find((item) => item.id === draft.default_pool) ??
    draft.pools[0]
  const plans = useQuery({
    queryKey: [...lotteryKey, 'plans'],
    queryFn: async () => requireServerSuccess(await getAdminPlans()).data ?? [],
    enabled:
      pool?.prizes.some((prize) => prize.kind === 'subscription') ?? false,
  })
  const planChoices = (plans.data ?? []).map(({ plan }) => ({
    value: String(plan.id),
    label: plan.enabled
      ? plan.title
      : t('{{plan}} (not for sale)', { plan: plan.title }),
  }))
  const save = useMutation({
    mutationFn: (config: Config) => saveLotteryConfig(props.revision, config),
    onSuccess: (settings) => {
      client.setQueryData([...lotteryKey, 'admin'], settings)
      setEdit(null)
      void client.invalidateQueries({ queryKey: lotteryKey })
      toast.success(t('Draw settings saved'))
    },
    onError: (error) => {
      handleServerError(error)
      void client.invalidateQueries({ queryKey: [...lotteryKey, 'admin'] })
    },
  })
  const poolChoices = draft.pools.map((pool) => ({
    value: pool.id,
    label: pool.name || t('Unnamed pool'),
  }))

  function setDraft(
    update: (config: ConfigDraft) => ConfigDraft,
    poolId = pool?.id ?? ''
  ) {
    if (save.isPending) return
    setEdit({
      version: edit?.version ?? props.version,
      config: update(draft),
      poolId,
    })
  }

  function selectPool(poolId: string) {
    setSelectedPool(poolId)
    if (edit) setEdit({ ...edit, poolId })
  }

  function updatePool(id: string, transform: (pool: PoolDraft) => PoolDraft) {
    setDraft((current) => ({
      ...current,
      pools: current.pools.map((pool) =>
        pool.id === id ? transform(pool) : pool
      ),
    }))
  }

  function submit() {
    if (outdated || save.isPending) return
    const pools = draft.pools.map((pool) => ({
      ...pool,
      prizes: pool.prizes.map(({ percent, ...prize }) => ({
        ...prize,
        weight: parseLotteryPercent(percent),
      })),
    }))
    if (
      pools.some(
        (pool) =>
          pool.prizes.some((prize) => prize.weight < 0) ||
          pool.prizes.reduce((sum, prize) => sum + prize.weight, 0) !==
            WEIGHT_TOTAL
      )
    ) {
      toast.error(t('Prize probabilities must add up to 100%'))
      return
    }
    save.mutate({ ...draft, pools })
  }

  return (
    <fieldset className='grid min-w-0 gap-4' disabled={save.isPending}>
      <Card>
        <CardHeader className='flex flex-wrap items-center justify-between gap-2'>
          <CardTitle>{t('Edit prize pools')}</CardTitle>
          <div className='flex flex-wrap gap-2'>
            <Button
              variant='outline'
              onClick={() => {
                const added = newPool()
                setDraft((current) => addPool(current, added), added.id)
                setSelectedPool(added.id)
              }}
            >
              <Plus />
              {t('Add prize pool')}
            </Button>
            <Button disabled={outdated || save.isPending} onClick={submit}>
              {props.startsTomorrow
                ? t('Save for tomorrow')
                : t('Save prize pools')}
            </Button>
          </div>
        </CardHeader>
        <CardContent className='space-y-4'>
          {outdated && (
            <div className='flex flex-wrap items-center gap-2'>
              <p className='text-muted-foreground text-sm' role='alert'>
                {t('Discard your edits to load the updated prize pools.')}
              </p>
              <Button
                variant='outline'
                size='sm'
                onClick={() => {
                  setEdit(null)
                  setSelectedPool('')
                }}
              >
                {t('Discard changes')}
              </Button>
            </div>
          )}
          {pool && (
            <div className='grid gap-3 sm:grid-cols-2'>
              <LotteryChoice
                label={defaultName}
                value={draft.default_pool}
                options={poolChoices}
                onChange={(default_pool) => {
                  setDraft(
                    (current) => ({ ...current, default_pool }),
                    default_pool
                  )
                  setSelectedPool(default_pool)
                }}
              />
              {draft.pools.length > 1 && (
                <LotteryChoice
                  label={t('Pool to edit')}
                  value={pool.id}
                  options={poolChoices}
                  onChange={selectPool}
                />
              )}
            </div>
          )}
        </CardContent>
        {pool && (
          <CardContent className='space-y-3' key={pool.id}>
            <div className='grid grid-cols-[minmax(0,1fr)_auto] items-end gap-2'>
              <LotteryInput
                label={t('Prize pool name')}
                maxLength={100}
                value={pool.name}
                onChange={(e) =>
                  updatePool(pool.id, (value) => ({
                    ...value,
                    name: e.target.value,
                  }))
                }
              />
              <Button
                variant='ghost'
                size='icon'
                aria-label={t('Remove prize pool')}
                onClick={() => {
                  setDraft(
                    (current) => ({
                      ...current,
                      default_pool:
                        current.default_pool === pool.id
                          ? ''
                          : current.default_pool,
                      pools: current.pools.filter(
                        (value) => value.id !== pool.id
                      ),
                      festival_pools: current.festival_pools.filter(
                        (rule) => rule.pool_id !== pool.id
                      ),
                    }),
                    ''
                  )
                  setSelectedPool('')
                }}
              >
                <Trash2 />
              </Button>
            </div>
            {pool.prizes.map((prize) => (
              <PrizeEditor
                key={prize.id}
                prize={prize}
                plans={planChoices}
                update={(change) =>
                  updatePool(pool.id, (value) => ({
                    ...value,
                    prizes: value.prizes.map((item) =>
                      item.id === prize.id ? { ...item, ...change } : item
                    ),
                  }))
                }
                remove={() =>
                  updatePool(pool.id, (value) => ({
                    ...value,
                    fallback: value.fallback === prize.id ? '' : value.fallback,
                    prizes: value.prizes.filter((item) => item.id !== prize.id),
                  }))
                }
              />
            ))}
            <Button
              variant='outline'
              size='sm'
              onClick={() =>
                updatePool(pool.id, (value) => ({
                  ...value,
                  prizes: [...value.prizes, newPrize()],
                }))
              }
            >
              <Plus />
              {t('Add prize')}
            </Button>
            {(pool.fallback ||
              pool.prizes.some((prize) => prize.daily_limit > 0)) && (
              <LotteryChoice
                label={t('When a prize sells out')}
                value={pool.fallback}
                options={pool.prizes
                  .filter(
                    (prize) =>
                      prize.kind !== 'subscription' && prize.daily_limit === 0
                  )
                  .map((prize) => ({
                    value: prize.id,
                    label: prize.name || t('Prize'),
                  }))}
                onChange={(fallback) =>
                  updatePool(pool.id, (value) => ({ ...value, fallback }))
                }
              />
            )}
          </CardContent>
        )}
      </Card>
      <LotteryHolidaySchedule
        draft={draft}
        disabled={save.isPending}
        setDraft={setDraft}
        poolChoices={poolChoices}
      />
    </fieldset>
  )
}

function LotteryHolidaySchedule(props: {
  draft: ConfigDraft
  disabled: boolean
  poolChoices: Choice[]
  setDraft: (update: (draft: ConfigDraft) => ConfigDraft) => void
}) {
  const { t } = useTranslation()
  const { festivals, festival_pools: rules } = props.draft
  const holidayOrder = [
    ...rules.map((rule) => rule.festival),
    ...festivals.filter((day) => !rules.some((rule) => rule.festival === day)),
  ]
  const choices = [
    { value: '', label: t('Use default pool') },
    ...props.poolChoices,
  ]

  function assignFestival(festival: string, pool_id: string) {
    props.setDraft((current) => {
      const bindings = current.festival_pools
      if (!pool_id) {
        return {
          ...current,
          festival_pools: bindings.filter((rule) => rule.festival !== festival),
        }
      }
      const entry = { festival, pool_id }
      return {
        ...current,
        festival_pools: bindings.some((rule) => rule.festival === festival)
          ? bindings.map((rule) => (rule.festival === festival ? entry : rule))
          : [...bindings, entry],
      }
    })
  }

  function moveFestival(index: number, direction: number) {
    props.setDraft((current) => {
      const bindings = [...current.festival_pools]
      const other = index + direction
      const entry = bindings[index]
      const neighbour = bindings[other]
      if (!entry || !neighbour) return current
      bindings[index] = neighbour
      bindings[other] = entry
      return { ...current, festival_pools: bindings }
    })
  }

  return (
    <Card>
      <CardHeader>
        <CardTitle>{t('Holiday schedule')}</CardTitle>
      </CardHeader>
      <CardContent className='@container space-y-4'>
        <fieldset className='grid min-w-0 gap-2 @min-[17rem]:grid-cols-2 @min-[36rem]:grid-cols-3 @min-[52rem]:grid-cols-4'>
          {FESTIVALS.map(([festival, name]) => (
            <Label
              key={festival}
              className='min-w-0 gap-2 leading-snug wrap-anywhere'
            >
              <Checkbox
                disabled={props.disabled}
                checked={festivals.includes(festival)}
                onCheckedChange={(checked) =>
                  props.setDraft((current) => ({
                    ...current,
                    festivals: checked
                      ? [...current.festivals, festival]
                      : current.festivals.filter((day) => day !== festival),
                    festival_pools: checked
                      ? current.festival_pools
                      : current.festival_pools.filter(
                          (rule) => rule.festival !== festival
                        ),
                  }))
                }
              />
              {t(name)}
            </Label>
          ))}
        </fieldset>
        {holidayOrder.length > 0 && (
          <div className='space-y-2'>
            <h3 className='text-sm font-medium'>{t('Holiday prize pools')}</h3>
            <p className='text-muted-foreground text-sm'>
              {t('When holidays overlap, the first matching pool is used.')}
            </p>
            <ol
              aria-label={t('Holiday prize pools')}
              className='grid gap-x-3 gap-y-2 @min-[17rem]:grid-cols-2 @min-[36rem]:grid-cols-3 @min-[52rem]:grid-cols-4'
            >
              {holidayOrder.map((festival) => {
                const name = FESTIVALS.find(([id]) => id === festival)?.[1]
                const label = name ? t(name) : festival
                const index = rules.findIndex(
                  (rule) => rule.festival === festival
                )
                return (
                  <li key={festival} className='grid min-w-0 items-end'>
                    <LotteryChoice
                      label={label}
                      value={rules[index]?.pool_id ?? ''}
                      options={choices}
                      onChange={(value) => assignFestival(festival, value)}
                      actions={
                        index >= 0 && (
                          <div className='flex shrink-0'>
                            <Button
                              variant='ghost'
                              size='icon-xs'
                              aria-label={t('Move {{holiday}} up', {
                                holiday: label,
                              })}
                              disabled={index === 0}
                              onClick={() => moveFestival(index, -1)}
                            >
                              <ArrowUp />
                            </Button>
                            <Button
                              variant='ghost'
                              size='icon-xs'
                              aria-label={t('Move {{holiday}} down', {
                                holiday: label,
                              })}
                              disabled={index >= rules.length - 1}
                              onClick={() => moveFestival(index, 1)}
                            >
                              <ArrowDown />
                            </Button>
                          </div>
                        )
                      }
                    />
                  </li>
                )
              })}
            </ol>
          </div>
        )}
      </CardContent>
    </Card>
  )
}
