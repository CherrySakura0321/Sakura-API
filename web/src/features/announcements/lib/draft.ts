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
import { z } from 'zod'

export const announcementDraftSchema = z
  .object({
    title: z
      .string()
      .trim()
      .min(1, 'Enter a title of up to 120 characters')
      .max(120, 'Enter a title of up to 120 characters'),
    body: z
      .string()
      .trim()
      .min(1, 'Enter a message of up to 4,000 characters')
      .max(4000, 'Enter a message of up to 4,000 characters'),
    audience: z.enum(['all', 'members']),
    member_ids: z
      .array(z.number().int().positive())
      .max(100, 'Select up to 100 active members'),
    external: z.boolean(),
  })
  .refine((draft) => draft.audience === 'all' || draft.member_ids.length > 0, {
    path: ['member_ids'],
    message: 'Select at least one member',
  })

export type AnnouncementDraft = z.infer<typeof announcementDraftSchema>

export const emptyAnnouncementDraft: AnnouncementDraft = {
  title: '',
  body: '',
  audience: 'all',
  member_ids: [],
  external: false,
}
