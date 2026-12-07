import * as React from 'react'
import { cn } from '@/lib/utils'

const ItemGroup = ({ className, ...props }: React.ComponentProps<'div'>) => (
  <div role="list" data-slot="item-group" className={cn('group/item-group flex flex-col', className)} {...props} />
)

const ITEM_VARIANTS = { default: 'bg-transparent', outline: 'border-border', muted: 'bg-muted/50' } as const
const ITEM_SIZES = { default: 'gap-4 p-4', sm: 'gap-2.5 px-4 py-3' } as const

function Item({
  className,
  variant = 'default',
  size = 'default',
  ...props
}: React.ComponentProps<'div'> & { variant?: keyof typeof ITEM_VARIANTS; size?: keyof typeof ITEM_SIZES }) {
  return (
    <div
      data-slot="item"
      data-variant={variant}
      data-size={size}
      className={cn(
        'group/item flex flex-wrap items-center rounded-md border border-transparent text-sm transition-colors duration-100 outline-none focus-visible:border-ring focus-visible:ring-[3px] focus-visible:ring-ring/50',
        ITEM_VARIANTS[variant],
        ITEM_SIZES[size],
        className,
      )}
      {...props}
    />
  )
}

function ItemMedia({ className, variant = 'default', ...props }: React.ComponentProps<'div'> & { variant?: 'default' | 'icon' | 'image' }) {
  return (
    <div
      data-slot="item-media"
      data-variant={variant}
      className={cn(
        'flex shrink-0 items-center justify-center gap-2 group-has-[[data-slot=item-description]]/item:translate-y-0.5 group-has-[[data-slot=item-description]]/item:self-start [&_svg]:pointer-events-none',
        variant === 'icon' && "bg-muted size-8 rounded-sm border [&_svg:not([class*='size-'])]:size-4",
        variant === 'image' && 'size-10 overflow-hidden rounded-sm [&_img]:size-full [&_img]:object-cover',
        className,
      )}
      {...props}
    />
  )
}

const ItemContent = ({ className, ...props }: React.ComponentProps<'div'>) => (
  <div data-slot="item-content" className={cn('flex flex-1 flex-col gap-1 [&+[data-slot=item-content]]:flex-none', className)} {...props} />
)

const ItemTitle = ({ className, ...props }: React.ComponentProps<'div'>) => (
  <div data-slot="item-title" className={cn('flex w-fit items-center gap-2 text-sm leading-snug font-medium', className)} {...props} />
)

const ItemDescription = ({ className, ...props }: React.ComponentProps<'p'>) => (
  <p data-slot="item-description" className={cn('text-muted-foreground [&>a:hover]:text-primary line-clamp-2 text-sm leading-normal font-normal text-balance [&>a]:underline [&>a]:underline-offset-4', className)} {...props} />
)

const ItemActions = ({ className, ...props }: React.ComponentProps<'div'>) => (
  <div data-slot="item-actions" className={cn('flex items-center gap-2', className)} {...props} />
)

export { Item, ItemActions, ItemContent, ItemDescription, ItemGroup, ItemMedia, ItemTitle }
