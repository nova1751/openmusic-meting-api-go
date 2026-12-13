import { z } from 'zod'
import type { SiteGatewayState, UpdateSiteGatewayRequest } from '@/lib/api-types'

export const DEFAULT_QUALITY_SENTINEL = '__default__'
export const MAX_ORIGINS = 64
export const MAX_COLLECTIONS = 32
export const MAX_RATE_LIMIT = 100_000
export const DEFAULT_RPM = 180
export const DEFAULT_BURST = 45
export const DEFAULT_FM_REFRESH = 15
export const MIN_FM_REFRESH = 5
export const MAX_FM_REFRESH = 120

export type GatewayServer = 'netease' | 'tencent' | 'kugou' | 'qishui'
export type GatewayCollectionType = 'playlist' | 'album' | 'song'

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
  { value: 'hires', label: 'Hi-Res（网易云 / 酷狗）' },
  { value: 'jyeffect', label: '高清臻音（仅网易云）' },
  { value: 'sky', label: '沉浸环绕声（仅网易云）' },
  { value: 'jymaster', label: '超清母带（仅网易云）' },
  { value: 'dolby', label: '杜比全景声（仅网易云）' },
]

const TENCENT_EXTRA_QUALITIES: QualityOption[] = [
  { value: 'atmos', label: '臻品全景声（QQ / 酷狗 / 汽水）' },
  { value: 'master', label: '臻品母带（QQ / 酷狗）' },
]

const KUGOU_EXTRA_QUALITIES: QualityOption[] = [
  { value: 'hires', label: 'Hi-Res（酷狗）' },
  { value: 'atmos', label: '蝰蛇全景声 2.0（酷狗）' },
  { value: 'master', label: '母带（酷狗）' },
  { value: 'viper_atmos', label: '蝰蛇全景声（viper_atmos）' },
  { value: 'viper_tape', label: '蝰蛇母带（viper_tape）' },
  { value: 'viper_clear', label: '蝰蛇超清（viper_clear）' },
  { value: 'viper_hifi', label: '蝰蛇 HiFi（viper_hifi）' },
  { value: 'acappella', label: '人声伴奏（acappella）' },
  { value: 'multitrack', label: '多轨音质（multitrack）' },
]

const QISHUI_EXTRA_QUALITIES: QualityOption[] = [
  { value: 'atmos', label: '全景声（汽水）' },
  { value: 'studio', label: '录音室音质（仅汽水）' },
]

export const GLOBAL_QUALITY_OPTIONS: QualityOption[] = [
  { value: DEFAULT_QUALITY_SENTINEL, label: '跟随上游默认（标准 128k）' },
  ...COMMON_QUALITIES,
  ...NETEASE_EXTRA_QUALITIES,
  ...TENCENT_EXTRA_QUALITIES,
  { value: 'studio', label: '录音室音质（仅汽水）' },
]

export const MAX_QUALITY_OPTIONS: QualityOption[] = [
  { value: DEFAULT_QUALITY_SENTINEL, label: '禁止自选（锁定默认音质）' },
  ...COMMON_QUALITIES,
  { value: 'hires', label: 'Hi-Res（网易云 / 酷狗，其他平台最高无损）' },
]

export function collectionQualityOptions(server: GatewayServer): QualityOption[] {
  const extra =
    server === 'netease'
      ? NETEASE_EXTRA_QUALITIES
      : server === 'tencent'
        ? TENCENT_EXTRA_QUALITIES
        : server === 'kugou'
          ? KUGOU_EXTRA_QUALITIES
          : QISHUI_EXTRA_QUALITIES
  return [
    { value: DEFAULT_QUALITY_SENTINEL, label: '跟随全局默认' },
    ...COMMON_QUALITIES,
    ...extra,
  ]
}

const QUALITY_SETS: Record<GatewayServer, Set<string>> = {
  netease: new Set(['', 'standard', '128', 'exhigh', '320', 'lossless', 'flac', 'higher', 'hires', 'jyeffect', 'sky', 'jymaster', 'dolby']),
  tencent: new Set(['', 'standard', '128', 'exhigh', '320', 'lossless', 'flac', 'atmos', 'master']),
  kugou: new Set(['', 'standard', '128', 'exhigh', '320', 'lossless', 'flac', 'hires', 'atmos', 'master', 'viper_atmos', 'viper_tape', 'viper_clear', 'viper_hifi', 'acappella', 'multitrack']),
  qishui: new Set(['', 'standard', '128', 'exhigh', '320', 'lossless', 'flac', 'atmos', 'studio']),
}

