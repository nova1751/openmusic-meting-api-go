import { REGEXP_ONLY_DIGITS } from 'input-otp'
import type { Ref } from 'react'
import { InputOTP, InputOTPGroup, InputOTPSeparator, InputOTPSlot } from '@/components/ui/input-otp'
import { cspNonce } from '@/lib/nonce'

interface OtpFieldProps {
  ref?: Ref<HTMLInputElement>
  id?: string
  name?: string
  value: string
  onChange: (value: string) => void
  onBlur?: () => void
  autoFocus?: boolean
  disabled?: boolean
  'aria-invalid'?: boolean
  'aria-describedby'?: string
}

/** 6-digit TOTP input built with shadcn InputOTP and CSP-nonce safe styling. */
export function OtpField({
  ref,
  id,
  name,
  value,
  onChange,
  onBlur,
  autoFocus,
  disabled,
  'aria-invalid': ariaInvalid,
  'aria-describedby': ariaDescribedBy,
}: OtpFieldProps) {
  return (
    <InputOTP
      ref={ref}
      id={id}
      name={name}
      value={value}
      onChange={onChange}
      onBlur={onBlur}
      autoFocus={autoFocus}
      disabled={disabled}
      aria-invalid={ariaInvalid}
      aria-describedby={ariaDescribedBy}
      maxLength={6}
      pattern={REGEXP_ONLY_DIGITS}
      inputMode="numeric"
      autoComplete="one-time-code"
      nonce={cspNonce}
      noScriptCSSFallback={null}
      pushPasswordManagerStrategy="none"
    >
      <InputOTPGroup>
        <InputOTPSlot index={0} aria-invalid={ariaInvalid} />
        <InputOTPSlot index={1} aria-invalid={ariaInvalid} />
        <InputOTPSlot index={2} aria-invalid={ariaInvalid} />
      </InputOTPGroup>
      <InputOTPSeparator />
      <InputOTPGroup>
        <InputOTPSlot index={3} aria-invalid={ariaInvalid} />
        <InputOTPSlot index={4} aria-invalid={ariaInvalid} />
        <InputOTPSlot index={5} aria-invalid={ariaInvalid} />
      </InputOTPGroup>
    </InputOTP>
  )
}
