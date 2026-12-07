import { z } from 'zod'
import type { SiteGatewayState, UpdateSiteGatewayRequest } from '@/lib/api-types'

export const DEFAULT_QUALITY_SENTINEL = '__default__'
export const MAX_ORIGINS = 64
export const MAX_COLLECTIONS = 32
export const MAX_RATE_LIMIT = 100_000
export const DEFAULT_RPM = 180
export const DEFAULT_BURST = 45

export type GatewayServer = 'netease' | 'tencent'
export type GatewayCollectionType = 'playlist' | 'album'

export interface QualityOption {
  value: string
  label: string
}

const COMMON_QUALITIES: QualityOption[] = [
  { value: 'standard', label: '标准（128k）' },
  { value: 'exhigh', label: '极高（320k）' },
  { value: 'lossless', label: '无损（FLAC）' },
]

const NETEASE_EXTRA_QUALITIES: QualityOption[] = [
  { value: 'higher', label: '较高（192k · 仅网易云）' },
  { value: 'hires', label: 'Hi-Res（仅网易云）' },
  { value: 'jyeffect', label: '高清臻音（仅网易云）' },
  { value: 'sky', label: '沉浸环绕声（仅网易云）' },
  { value: 'jymaster', label: '超清母带（仅网易云）' },
  { value: 'dolby', label: '杜比全景声（仅网易云）' },
]

const TENCENT_EXTRA_QUALITIES: QualityOption[] = [
  { value: 'atmos', label: '臻品全景声（仅 QQ 音乐）' },
  { value: 'master', label: '臻品母带（仅 QQ 音乐）' },
]

export const GLOBAL_QUALITY_OPTIONS: QualityOption[] = [
  { value: DEFAULT_QUALITY_SENTINEL, label: '跟随上游默认（标准 128k）' },
  ...COMMON_QUALITIES,
  ...NETEASE_EXTRA_QUALITIES,
  ...TENCENT_EXTRA_QUALITIES,
]

export function collectionQualityOptions(server: GatewayServer): QualityOption[] {
  return [
    { value: DEFAULT_QUALITY_SENTINEL, label: '跟随全局默认' },
    ...COMMON_QUALITIES,
    ...(server === 'netease' ? NETEASE_EXTRA_QUALITIES : TENCENT_EXTRA_QUALITIES),
  ]
}

const NETEASE_QUALITY_SET = new Set(['', 'standard', '128', 'exhigh', '320', 'lossless', 'flac', 'higher', 'hires', 'jyeffect', 'sky', 'jymaster', 'dolby'])
const TENCENT_QUALITY_SET = new Set(['', 'standard', '128', 'exhigh', '320', 'lossless', 'flac', 'atmos', 'master'])

export function isQualityValidForServer(server: GatewayServer, quality: string): boolean {
  const normalized = quality.trim().toLowerCase()
  return server === 'netease' ? NETEASE_QUALITY_SET.has(normalized) : TENCENT_QUALITY_SET.has(normalized)
}

export function isValidHttpsOrigin(raw: string): boolean {
  const trimmed = raw.trim()
  if (!trimmed) return false
  try {
    const parsed = new URL(trimmed)
    return (
      parsed.protocol === 'https:'
      && parsed.hostname.length > 0
      && parsed.username === ''
      && parsed.password === ''
      && (parsed.pathname === '' || parsed.pathname === '/')
      && !trimmed.endsWith('/')
      && parsed.search === ''
      && parsed.hash === ''
    )
  } catch {
    return false
  }
}

export function parseOriginsLines(text: string): string[] {
  return text
    .split(/\r?\n/)
    .map(line => line.trim())
    .filter(Boolean)
}

