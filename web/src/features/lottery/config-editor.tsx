import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { ArrowDown, ArrowUp, Plus, Trash2 } from 'lucide-react'
import { useId, useState, type ComponentProps } from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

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
import { parseLotteryPercent } from './presentation'
import {
  FESTIVALS,
  WEIGHT_TOTAL,
  type Config,
  type Pool,
  type Prize,
} from './types'

type Choice = { label: string; value: string }
type PrizeDraft = Prize & { percent: string }
type PoolDraft = Omit<Pool, 'prizes'> & { prizes: PrizeDraft[] }
type ConfigDraft = Omit<Config, 'pools'> & { pools: PoolDraft[] }

export function LotteryChoice(props: {
  label: string
  value: string
  options: Choice[]
  onChange: (value: string) => void
}) {
  const id = useId()
  return (
    <div className='min-w-0 space-y-1.5'>
      <Label htmlFor={id}>{props.label}</Label>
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

function newPrize(): PrizeDraft {
  return {
    id: crypto.randomUUID(),
    name: '',
    kind: 'balance',
    weight: 0,
    percent: '0',
    daily_limit: 0,
    quota: 0,
    plan_id: 0,
    conflict: 'renew',
    compensation: 0,
  }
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
  revision: number
  startsTomorrow: boolean
}) {
  const { t } = useTranslation()
  const client = useQueryClient()
  const [draft, setDraft] = useState<ConfigDraft>(() => ({
    ...props.config,
    festivals: props.config.festivals ?? [],
    festival_pools: props.config.festival_pools ?? [],
    pools: (props.config.pools ?? []).map((pool) => ({
      ...pool,
      prizes: pool.prizes.map((prize) => ({
        ...prize,
        percent: String(prize.weight / 10_000),
      })),
    })),
  }))
  const plans = useQuery({
    queryKey: [...lotteryKey, 'plans'],
    queryFn: async () => requireServerSuccess(await getAdminPlans()).data ?? [],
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
      void client.invalidateQueries({ queryKey: lotteryKey })
      toast.success(t('Draw settings saved'))
    },
    onError: (error) => handleServerError(error),
  })
  const poolChoices = draft.pools.map((pool) => ({
    value: pool.id,
    label: pool.name || t('Unnamed pool'),
  }))

  function updatePool(id: string, transform: (pool: PoolDraft) => PoolDraft) {
    setDraft((current) => ({
      ...current,
      pools: current.pools.map((pool) =>
        pool.id === id ? transform(pool) : pool
      ),
    }))
  }

  function assignFestival(festival: string, pool_id: string) {
    setDraft((current) => {
      const rules = current.festival_pools
      if (!pool_id) {
        return {
          ...current,
          festival_pools: rules.filter((rule) => rule.festival !== festival),
        }
      }
      const entry = { festival, pool_id }
      return {
        ...current,
        festival_pools: rules.some((rule) => rule.festival === festival)
          ? rules.map((rule) => (rule.festival === festival ? entry : rule))
          : [...rules, entry],
      }
    })
  }

  function moveFestival(index: number, direction: number) {
    setDraft((current) => {
      const rules = [...current.festival_pools]
      const other = index + direction
      const entry = rules[index]
      const neighbour = rules[other]
      if (!entry || !neighbour) return current
      rules[index] = neighbour
      rules[other] = entry
      return { ...current, festival_pools: rules }
    })
  }

  function submit() {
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
    <div className='grid gap-4'>
      <Card>
        <CardHeader>
          <CardTitle>{t('Holiday schedule')}</CardTitle>
        </CardHeader>
        <CardContent className='space-y-4'>
          <fieldset className='grid gap-2 sm:grid-cols-2 lg:grid-cols-3'>
            {FESTIVALS.map(([festival, name]) => (
              <Label key={festival} className='flex gap-2'>
                <Checkbox
                  checked={draft.festivals.includes(festival)}
                  onCheckedChange={(checked) =>
                    setDraft((current) => ({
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
          <LotteryChoice
            label={t('Default prize pool')}
            value={draft.default_pool}
            options={poolChoices}
            onChange={(default_pool) =>
              setDraft((current) => ({ ...current, default_pool }))
            }
          />
          {draft.festivals.length > 0 && (
            <div className='space-y-2'>
              <p className='text-sm font-medium'>{t('Holiday prize pools')}</p>
              <p className='text-muted-foreground text-sm'>
                {t('When holidays overlap, the first matching pool is used.')}
              </p>
              {[
                ...draft.festival_pools.map((rule) => rule.festival),
                ...draft.festivals.filter(
                  (day) =>
                    !draft.festival_pools.some((rule) => rule.festival === day)
                ),
              ].map((festival) => {
                const name = FESTIVALS.find(([id]) => id === festival)?.[1]
                const index = draft.festival_pools.findIndex(
                  (rule) => rule.festival === festival
                )
                return (
                  <div
                    key={festival}
                    className='grid grid-cols-[minmax(0,1fr)_auto] items-end gap-2'
                  >
                    <LotteryChoice
                      label={name ? t(name) : festival}
                      value={draft.festival_pools[index]?.pool_id ?? ''}
                      options={[
                        { value: '', label: t('Use default pool') },
                        ...poolChoices,
                      ]}
                      onChange={(value) => assignFestival(festival, value)}
                    />
                    {index >= 0 && (
                      <div className='flex gap-1'>
                        <Button
                          variant='ghost'
                          size='icon'
                          aria-label={t('Move up')}
                          disabled={index === 0}
                          onClick={() => moveFestival(index, -1)}
                        >
                          <ArrowUp />
                        </Button>
                        <Button
                          variant='ghost'
                          size='icon'
                          aria-label={t('Move down')}
                          disabled={index >= draft.festival_pools.length - 1}
                          onClick={() => moveFestival(index, 1)}
                        >
                          <ArrowDown />
                        </Button>
                      </div>
                    )}
                  </div>
                )
              })}
            </div>
          )}
        </CardContent>
      </Card>
      {draft.pools.map((pool) => (
        <Card key={pool.id}>
          <CardContent className='space-y-3'>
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
                onClick={() =>
                  setDraft((current) => ({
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
                  }))
                }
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
        </Card>
      ))}
      <div className='flex flex-wrap items-center gap-2'>
        <Button
          variant='outline'
          onClick={() =>
            setDraft((current) => {
              const id = crypto.randomUUID()
              return {
                ...current,
                default_pool: current.default_pool || id,
                pools: [
                  ...current.pools,
                  {
                    id,
                    name: '',
                    fallback: '',
                    prizes: [{ ...newPrize(), percent: '100' }],
                  },
                ],
              }
            })
          }
        >
          <Plus />
          {t('Add prize pool')}
        </Button>
        <Button disabled={save.isPending} onClick={submit}>
          {props.startsTomorrow
            ? t('Save for tomorrow')
            : t('Save prize pools')}
        </Button>
      </div>
    </div>
  )
}
