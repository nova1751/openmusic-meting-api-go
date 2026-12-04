import type { Membership, Platform, Role } from '@/lib/api-types'

export const PLATFORMS: { value: Platform; label: string }[] = [
  { value: 'netease', label: '网易云音乐' },
  { value: 'tencent', label: 'QQ 音乐' },
  { value: 'kugou', label: '酷狗音乐' },
  { value: 'qishui', label: '汽水音乐' },
]

export const PLATFORM_VALUES = PLATFORMS.map(platform => platform.value) as [Platform, ...Platform[]]

export const platformLabel = (value: string) =>
  PLATFORMS.find(platform => platform.value === value)?.label ?? value

export const ROLE_LABELS: Record<Role, string> = { admin: '管理员', user: '普通用户' }

export const MEMBERSHIP_LABELS: Record<Membership, string> = { free: '免费', vip: 'VIP', svip: 'SVIP' }