const HEADER_NAME_RE = /^[!#$%&'*+\-.^_`|~0-9A-Za-z]+$/

const collectionSchema = z.object({
  server: z.enum(['netease', 'tencent']),
  type: z.enum(['playlist', 'album']),
  id: z.string().trim().min(1, '请输入歌单或专辑 ID').max(256, 'ID 长度不能超过 256 个字符'),
  quality: z.string(),
}).superRefine((value, ctx) => {
  if (value.server === 'tencent' && value.type === 'album') {
    ctx.addIssue({ code: 'custom', path: ['type'], message: 'QQ 音乐仅支持歌单（playlist）' })
  }
  if (!isQualityValidForServer(value.server, value.quality)) {
    ctx.addIssue({ code: 'custom', path: ['quality'], message: '该平台不支持所选音质档位' })
  }
})

const rateLimitNumberSchema = z.string().trim().refine(
  v => v === '' || (/^\d+$/.test(v) && Number(v) >= 0 && Number(v) <= MAX_RATE_LIMIT),
  `请输入 0 至 ${MAX_RATE_LIMIT} 的整数`,
)

export const siteGatewaySchema = z.object({
  originsText: z.string(),
  defaultQuality: z.string(),
  allowJSONLyrics: z.boolean(),
  clientIPHeader: z.string().trim().refine(v => v === '' || HEADER_NAME_RE.test(v), '请求头名称不合法（示例：X-Real-IP）'),
  rateLimitEnabled: z.boolean(),
  requestsPerMinute: rateLimitNumberSchema,
  burst: rateLimitNumberSchema,
  collections: z.array(collectionSchema).min(1, '请至少配置一个白名单歌单或专辑').max(MAX_COLLECTIONS, `最多配置 ${MAX_COLLECTIONS} 个白名单条目`),
}).superRefine((values, ctx) => {
  const origins = parseOriginsLines(values.originsText)
  if (origins.length === 0) {
    ctx.addIssue({ code: 'custom', path: ['originsText'], message: '请至少输入一个允许访问的 HTTPS 来源域名' })
  } else if (origins.length > MAX_ORIGINS) {
    ctx.addIssue({ code: 'custom', path: ['originsText'], message: `来源域名不能超过 ${MAX_ORIGINS} 个` })
  } else {
    const invalid = origins.find(o => !isValidHttpsOrigin(o))
    if (invalid) {
      ctx.addIssue({
        code: 'custom',
        path: ['originsText'],
        message: `来源域名「${invalid}」不合法：必须是完整 HTTPS Origin，不能带结尾斜杠、路径或参数`,
      })
    }
  }

  const seen = new Set<string>()
  const defaultQuality = values.defaultQuality.trim().toLowerCase()
  values.collections.forEach((item, index) => {
    const key = `${item.server}:${item.type}:${item.id.trim()}`
    if (item.id.trim()) {
      if (seen.has(key)) {
        ctx.addIssue({ code: 'custom', path: ['collections', index, 'id'], message: '白名单中存在重复条目' })
      }
      seen.add(key)
    }
    if (defaultQuality && !isQualityValidForServer(item.server, defaultQuality)) {
      ctx.addIssue({
        code: 'custom',
        path: ['defaultQuality'],
        message: `全局默认音质「${defaultQuality}」与白名单中的平台不兼容（跨平台建议使用 standard、exhigh 或 lossless）`,
      })
    }
  })
})

export type SiteGatewayFormValues = z.infer<typeof siteGatewaySchema>

export function stateToFormValues(state: SiteGatewayState): SiteGatewayFormValues {
  const cfg = state.config
  if (!cfg) {
    return {
      originsText: '',
      defaultQuality: 'standard',
      allowJSONLyrics: false,
      clientIPHeader: state.clientIPHeaderFromEnv ? state.defaultClientIPHeader : '',
      rateLimitEnabled: true,
      requestsPerMinute: String(DEFAULT_RPM),
      burst: String(DEFAULT_BURST),
      collections: [{ server: 'netease', type: 'playlist', id: '', quality: '' }],
    }
  }
  return {
    originsText: cfg.origins.join('\n'),
    defaultQuality: cfg.defaultQuality || '',
    allowJSONLyrics: cfg.allowJSONLyrics,
    clientIPHeader: cfg.clientIPHeader || '',
    rateLimitEnabled: !cfg.rateLimit.disabled,
    requestsPerMinute: String(cfg.rateLimit.requestsPerMinute || DEFAULT_RPM),
    burst: String(cfg.rateLimit.burst || DEFAULT_BURST),
    collections: cfg.collections.length > 0
      ? cfg.collections.map(c => ({
          server: c.server,
          type: c.type,
          id: c.id,
          quality: c.quality ?? '',
        }))
      : [{ server: 'netease', type: 'playlist', id: '', quality: '' }],
  }
}

export function formValuesToRequest(values: SiteGatewayFormValues, clientIPHeaderLocked: boolean): UpdateSiteGatewayRequest {
  const rpm = values.requestsPerMinute.trim() === '' ? DEFAULT_RPM : Number(values.requestsPerMinute.trim())
  const burst = values.burst.trim() === '' ? DEFAULT_BURST : Number(values.burst.trim())
  return {
    origins: parseOriginsLines(values.originsText),
    defaultQuality: values.defaultQuality.trim().toLowerCase(),
    allowJSONLyrics: values.allowJSONLyrics,
    clientIPHeader: clientIPHeaderLocked ? '' : values.clientIPHeader.trim(),
    rateLimit: {
      disabled: !values.rateLimitEnabled,
      requestsPerMinute: rpm,
      burst,
    },
    collections: values.collections.map(c => ({
      server: c.server,
      type: c.server === 'tencent' ? 'playlist' : c.type,
      id: c.id.trim(),
      ...(c.quality.trim() ? { quality: c.quality.trim().toLowerCase() } : {}),
    })),
  }
}
