import type { ComponentProps } from 'react'
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select'
import type { Platform } from '@/lib/api-types'
import { PLATFORMS } from '@/lib/types'

interface PlatformSelectProps extends Pick<ComponentProps<typeof SelectTrigger>, 'id' | 'aria-invalid'> {
  value: Platform
  onValueChange: (value: Platform) => void
  platforms?: readonly Platform[]
}

export function PlatformSelect({ value, onValueChange, platforms, ...trigger }: PlatformSelectProps) {
  const options = platforms ? PLATFORMS.filter(item => platforms.includes(item.value)) : PLATFORMS
  return (
    <Select value={value} onValueChange={next => onValueChange(next as Platform)}>
      <SelectTrigger className="w-full" {...trigger}>
        <SelectValue />
      </SelectTrigger>
      <SelectContent>
        {options.map(platform => (
          <SelectItem key={platform.value} value={platform.value}>{platform.label}</SelectItem>
        ))}
      </SelectContent>
    </Select>
  )
}