export function isQualityValidForServer(server: GatewayServer, quality: string): boolean {
  return QUALITY_SETS[server].has(quality.trim().toLowerCase())
}

export const GATEWAY_SERVER_LABELS: Record<GatewayServer, string> = {
  netease: '网易云音乐',
  tencent: 'QQ 音乐',
  kugou: '酷狗音乐',
  qishui: '汽水音乐',
}

export const GATEWAY_TYPE_LABELS: Record<GatewayCollectionType, string> = {
  playlist: '歌单',
  album: '专辑',
  song: '单曲',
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

export interface ParsedCollectionLink {
  server: GatewayServer
  type: GatewayCollectionType
  id: string
}

/**
 * Extracts platform, type and numeric ID when an operator pastes a NetEase or
 * QQ Music share URL into the collection ID box.
 */
export function parseCollectionLink(raw: string): ParsedCollectionLink | null {
  const trimmed = raw.trim()
  if (!trimmed.startsWith('http://') && !trimmed.startsWith('https://')) {
    return null
  }
  let parsed: URL
  try {
    parsed = new URL(trimmed)
  } catch {
    return null
  }
  const host = parsed.hostname.toLowerCase()
  const fullPath = `${parsed.pathname}${parsed.hash}`.toLowerCase()

  if (host === 'music.163.com' || host.endsWith('.music.163.com')) {
    // Handle /playlist?id=123, /album?id=123, /song?id=123 and hash variants.
    let id = parsed.searchParams.get('id')?.trim() ?? ''
    if (!id && parsed.hash.includes('?')) {
      const hashQuery = parsed.hash.slice(parsed.hash.indexOf('?') + 1)
      id = new URLSearchParams(hashQuery).get('id')?.trim() ?? ''
    }
    if (!id || !/^\d+$/.test(id)) return null
    if (fullPath.includes('/album')) {
      return { server: 'netease', type: 'album', id }
    }
    if (fullPath.includes('/song')) {
      return { server: 'netease', type: 'song', id }
    }
    if (fullPath.includes('/playlist')) {
      return { server: 'netease', type: 'playlist', id }
    }
    return null
  }

  if (host === 'y.qq.com' || host.endsWith('.y.qq.com')) {
    const queryId = parsed.searchParams.get('id')?.trim() ?? ''
    if (queryId && /^\d+$/.test(queryId) && (fullPath.includes('taoge') || fullPath.includes('playlist'))) {
      return { server: 'tencent', type: 'playlist', id: queryId }
    }
    const plMatch = parsed.pathname.match(/\/playlist\/(\d+)(?:\/|$)/i)
    if (plMatch?.[1]) {
      return { server: 'tencent', type: 'playlist', id: plMatch[1] }
    }
    const songMatch = parsed.pathname.match(/\/songDetail\/([A-Za-z0-9]+)(?:\/|$)/i)
    if (songMatch?.[1]) {
      return { server: 'tencent', type: 'song', id: songMatch[1] }
    }
    return null
  }

  if (host === 'kugou.com' || host.endsWith('.kugou.com')) {
    const gcid = (parsed.searchParams.get('global_collection_id') || parsed.searchParams.get('global_specialid') || '').trim()
    if (gcid) {
      return { server: 'kugou', type: 'playlist', id: gcid }
    }
    const specialId = parsed.searchParams.get('specialid')?.trim() ?? ''
    if (/^\d+$/.test(specialId)) {
      return { server: 'kugou', type: 'playlist', id: specialId }
    }
    const listMatch = parsed.pathname.match(/\/songlist\/([^/]+)/i)
    if (listMatch?.[1]) {
      return { server: 'kugou', type: 'playlist', id: listMatch[1] }
    }
    return null
  }

  if (host === 'music.douyin.com' || host === 'qishui.douyin.com' || host.endsWith('.qishui.com') || host === 'qishui.com') {
    const playlistId = parsed.searchParams.get('playlist_id')?.trim() ?? ''
    if (/^\d+$/.test(playlistId)) {
      return { server: 'qishui', type: 'playlist', id: playlistId }
    }
    const trackId = parsed.searchParams.get('track_id')?.trim() ?? ''
    if (/^\d+$/.test(trackId)) {
      return { server: 'qishui', type: 'song', id: trackId }
    }
    return null
  }

  return null
}

const HEADER_NAME_RE = /^[!#$%&'*+\-.^_`|~0-9A-Za-z]+$/

const collectionSchema = z.object({
  server: z.enum(['netease', 'tencent', 'kugou', 'qishui']),
  type: z.enum(['playlist', 'album', 'song']),
  id: z.string().trim().min(1, '请输入歌单、专辑或单曲 ID').max(256, 'ID 长度不能超过 256 个字符'),
  quality: z.string(),
}).superRefine((value, ctx) => {
  if (value.server !== 'netease' && value.type === 'album') {
    ctx.addIssue({ code: 'custom', path: ['type'], message: '仅网易云音乐支持专辑（album）' })
  }
  if (!isQualityValidForServer(value.server, value.quality)) {
    ctx.addIssue({ code: 'custom', path: ['quality'], message: '该平台不支持所选音质档位' })
  }
})

const rateLimitNumberSchema = z.string().trim().refine(
  v => v === '' || (/^\d+$/.test(v) && Number(v) >= 0 && Number(v) <= MAX_RATE_LIMIT),
  `请输入 0 至 ${MAX_RATE_LIMIT} 的整数`,
)

const fmRefreshSchema = z.string().trim().refine(
  v => v === '' || (/^\d+$/.test(v) && Number(v) >= MIN_FM_REFRESH && Number(v) <= MAX_FM_REFRESH),
  `请输入 ${MIN_FM_REFRESH} 至 ${MAX_FM_REFRESH} 分钟的整数`,
)

export const siteGatewaySchema = z.object({
  originsText: z.string(),
  defaultQuality: z.string(),
  maxQuality: z.string(),
  allowJSONLyrics: z.boolean(),
  clientIPHeader: z.string().trim().refine(v => v === '' || HEADER_NAME_RE.test(v), '请求头名称不合法（示例：X-Real-IP）'),
  rateLimitEnabled: z.boolean(),
  requestsPerMinute: rateLimitNumberSchema,
  burst: rateLimitNumberSchema,
  fmEnabled: z.boolean(),
  fmNetease: z.boolean(),
  fmTencent: z.boolean(),
  fmKugou: z.boolean(),
  fmQishui: z.boolean(),
  fmRefreshMinutes: fmRefreshSchema,
  fmQuality: z.string(),
  collections: z.array(collectionSchema).max(MAX_COLLECTIONS, `最多配置 ${MAX_COLLECTIONS} 个白名单条目`),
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

  if (values.collections.length === 0 && !values.fmEnabled) {
    ctx.addIssue({ code: 'custom', path: ['collections'], message: '请至少配置一个白名单歌单或专辑，或启用公开共享 FM 池' })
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

  if (values.fmEnabled) {
    const fmServers: GatewayServer[] = []
    if (values.fmNetease) fmServers.push('netease')
    if (values.fmTencent) fmServers.push('tencent')
    if (values.fmKugou) fmServers.push('kugou')
    if (values.fmQishui) fmServers.push('qishui')
    if (fmServers.length === 0) {
      ctx.addIssue({ code: 'custom', path: ['fmEnabled'], message: '启用公开共享 FM 池时，请至少选择一个音乐平台' })
    }
    const fmQuality = values.fmQuality.trim().toLowerCase()
    for (const s of fmServers) {
      if (fmQuality) {
        if (!isQualityValidForServer(s, fmQuality)) {
          ctx.addIssue({
            code: 'custom',
            path: ['fmQuality'],
            message: `共享 FM 音质「${fmQuality}」与所选平台不兼容（跨平台建议使用 standard、exhigh 或 lossless）`,
          })
        }
      } else if (defaultQuality && !isQualityValidForServer(s, defaultQuality)) {
        ctx.addIssue({
          code: 'custom',
          path: ['defaultQuality'],
          message: `全局默认音质「${defaultQuality}」与共享 FM 所选平台不兼容`,
        })
      }
    }
  }
})

export type SiteGatewayFormValues = z.infer<typeof siteGatewaySchema>

export function stateToFormValues(state: SiteGatewayState): SiteGatewayFormValues {
  const cfg = state.config
  if (!cfg) {
    return {
      originsText: '',
      defaultQuality: 'standard',
      maxQuality: '',
      allowJSONLyrics: false,
      clientIPHeader: state.clientIPHeaderFromEnv ? state.defaultClientIPHeader : '',
      rateLimitEnabled: true,
      requestsPerMinute: String(DEFAULT_RPM),
      burst: String(DEFAULT_BURST),
      fmEnabled: false,
      fmNetease: true,
      fmTencent: false,
      fmKugou: false,
      fmQishui: false,
      fmRefreshMinutes: String(DEFAULT_FM_REFRESH),
      fmQuality: '',
      collections: [{ server: 'netease', type: 'playlist', id: '', quality: '' }],
    }
  }
  const fmServers = cfg.fm?.servers ?? []
  return {
    originsText: cfg.origins.join('\n'),
    defaultQuality: cfg.defaultQuality || '',
    maxQuality: cfg.maxQuality || '',
    allowJSONLyrics: cfg.allowJSONLyrics,
    clientIPHeader: cfg.clientIPHeader || '',
    rateLimitEnabled: !cfg.rateLimit.disabled,
    requestsPerMinute: String(cfg.rateLimit.requestsPerMinute || DEFAULT_RPM),
    burst: String(cfg.rateLimit.burst || DEFAULT_BURST),
    fmEnabled: Boolean(cfg.fm?.enabled),
    fmNetease: fmServers.includes('netease'),
    fmTencent: fmServers.includes('tencent'),
    fmKugou: fmServers.includes('kugou'),
    fmQishui: fmServers.includes('qishui'),
    fmRefreshMinutes: String(cfg.fm?.refreshMinutes || DEFAULT_FM_REFRESH),
    fmQuality: cfg.fm?.quality || '',
    collections: cfg.collections.map(c => ({
      server: c.server,
      type: c.type,
      id: c.id,
      quality: c.quality ?? '',
    })),
  }
}

export function formValuesToRequest(values: SiteGatewayFormValues, clientIPHeaderLocked: boolean): UpdateSiteGatewayRequest {
  const rpm = values.requestsPerMinute.trim() === '' ? DEFAULT_RPM : Number(values.requestsPerMinute.trim())
  const burst = values.burst.trim() === '' ? DEFAULT_BURST : Number(values.burst.trim())
  const fmRefresh = values.fmRefreshMinutes.trim() === '' ? DEFAULT_FM_REFRESH : Number(values.fmRefreshMinutes.trim())
  const fmServers: GatewayServer[] = []
  if (values.fmNetease) fmServers.push('netease')
  if (values.fmTencent) fmServers.push('tencent')
  if (values.fmKugou) fmServers.push('kugou')
  if (values.fmQishui) fmServers.push('qishui')
  return {
    origins: parseOriginsLines(values.originsText),
    defaultQuality: values.defaultQuality.trim().toLowerCase(),
    maxQuality: values.maxQuality.trim().toLowerCase(),
    allowJSONLyrics: values.allowJSONLyrics,
    clientIPHeader: clientIPHeaderLocked ? '' : values.clientIPHeader.trim(),
    rateLimit: {
      disabled: !values.rateLimitEnabled,
      requestsPerMinute: rpm,
      burst,
    },
    fm: {
      enabled: values.fmEnabled,
      servers: fmServers,
      refreshMinutes: fmRefresh,
      quality: values.fmQuality.trim().toLowerCase(),
    },
    collections: values.collections.map(c => ({
      server: c.server,
      type: c.server !== 'netease' && c.type === 'album' ? 'playlist' : c.type,
      id: c.id.trim(),
      ...(c.quality.trim() ? { quality: c.quality.trim().toLowerCase() } : {}),
    })),
  }
}
