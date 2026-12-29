import { createFileRoute, redirect } from '@tanstack/react-router'

import { LotteryManagement } from '@/features/lottery/admin'
import { ROLE } from '@/lib/roles'
import { useAuthStore } from '@/stores/auth-store'

export const Route = createFileRoute('/_authenticated/subscriptions/lottery')({
  beforeLoad: () => {
    const { user } = useAuthStore.getState().auth
    if (!user || user.role < ROLE.ADMIN) throw redirect({ to: '/403' })
  },
  component: LotteryManagement,
})
