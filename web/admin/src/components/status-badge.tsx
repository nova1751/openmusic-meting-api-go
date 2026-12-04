import type { ComponentProps } from 'react'
import { Badge } from '@/components/ui/badge'
import { cn } from '@/lib/utils'

const TONES = {
  success: 'border-success/30 bg-success/10 text-success',
  warning: 'border-warning/30 bg-warning/10 text-warning',
  danger: 'border-destructive/30 bg-destructive/10 text-destructive',
  neutral: '',
} as const

export type StatusTone = keyof typeof TONES

/** Outline badge tinted with a status colour; keeps the Badge primitive unmodified. */
export function StatusBadge({ tone, className, ...props }: ComponentProps<typeof Badge> & { tone: StatusTone }) {
  return <Badge variant={tone === 'neutral' ? 'secondary' : 'outline'} className={cn(TONES[tone], className)} {...props} />
}
