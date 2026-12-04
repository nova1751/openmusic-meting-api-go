import { z } from 'zod'

const RESERVED_PATHS = ['api', 'test', 'audio', 'livez', 'readyz']

const serviceUrl = z.union([
  z.literal(''),
  z.url({ protocol: /^https?$/, error: '请输入 http(s) 地址，或留空' }),
])

export const settingsSchema = z.object({
  openmusicAuth: z.boolean(),
  backupEnabled: z.boolean(),
  qishuiSignerUrl: z.string().trim().pipe(serviceUrl),
  loudnessServiceUrl: z.string().trim().pipe(serviceUrl),
  adminPath: z.string().trim()
    .regex(/^[A-Za-z0-9_-]{3,128}$/, '3 – 128 个字母、数字、下划线或连字符')
    .refine(path => !RESERVED_PATHS.includes(path.toLowerCase()), '该路径已被接口占用'),
})
export type SettingsValues = z.infer<typeof settingsSchema>
