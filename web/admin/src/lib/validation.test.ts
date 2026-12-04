import { describe, expect, it } from 'vitest'
import { accountNote, charCount, cookieText, newPassword, tokenName, username, utf8Length } from '@/lib/validation'

describe('character counting', () => {
  it('counts code points like Go runes', () => {
    expect(charCount('音乐')).toBe(2)
    expect(charCount('🎵')).toBe(1)
    expect('🎵'.length).toBe(2)
    expect(utf8Length('音乐')).toBe(6)
  })
})

describe('field rules shared with the server', () => {
  it('accepts a note of 400 Chinese characters and rejects 401', () => {
    expect(accountNote.safeParse('音'.repeat(400)).success).toBe(true)
    expect(accountNote.safeParse('音'.repeat(401)).success).toBe(false)
  })

  it('limits usernames to 128 characters without separators or control characters', () => {
    expect(username.safeParse('管理员'.repeat(42)).success).toBe(true)
    expect(username.safeParse('a'.repeat(129)).success).toBe(false)
    for (const name of ['a/b', 'a\\b', 'a\tb']) expect(username.safeParse(name).success).toBe(false)
    expect(username.parse('  root  ')).toBe('root')
  })

  it('limits token names to 128 characters after trimming', () => {
    expect(tokenName.safeParse(` ${'令'.repeat(128)} `).success).toBe(true)
    expect(tokenName.safeParse('令'.repeat(129)).success).toBe(false)
    expect(tokenName.safeParse('   ').success).toBe(false)
  })

  it('needs 8 characters and at most 1024 bytes in a password', () => {
    const password = newPassword()
    expect(password.safeParse('密码密码密码密码').success).toBe(true)
    expect(password.safeParse('密码密码').success).toBe(false)
    expect(password.safeParse('密'.repeat(342)).success).toBe(false)
  })

  it('needs a single-line cookie of 10 to 7500 bytes', () => {
    expect(cookieText.safeParse('MUSIC_U=abcdef').success).toBe(true)
    expect(cookieText.safeParse('MUSIC_U=').success).toBe(false)
    expect(cookieText.safeParse('MUSIC_U=abc\ndef').success).toBe(false)
    expect(cookieText.safeParse('a'.repeat(7501)).success).toBe(false)
  })
})
