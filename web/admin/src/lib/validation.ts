import { z } from 'zod'

// Field rules shared with the Go admin (internal/nativeadmin). The server
// counts characters as Unicode code points (Go runes), so these do too rather
// than using String.length, which counts UTF-16 units.

/** Number of Unicode code points, matching Go's utf8.RuneCountInString. */
export const charCount = (value: string) => [...value].length

const UTF8_ENCODER = new TextEncoder()

/** Size in UTF-8 bytes, matching Go's len for a string. */
export const utf8Length = (value: string) => UTF8_ENCODER.encode(value).length

const maxChars = (limit: number, message: string) =>
  z.string().refine(value => charCount(value) <= limit, message)

/** users.go validUsername: 1–128 characters, no path separators or control characters. */
export const username = z.string().trim()
  .min(1, '请输入用户名')
  .pipe(maxChars(128, '用户名最多 128 个字符'))
  .refine(value => !/[/\\\r\n\t\0]/.test(value), '用户名不能包含 /、\\ 或换行等控制字符')

/** password.go validPassword: at least 8 characters and at most 1024 bytes. */
export const newPassword = (label = '密码') => z.string()
  .refine(value => charCount(value) >= 8, `${label}至少 8 个字符`)
  .refine(value => utf8Length(value) <= 1024, `${label}过长`)

/** tokens.go tokenName: 1–128 characters after trimming. */
export const tokenName = z.string().trim()
  .min(1, '请输入 Token 名称')
  .pipe(maxChars(128, '名称最多 128 个字符'))

/** accounts.go: notes up to 400 characters. */
export const accountNote = z.string().trim().pipe(maxChars(400, '备注最多 400 个字符'))

/** accounts.go cookieFormat: one line of 10–7500 bytes. */
export const cookieText = z.string()
  .refine(value => charCount(value) >= 10, 'Cookie 过短，请粘贴完整的 Cookie')
  .refine(value => utf8Length(value) <= 7500, 'Cookie 过长')
  .refine(value => !/[\r\n]/.test(value), 'Cookie 必须在同一行，请删除换行')
