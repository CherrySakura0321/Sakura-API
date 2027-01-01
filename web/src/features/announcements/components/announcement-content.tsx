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
import type { TFunction } from 'i18next'
import { useTranslation } from 'react-i18next'

import { Dialog } from '@/components/dialog'
import { ScrollArea } from '@/components/ui/scroll-area'
import { formatPricingAmount } from '@/features/model-pricing/currency'
import {
  parseTiersFromExpr,
  splitBillingExprAndRequestRules,
} from '@/features/pricing/lib/billing-expr'
import { getDynamicPriceEntries } from '@/features/pricing/lib/dynamic-price'

import { announcementTime, announcementTitle } from '../lib/presentation'
import type {
  AnnouncementContent as Content,
  AnnouncementPriceCard,
} from '../types'

function rateLabel(label: string, t: TFunction): string {
  switch (label) {
    case 'Base price':
      return t('Base price')
    case 'Input':
      return t('Input')
    case 'Output':
      return t('Output')
    case 'Cache read':
      return t('Cache read')
    case 'Cache write':
      return t('Cache write')
    case '1-hour cache write':
      return t('1-hour cache write')
    case '12-hour cache write':
      return t('12-hour cache write')
    case 'Image input':
      return t('Image input')
    case 'Audio input':
      return t('Audio input')
    case 'Audio output':
      return t('Audio output')
    default:
      return label
  }
}

function ExpressionPrice(props: {
  card: AnnouncementPriceCard
  modelName: string
}) {
  const { t } = useTranslation()
  const expression = props.card.expression ?? ''
  const multiplier = Number(props.card.multiplier ?? 1)
  const tiers = props.card.task
    ? []
    : parseTiersFromExpr(
        splitBillingExprAndRequestRules(expression).billingExpr
      )
  return (
    <>
      {tiers.map((tier) => (
        <div key={JSON.stringify(tier)} className='mb-2'>
          {tiers.length > 1 && (
            <p className='font-medium'>{tier.conditionText || tier.label}</p>
          )}
          {getDynamicPriceEntries(tier, {
            tokenUnit: 'M',
            modelName: props.modelName,
          }).map((row) => {
            let unit = t('1M token')
            if (row.unit === 'request') unit = t('request')
            if (row.unit === 'image') unit = t('image')
            return (
              <p key={row.key} className='break-words'>
                {t(row.label)} ·{' '}
                <span className='font-mono'>
                  {formatPricingAmount(row.value * multiplier)} / {unit}
                </span>
              </p>
            )
          })}
        </div>
      ))}
      <code className='block break-words whitespace-pre-wrap'>
        {expression}
      </code>
      <p className='text-muted-foreground mt-1'>
        {props.card.task
          ? t('USD based on task usage')
          : t('USD per million tokens or per request')}
      </p>
      {Object.entries(props.card.usage_units ?? {}).map(([field, unit]) => (
        <p className='font-mono break-words' key={field}>
          {field} ({unit})
        </p>
      ))}
      <p>
        {t('Group multiplier')} × {props.card.multiplier}
      </p>
    </>
  )
}

function PriceCards(props: {
  cards?: AnnouncementPriceCard[]
  modelName: string
}) {
  const { t } = useTranslation()
  return (
    <div className='space-y-2'>
      {props.cards?.map((card) => (
        <div key={card.variant ?? 'ordinary'} className='min-w-0 text-xs'>
          {card.variant && (
            <p className='mb-1 font-medium break-all'>{card.variant}</p>
          )}
          {Object.entries(card.rates ?? {}).map(([label, rate]) => (
            <p key={label} className='break-words'>
              {rateLabel(label, t)} ·{' '}
              <span className='font-mono'>
                {rate.amount} {rate.unit}
              </span>
            </p>
          ))}
          {card.expression && (
            <ExpressionPrice card={card} modelName={props.modelName} />
          )}
          {!card.rates && !card.expression && <p>{t('No price set')}</p>}
        </div>
      ))}
    </div>
  )
}

export function AnnouncementDetails(props: {
  item: Content
  onClose: () => void
  action?: React.ReactNode
  recipients?: React.ReactNode
}) {
  const { t } = useTranslation()
  const item = props.item
  return (
    <Dialog
      open
      onOpenChange={(open) => {
        if (!open) props.onClose()
      }}
      title={announcementTitle(item, t)}
      description={announcementTime(item)}
      contentClassName={props.recipients ? 'sm:max-w-3xl' : 'sm:max-w-2xl'}
      contentHeight='auto'
    >
      <ScrollArea
        className={
          props.recipients
            ? 'max-h-[68dvh] pr-3'
            : 'max-h-[min(60vh,540px)] pr-3'
        }
      >
        {props.recipients}
        {item.body && (
          <p className='text-sm break-words whitespace-pre-wrap'>{item.body}</p>
        )}
        {item.route_group && (
          <p className='text-muted-foreground mb-3 text-sm break-words'>
            {t('Model group')} · {item.route_group}
          </p>
        )}
        <ul className='space-y-3'>
          {item.changes?.map((change) => (
            <li
              key={change.model}
              className='rounded-lg border p-3 break-words'
            >
              <p className='font-mono text-sm font-medium'>{change.model}</p>
              {item.kind === 'model_price' && (
                <dl className='mt-3 grid gap-3 sm:grid-cols-2'>
                  <div className='bg-muted/50 min-w-0 rounded-md p-3'>
                    <dt className='text-muted-foreground mb-1 text-xs font-medium'>
                      {t('Before')}
                    </dt>
                    <dd>
                      <PriceCards
                        cards={change.before}
                        modelName={change.model}
                      />
                    </dd>
                  </div>
                  <div className='bg-muted/50 min-w-0 rounded-md p-3'>
                    <dt className='text-muted-foreground mb-1 text-xs font-medium'>
                      {t('After')}
                    </dt>
                    <dd>
                      <PriceCards
                        cards={change.after}
                        modelName={change.model}
                      />
                    </dd>
                  </div>
                </dl>
              )}
            </li>
          ))}
        </ul>
        {props.action && <div className='mt-4'>{props.action}</div>}
      </ScrollArea>
    </Dialog>
  )
}
