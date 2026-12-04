import { describe, expect, it } from 'vitest'
import { headersSchema, webhookSchema } from './schemas'

const base = { enabled: true, url: 'https://hooks.example.com/x', contentType: '', headers: '', bodyTemplate: '' }

describe('webhook headers', () => {
  it('treats empty text as no headers', () => {
    expect(headersSchema.parse('  ')).toEqual({})
  })

  it('parses a string map', () => {
    expect(headersSchema.parse('{"Authorization": "Bearer x"}')).toEqual({ Authorization: 'Bearer x' })
  })

  it('rejects invalid JSON', () => {
    const result = headersSchema.safeParse('{Authorization}')
    expect(result.success).toBe(false)
    expect(result.error?.issues[0].message).toBe('请求头必须是有效的 JSON')
  })

  it('rejects arrays and non-string values', () => {
    for (const text of ['["a"]', '{"X-Retry": 3}']) {
      const result = headersSchema.safeParse(text)
      expect(result.error?.issues[0].message).toBe('请求头必须是值为字符串的 JSON 对象')
    }
  })
})

describe('webhook form', () => {
  it('outputs headers as an object ready for the API', () => {
    const result = webhookSchema.parse({ ...base, headers: '{"X-Key": "1"}' })
    expect(result.headers).toEqual({ 'X-Key': '1' })
  })

  it('requires a URL while enabled', () => {
    const result = webhookSchema.safeParse({ ...base, url: '' })
    expect(result.error?.issues).toEqual([expect.objectContaining({ path: ['url'], message: '启用通知时必须填写地址' })])
    expect(webhookSchema.safeParse({ ...base, enabled: false, url: '' }).success).toBe(true)
  })

  it('only accepts http(s) URLs', () => {
    expect(webhookSchema.safeParse({ ...base, url: 'ftp://example.com' }).success).toBe(false)
  })

  it('requires the body template to be JSON', () => {
    expect(webhookSchema.safeParse({ ...base, bodyTemplate: '{"text": "{{message}}"}' }).success).toBe(true)
    expect(webhookSchema.safeParse({ ...base, bodyTemplate: 'text={{message}}' }).success).toBe(false)
  })
})
