import type { ComponentProps } from 'react'
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select'
import type { Platform } from '@/lib/api-types'
import { PLATFORMS } from '@/lib/types'

interface PlatformSelectProps extends Pick<ComponentProps<typeof SelectTrigger>, 'id' | 'aria-invalid'> {
  value: Platform
  onValueChange: (value: Platform) => void
}

export function PlatformSelect({ value, onValueChange, ...trigger }: PlatformSelectProps) {
  return (
    <Select value={value} onValueChange={next => onValueChange(next as Platform)}>
      <SelectTrigger className="w-full" {...trigger}>
        <SelectValue />
      </SelectTrigger>
      <SelectContent>
        {PLATFORMS.map(platform => (
          <SelectItem key={platform.value} value={platform.value}>{platform.label}</SelectItem>
        ))}
      </SelectContent>
    </Select>
  )
}
