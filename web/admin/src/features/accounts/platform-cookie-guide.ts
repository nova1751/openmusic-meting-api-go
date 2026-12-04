import type { Platform } from '@/lib/api-types'

export interface CookieGuide {
  title: string
  steps: string[]
  note?: string
}

export const PLATFORM_COOKIE_GUIDES: Record<Platform, CookieGuide> = {
  netease: {
    title: '网易云音乐 Cookie 获取方法',
    steps: [
      '在浏览器打开并登录 music.163.com，按 F12 打开开发者工具。',
      '切换到 Network（网络）标签并刷新页面，任选一条发往 music.163.com 的请求。',
      '在 Headers（请求头）中找到 Cookie 字段并复制完整内容（必须包含 MUSIC_U 或 MUSIC_A）。',
    ],
  },
  tencent: {
    title: 'QQ 音乐 Cookie 获取方法',
    steps: [
      '在浏览器打开并登录 y.qq.com，按 F12 打开开发者工具。',
      '切换到 Application（应用）→ Cookies → y.qq.com，查看 uin 与 qqmusic_key（或 qm_keyst）。',
      '按格式拼接粘贴，例如：uin=123456; qqmusic_key=Q_H_L_...（建议使用扫码登录以保留续期凭证）。',
    ],
    note: '手工粘贴的 QQ 音乐 Cookie 如缺少扫码设备信息，后续将无法自动续期。',
  },
  kugou: {
    title: '酷狗音乐 Cookie 获取方法',
    steps: [
      '从已登录的酷狗客户端或可信请求中复制 Cookie。',
      '必须包含 token 与 userid 字段；建议同时保留 vip_token、vip_type、dfid 与 KUGOU_API_MID。',
    ],
    note: 'SVIP 音质会在校验与播放时单独验证，不会仅按普通 VIP 判定。',
  },
  qishui: {
    title: '汽水音乐 Cookie 获取方法',
    steps: [
      '在浏览器打开并登录 qishui.com（或直接在后台使用扫码登录）。',
      '打开开发者工具 Application（应用）→ Cookies → qishui.com，复制完整 Cookie。',
    ],
    note: 'Cookie 至少需包含 sessionid、sessionid_ss、sid_guard 或 sid_tt 之一。',
  },
}
