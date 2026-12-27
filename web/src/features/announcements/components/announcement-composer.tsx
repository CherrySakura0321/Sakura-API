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
import { zodResolver } from '@hookform/resolvers/zod'
import { useMutation, useQueryClient } from '@tanstack/react-query'
import { useRef, useState } from 'react'
import { useForm, useWatch } from 'react-hook-form'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'
import { v4 as uuid } from 'uuid'

import { ConfirmDialog } from '@/components/confirm-dialog'
import { Button } from '@/components/ui/button'
import { Card, CardContent } from '@/components/ui/card'
import {
  Form,
  FormControl,
  FormDescription,
  FormField,
  FormItem,
  FormLabel,
  FormMessage,
} from '@/components/ui/form'
import { Input } from '@/components/ui/input'
import { Switch } from '@/components/ui/switch'
import { Textarea } from '@/components/ui/textarea'
import { ToggleGroup, ToggleGroupItem } from '@/components/ui/toggle-group'
import { toIntlLocale } from '@/i18n/languages'
import { formatNumber } from '@/lib/format'
import { useAuthStore } from '@/stores/auth-store'

import {
  announcementHistoryKey,
  announcementInboxKey,
  previewAnnouncement,
  publishAnnouncement,
} from '../api'
import {
  announcementDraftSchema,
  emptyAnnouncementDraft,
  type AnnouncementDraft,
} from '../lib/draft'
import { AnnouncementMemberPicker } from './announcement-member-picker'

type Confirmation = {
  draft: AnnouncementDraft
  count: number
  key: string
}

