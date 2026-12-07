import * as React from 'react'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { cn } from '@/lib/utils'

const InputGroup = ({ className, ...props }: React.ComponentProps<'div'>) => (
  <div
    data-slot="input-group"
    role="group"
    className={cn(
      'group/input-group border-input dark:bg-input/30 relative flex h-9 w-full min-w-0 items-center rounded-md border shadow-xs transition-[color,box-shadow] outline-none has-[[data-slot=input-group-control]:focus-visible]:border-ring has-[[data-slot=input-group-control]:focus-visible]:ring-[3px] has-[[data-slot=input-group-control]:focus-visible]:ring-ring/50 has-[[data-slot][aria-invalid=true]]:border-destructive has-[[data-slot][aria-invalid=true]]:ring-destructive/20 dark:has-[[data-slot][aria-invalid=true]]:ring-destructive/40 has-[>[data-align=inline-end]]:[&>input]:pr-2 has-[>[data-align=inline-start]]:[&>input]:pl-2',
      className,
    )}
    {...props}
  />
)

function InputGroupAddon({ className, align = 'inline-start', ...props }: React.ComponentProps<'div'> & { align?: 'inline-start' | 'inline-end' }) {
  return (
    <div
      role="group"
      data-slot="input-group-addon"
      data-align={align}
      className={cn(
        "text-muted-foreground flex h-auto cursor-text items-center justify-center gap-2 py-1.5 text-sm font-medium select-none [&>svg:not([class*='size-'])]:size-4",
        align === 'inline-end' ? 'order-last pr-3 has-[>button]:mr-[-0.45rem]' : 'order-first pl-3 has-[>button]:ml-[-0.45rem]',
        className,
      )}
      onClick={e => {
        if (!(e.target as HTMLElement).closest('button')) e.currentTarget.parentElement?.querySelector('input')?.focus()
      }}
      {...props}
    />
  )
}

const BUTTON_SIZES = {
  xs: "h-6 gap-1 rounded-[calc(var(--radius)-5px)] px-2 [&>svg:not([class*='size-'])]:size-3.5",
  sm: 'h-8 gap-1.5 rounded-md px-2.5',
  'icon-xs': 'size-6 rounded-[calc(var(--radius)-5px)] p-0',
  'icon-sm': 'size-8 p-0',
} as const

function InputGroupButton({
  className,
  type = 'button',
  variant = 'ghost',
  size = 'xs',
  ...props
}: Omit<React.ComponentProps<typeof Button>, 'size'> & { size?: keyof typeof BUTTON_SIZES }) {
  return <Button type={type} data-size={size} variant={variant} className={cn('flex items-center text-sm shadow-none', BUTTON_SIZES[size], className)} {...props} />
}

const InputGroupInput = ({ className, ...props }: React.ComponentProps<'input'>) => (
  <Input data-slot="input-group-control" className={cn('flex-1 rounded-none border-0 bg-transparent shadow-none focus-visible:ring-0 dark:bg-transparent', className)} {...props} />
)

export { InputGroup, InputGroupAddon, InputGroupButton, InputGroupInput }
