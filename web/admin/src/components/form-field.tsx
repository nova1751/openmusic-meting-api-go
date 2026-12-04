import { useId, type ReactNode } from 'react'
import {
  Controller,
  type Control,
  type ControllerRenderProps,
  type FieldPath,
  type FieldValues,
} from 'react-hook-form'
import { Field, FieldContent, FieldDescription, FieldError, FieldLabel } from '@/components/ui/field'

type ControlProps<T extends FieldValues, N extends FieldPath<T>> = ControllerRenderProps<T, N> & {
  id: string
  'aria-invalid': boolean
}

interface FormFieldProps<T extends FieldValues, N extends FieldPath<T>, TTransformed> {
  control: Control<T, unknown, TTransformed>
  name: N
  label: string
  description?: ReactNode
  /** Horizontal places the control after the label, as for switches. */
  orientation?: 'vertical' | 'horizontal'
  children: (control: ControlProps<T, N>) => ReactNode
}

/**
 * react-hook-form Controller rendered with the shadcn/ui Field primitives,
 * following https://ui.shadcn.com/docs/forms/react-hook-form.
 */
export function FormField<T extends FieldValues, N extends FieldPath<T>, TTransformed = T>({
  control,
  name,
  label,
  description,
  orientation = 'vertical',
  children,
}: FormFieldProps<T, N, TTransformed>) {
  const id = `${useId()}-${name}`
  return (
    <Controller<T, N, TTransformed>
      control={control}
      name={name}
      render={({ field, fieldState }) => {
        const input = children({ ...field, id, 'aria-invalid': fieldState.invalid })
        const error = <FieldError errors={[fieldState.error]} />
        if (orientation === 'horizontal') {
          return (
            <Field orientation="horizontal" data-invalid={fieldState.invalid}>
              <FieldContent>
                <FieldLabel htmlFor={id}>{label}</FieldLabel>
                {description && <FieldDescription>{description}</FieldDescription>}
                {error}
              </FieldContent>
              {input}
            </Field>
          )
        }
        return (
          <Field data-invalid={fieldState.invalid}>
            <FieldLabel htmlFor={id}>{label}</FieldLabel>
            {input}
            {description && <FieldDescription>{description}</FieldDescription>}
            {error}
          </Field>
        )
      }}
    />
  )
}
