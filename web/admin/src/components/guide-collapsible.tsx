import { ChevronDownIcon } from 'lucide-react'
import { useState, type ReactNode } from 'react'
import { Collapsible, CollapsibleContent, CollapsibleTrigger } from '@/components/ui/collapsible'
import { cn } from '@/lib/utils'

interface GuideCollapsibleProps {
  title: string
  children: ReactNode
  defaultOpen?: boolean
}

/** Collapsible inline guidance built on official shadcn Collapsible primitives. */
export function GuideCollapsible({ title, children, defaultOpen = false }: GuideCollapsibleProps) {
  const [open, setOpen] = useState(defaultOpen)
  return (
    <Collapsible open={open} onOpenChange={setOpen} className="bg-muted/50 rounded-md border">
      <CollapsibleTrigger
        type="button"
        className="flex w-full items-center justify-between gap-2 px-3 py-2 text-left text-xs font-medium select-none"
      >
        <span>{title}</span>
        <ChevronDownIcon className={cn('text-muted-foreground size-4 shrink-0 transition-transform duration-200', open && 'rotate-180')} />
      </CollapsibleTrigger>
      <CollapsibleContent className="px-3 pb-2.5 text-xs">
        {children}
      </CollapsibleContent>
    </Collapsible>
  )
}
