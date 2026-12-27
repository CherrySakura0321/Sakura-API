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

import { useAuthStore } from '@/stores/auth-store'

import {
  announcementInboxKey,
  getAnnouncementInbox,
  markAnnouncementRead,
} from '../api'

export function useAnnouncementInbox(before = 0, live = false) {
  const userId = useAuthStore((state) => state.auth.user?.id)
  const session = useAuthStore((state) => state.auth.session?.sid)
  return useQuery({
    queryKey: [...announcementInboxKey, userId, session, before],
    queryFn: ({ signal }) => getAnnouncementInbox(before, signal, session),
    enabled: userId !== undefined && session !== undefined,
    staleTime: 15_000,
    refetchInterval: live ? 60_000 : false,
    meta: { errorToast: false },
  })
}

export function useReadAnnouncement() {
  const userId = useAuthStore((state) => state.auth.user?.id)
  const session = useAuthStore((state) => state.auth.session?.sid)
  const client = useQueryClient()
  return useMutation({
    mutationFn: (id: number) => markAnnouncementRead(id, session),
    onSuccess: () =>
      client.invalidateQueries({
        queryKey: [...announcementInboxKey, userId, session],
      }),
  })
}
