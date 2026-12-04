import { z } from 'zod'

export const tokenNameSchema = z.object({
  name: z.string().trim().min(1, '请输入 Token 名称').max(128, '名称最多 128 个字符'),
})
export type TokenNameValues = z.infer<typeof tokenNameSchema>
