import { useQuery } from '@tanstack/react-query'
import { queries } from '@/lib/queries'
import { PasswordCard } from './password-card'
import { TwoFactorCard } from './two-factor-card'

export function SecurityPanel() {
  const twoFactor = useQuery(queries.twoFactor())
  return (
    <div className="grid gap-6 lg:grid-cols-2">
      <PasswordCard requireCode={twoFactor.data?.enabled === true} />
      <TwoFactorCard />
    </div>
  )
}
