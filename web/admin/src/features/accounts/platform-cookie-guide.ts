import type { Platform } from '@/lib/api-types'

export interface CookieGuide {
  title: string
  loginUrl: string
  loginLabel: string
  steps: string[]
  note?: string
}

export const PLATFORM_COOKIE_GUIDES: Record<Platform, CookieGuide> = {
  netease: {
    title: '在本机 Chrome 获取网易云音乐 Cookie',
    loginUrl: 'https://music.163.com/',
    loginLabel: 'music.163.com',
    steps: [
      '在本机 Chrome 打开并登录 music.163.com，按 F12 打开开发者工具。',
      '切换到 Network（网络）标签并刷新页面，任选一条发往 music.163.com 的请求。',
      '在 Headers（请求头）中找到 Cookie 字段并复制完整内容（必须包含 MUSIC_U 或 MUSIC_A）。',
    ],
  },
  tencent: {
    title: '在本机 Chrome 获取 QQ 音乐 Cookie',
    loginUrl: 'https://y.qq.com/',
    loginLabel: 'y.qq.com',
    steps: [
      '在本机 Chrome 打开并登录 y.qq.com，按 F12 打开开发者工具。',
      '切换到 Application（应用）→ Cookies → y.qq.com，查看 uin 与 qqmusic_key（或 qm_keyst）。',
      '按格式拼接粘贴，例如：uin=123456; qqmusic_key=Q_H_L_...（建议使用扫码登录以保留续期凭证）。',
    ],
    note: '手工粘贴的 QQ 音乐 Cookie 如缺少扫码设备信息，后续将无法自动续期。',
  },
  kugou: {
    title: '在本机 Chrome 获取酷狗音乐 Cookie',
    loginUrl: 'https://www.kugou.com/',
    loginLabel: 'kugou.com',
    steps: [
      '在本机 Chrome 登录酷狗音乐网页版或从客户端请求中复制 Cookie。',
      '必须包含 token 与 userid 字段；建议同时保留 vip_token、vip_type、dfid 与 KUGOU_API_MID。',
    ],
    note: 'SVIP 音质会在校验与播放时单独验证，不会仅按普通 VIP 判定。',
  },
  qishui: {
    title: '在本机 Chrome 获取汽水音乐 Cookie',
    loginUrl: 'https://music.douyin.com/qishui',
    loginLabel: '汽水音乐网页版',
    steps: [
      '在本机 Chrome 打开并登录汽水音乐网页版（music.douyin.com/qishui 或 qishui.com）。',
      '按 F12 打开开发者工具，切换到 Network（网络）标签并刷新页面，任选一条发往汽水接口的请求。',
      '在 Headers（请求头）中复制完整 Cookie 粘贴到上方输入框。',
    ],
    note: '服务端不运行无头浏览器，汽水音乐需在本机 Chrome 登录后粘贴 Cookie（至少包含 sessionid、sessionid_ss、sid_guard 或 sid_tt 之一）。',
  },
}
