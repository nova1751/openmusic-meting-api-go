import { z } from 'zod'

export const monitorSchema = z.object({
  enabled: z.boolean(),
  interval: z.coerce.number<string>({ error: '请输入检查间隔' })
    .int('请输入整数')
    .min(5, '间隔不能少于 5 分钟')
    .max(1440, '间隔不能超过 1440 分钟'),
})
export type MonitorFormInput = z.input<typeof monitorSchema>
export type MonitorFormOutput = z.output<typeof monitorSchema>

/** Parses the headers textarea into a string map; empty text means no headers. */
export const headersSchema = z.string().transform((text, ctx) => {
  let value: unknown
  try {
    value = JSON.parse(text.trim() || '{}')
  } catch {
    ctx.addIssue({ code: 'custom', message: '请求头必须是有效的 JSON' })
    return z.NEVER
  }
  const parsed = z.record(z.string(), z.string()).safeParse(value)
  if (!parsed.success) {
    ctx.addIssue({ code: 'custom', message: '请求头必须是值为字符串的 JSON 对象' })
    return z.NEVER
  }
  return parsed.data
})

/** Body templates are JSON documents with {{title}}-style placeholders. */
const templateSchema = z.string().refine(text => {
  if (!text.trim()) return true
  try {
    JSON.parse(text)
    return true
  } catch {
    return false
  }
}, '消息模板必须是有效的 JSON')

export const webhookSchema = z.object({
  enabled: z.boolean(),
  url: z.union([z.literal(''), z.url({ protocol: /^https?$/, error: '请输入 http(s) 地址' })]),
  contentType: z.string().trim(),
  headers: headersSchema,
  bodyTemplate: templateSchema,
}).refine(values => !values.enabled || values.url !== '', { path: ['url'], message: '启用通知时必须填写地址' })
export type WebhookFormInput = z.input<typeof webhookSchema>
export type WebhookFormOutput = z.output<typeof webhookSchema>
