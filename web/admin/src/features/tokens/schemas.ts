import { z } from 'zod'
import { tokenName } from '@/lib/validation'

export const tokenNameSchema = z.object({
  name: tokenName,
})
export type TokenNameValues = z.infer<typeof tokenNameSchema>
