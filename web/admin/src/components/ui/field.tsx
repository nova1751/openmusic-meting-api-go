import * as React from 'react'
import { Label } from '@/components/ui/label'
import { Separator } from '@/components/ui/separator'
import { cn } from '@/lib/utils'

const FieldGroup = ({ className, ...props }: React.ComponentProps<'div'>) => (
  <div data-slot="field-group" className={cn('group/field-group @container/field-group flex w-full flex-col gap-7 [&>[data-slot=field-group]]:gap-4', className)} {...props} />
)

function Field({ className, orientation = 'vertical', ...props }: React.ComponentProps<'div'> & { orientation?: 'vertical' | 'horizontal' }) {
  return (
    <div
      role="group"
      data-slot="field"
      data-orientation={orientation}
      className={cn(
        'group/field data-[invalid=true]:text-destructive flex w-full gap-3',
        orientation === 'horizontal'
          ? 'flex-row items-center [&>[data-slot=field-label]]:flex-auto'
          : 'flex-col [&>*]:w-full [&>.sr-only]:w-auto',
        className,
      )}
      {...props}
    />
  )
}

const FieldContent = ({ className, ...props }: React.ComponentProps<'div'>) => (
  <div data-slot="field-content" className={cn('group/field-content flex flex-1 flex-col gap-1.5 leading-snug', className)} {...props} />
)

const FieldLabel = ({ className, ...props }: React.ComponentProps<typeof Label>) => (
  <Label
    data-slot="field-label"
    className={cn('group/field-label peer/field-label flex w-fit gap-2 leading-snug group-data-[disabled=true]/field:opacity-50', className)}
    {...props}
  />
)

const FieldDescription = ({ className, ...props }: React.ComponentProps<'p'>) => (
  <p
    data-slot="field-description"
    className={cn(
      'text-muted-foreground [&>a:hover]:text-primary text-sm leading-normal font-normal group-has-[[data-orientation=horizontal]]/field:text-balance last:mt-0 nth-last-2:-mt-1 [&>a]:underline [&>a]:underline-offset-4',
      className,
    )}
    {...props}
  />
)

function FieldSeparator({ children, className, ...props }: React.ComponentProps<'div'> & { children?: React.ReactNode }) {
  return (
    <div data-slot="field-separator" data-content={!!children} className={cn('relative -my-2 h-5 text-sm', className)} {...props}>
      <Separator className="absolute inset-0 top-1/2" />
      {children && (
        <span className="bg-background text-muted-foreground relative mx-auto block w-fit px-2" data-slot="field-separator-content">
          {children}
        </span>
      )}
    </div>
  )
}

function FieldError({ className, children, errors, ...props }: React.ComponentProps<'div'> & { errors?: Array<{ message?: string } | undefined> }) {
  const unique = React.useMemo(() => {
    if (children || !errors?.length) return null
    const msgs = [...new Set(errors.map(e => e?.message).filter((m): m is string => Boolean(m)))]
    return msgs.length ? msgs : null
  }, [children, errors])

  const content = children ?? (unique ? (unique.length === 1 ? unique[0] : (
    <ul className="ml-4 flex list-disc flex-col gap-1">
      {unique.map(msg => <li key={msg}>{msg}</li>)}
    </ul>
  )) : null)

  if (!content) return null
  return (
    <div role="alert" data-slot="field-error" className={cn('text-destructive text-sm font-normal', className)} {...props}>
      {content}
    </div>
  )
}

export { Field, FieldContent, FieldDescription, FieldError, FieldGroup, FieldLabel, FieldSeparator }