export function AnnouncementComposer(props: { onPublished: () => void }) {
  const { t, i18n } = useTranslation()
  const locale = toIntlLocale(i18n.resolvedLanguage || i18n.language)
  const client = useQueryClient()
  const session = useAuthStore((state) => state.auth.session?.sid)
  const [confirmation, setConfirmation] = useState<Confirmation | null>(null)
  const submission = useRef<{ signature: string; key: string } | null>(null)
  const publishing = useRef(false)
  const previewButton = useRef<HTMLButtonElement>(null)
  const form = useForm<AnnouncementDraft>({
    resolver: zodResolver(announcementDraftSchema),
    defaultValues: emptyAnnouncementDraft,
  })
  const audience = useWatch({ control: form.control, name: 'audience' })
  const memberIDs = useWatch({ control: form.control, name: 'member_ids' })

  const preview = useMutation({
    mutationFn: (draft: AnnouncementDraft) =>
      previewAnnouncement(draft, session),
    onSuccess: (result, draft) => {
      const signature = JSON.stringify(draft)
      if (submission.current?.signature !== signature) {
        submission.current = { signature, key: uuid() }
      }
      setConfirmation({
        draft,
        count: result.count,
        key: submission.current.key,
      })
    },
  })
  const publish = useMutation({
    mutationFn: (draft: Parameters<typeof publishAnnouncement>[0]) =>
      publishAnnouncement(draft, session),
    onSuccess: () => {
      submission.current = null
      setConfirmation(null)
      form.reset(emptyAnnouncementDraft)
      toast.success(t('Announcement published'))
      void client.invalidateQueries({ queryKey: announcementHistoryKey })
      void client.invalidateQueries({ queryKey: announcementInboxKey })
      props.onPublished()
    },
    onSettled: () => {
      publishing.current = false
    },
  })
  const busy = preview.isPending || publish.isPending

  function confirm() {
    if (!confirmation || publishing.current) return
    publishing.current = true
    publish.mutate({
      ...confirmation.draft,
      request_key: confirmation.key,
      expected_count: confirmation.count,
    })
  }

  return (
    <Card>
      <CardContent>
        <Form {...form}>
          <form
            className='space-y-5'
            onSubmit={form.handleSubmit((draft) => {
              if (busy) return
              preview.mutate({
                ...draft,
                member_ids:
                  draft.audience === 'all'
                    ? []
                    : [...draft.member_ids].sort((a, b) => a - b),
              })
            })}
          >
            <FormField
              control={form.control}
              name='title'
              render={({ field }) => (
                <FormItem>
                  <FormLabel>{t('Title')}</FormLabel>
                  <FormControl>
                    <Input {...field} maxLength={120} disabled={busy} />
                  </FormControl>
                  <FormMessage />
                </FormItem>
              )}
            />
            <FormField
              control={form.control}
              name='body'
              render={({ field }) => (
                <FormItem>
                  <FormLabel>{t('Message')}</FormLabel>
                  <FormControl>
                    <Textarea
                      {...field}
                      maxLength={4000}
                      rows={5}
                      disabled={busy}
                    />
                  </FormControl>
                  <FormMessage />
                </FormItem>
              )}
            />
            <FormField
              control={form.control}
              name='audience'
              render={({ field }) => (
                <FormItem>
                  <FormLabel>{t('Announcement recipients')}</FormLabel>
                  <FormControl>
                    <ToggleGroup
                      aria-label={t('Announcement recipients')}
                      value={[field.value]}
                      onValueChange={(values) => {
                        const next = values.find(
                          (value) => value !== field.value
                        )
                        if (next === 'all' || next === 'members') {
                          field.onChange(next)
                        }
                      }}
                      variant='outline'
                      spacing={2}
                      disabled={busy}
                      className='flex-wrap gap-2'
                    >
                      <ToggleGroupItem value='all'>
                        {t('All enabled accounts')}
                      </ToggleGroupItem>
                      <ToggleGroupItem value='members'>
                        {t('Selected members')}
                      </ToggleGroupItem>
                    </ToggleGroup>
                  </FormControl>
                </FormItem>
              )}
            />
            {audience === 'members' && (
              <FormField
                control={form.control}
                name='member_ids'
                render={({ field }) => (
                  <FormItem>
                    <FormLabel>{t('Selected members')}</FormLabel>
                    <FormControl>
                      <AnnouncementMemberPicker
                        selected={field.value}
                        onChange={field.onChange}
                        disabled={busy}
                      />
                    </FormControl>
                    <FormDescription>
                      {t('{{amount}} selected (up to 100)', {
                        amount: formatNumber(memberIDs.length, locale),
                      })}
                    </FormDescription>
                    <FormMessage />
                  </FormItem>
                )}
              />
            )}
            <FormField
              control={form.control}
              name='external'
              render={({ field }) => (
                <FormItem className='flex items-start justify-between gap-4 rounded-lg border p-3'>
                  <div className='min-w-0 space-y-1.5'>
                    <FormLabel>
                      {t('Also send emails or other reminders')}
                    </FormLabel>
                    <FormDescription>
                      {t(
                        'Use the method each member chose, unless they turned reminders off.'
                      )}
                    </FormDescription>
                  </div>
                  <FormControl>
                    <Switch
                      checked={field.value}
                      onCheckedChange={field.onChange}
                      disabled={busy}
                    />
                  </FormControl>
                </FormItem>
              )}
            />
            <div className='flex justify-end'>
              <Button ref={previewButton} type='submit' disabled={busy}>
                {preview.isPending
                  ? t('Loading...')
                  : t('Preview announcement')}
              </Button>
            </div>
          </form>
        </Form>
      </CardContent>
      {confirmation && (
        <ConfirmDialog
          open
          onOpenChange={(open) => {
            if (!open && !publishing.current) setConfirmation(null)
          }}
          finalFocus={previewButton}
          title={t('Publish announcement')}
          desc={
            <div className='space-y-1'>
              <p>
                {confirmation.draft.audience === 'all'
                  ? t('All enabled accounts')
                  : t('Selected members')}{' '}
                ·{' '}
                {t('Site recipients ({{amount}})', {
                  amount: formatNumber(confirmation.count, locale),
                })}
              </p>
              <p>
                {confirmation.draft.external
                  ? t('On the site, plus email or other reminders')
                  : t('Only on the site')}
              </p>
            </div>
          }
          confirmText={t('Publish')}
          handleConfirm={confirm}
          isLoading={publish.isPending}
        >
          <article className='bg-muted/40 max-h-[40vh] min-w-0 overflow-auto rounded-lg border p-3'>
            <h3 className='font-medium break-words'>
              {confirmation.draft.title}
            </h3>
            <p className='mt-2 text-sm break-words whitespace-pre-wrap'>
              {confirmation.draft.body}
            </p>
          </article>
        </ConfirmDialog>
      )}
    </Card>
  )
}
