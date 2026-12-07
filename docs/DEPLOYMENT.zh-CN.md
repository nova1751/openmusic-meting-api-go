# 部署架构与轻量浏览器客户端接入指南

[English](./DEPLOYMENT.md) · [返回 README](../README.zh-CN.md)

`openmusic-meting-api-go` 原生支持三种部署模式：既可以**单台 VPS 裸跑反向代理（无需 Cloudflare Worker）**直接服务轻量浏览器端，也完全兼容在边缘叠加 Cloudflare Worker。

---

## 部署模式对比

| 模式 | 拓扑结构 | 浏览器直接访问 | 边缘密钥 `MUSIC_ORIGIN_SECRET` | 开箱模板 |
| --- | --- | --- | --- | --- |
| **模式 A：单机 VPS 直连** | 浏览器 → Caddy / Nginx TLS → `sitegateway`（`127.0.0.1:3358`）& Admin（`127.0.0.1:3357`） | 直接请求白名单歌单/音频（`/api`），内置 IP 限流与 CORS | **无需设置**（留空即可开启直连模式） | [Caddyfile.example](../deploy/Caddyfile.example)、[nginx-standalone.conf.example](../deploy/nginx-standalone.conf.example) |
| **模式 B：VPS + Cloudflare Worker** | 浏览器 → Cloudflare Worker → 源站 Nginx TLS → `sitegateway`（`127.0.0.1:3358`） | 经 Worker 注入鉴权头并可叠 Edge 缓存 | **必选**（校验 `X-Music-Origin-Key` 防绕过） | [cloudflare-worker.example.js](../deploy/cloudflare-worker.example.js)、[nginx-with-worker.conf.example](../deploy/nginx-with-worker.conf.example) |
| **模式 C：服务端鉴权 API** | 业务后端 → TLS → 主服务（`127.0.0.1:3000`） | 无（后端持有 `METING_API_TOKEN` 或管理台 Token + HMAC 签名） | 不适用 | 见 [README 签名请求](../README.zh-CN.md#签名请求) |

---

## 模式 A：单机 VPS 直接部署（不依赖 Cloudflare Worker）

适合开源用户直接在自己的 VPS 上部署一套服务，让个人博客、APlayer/MetingJS 或自写轻量网页端直接访问。

1. **配置站点网关（推荐直接用后台 GUI，免重启热生效）**：
   - **后台可视化管理（推荐）**：只需设置 `METING_SITE_GATEWAY_ADDR=127.0.0.1:3358`（无需手动编写 JSON 文件），登录 `/admin` 后进入 **站点网关** 页面，直接配置允许跨域的 HTTPS `origins`、白名单歌单/专辑、全局及单歌单音质上限与限流参数，保存即刻热生效。
   - **静态 JSON 文件兜底（可选）**：也可基于 [site-gateway.example.json](../deploy/site-gateway.example.json) 创建 `/etc/openmusic-meting/site-gateway.json` 并通过 `METING_SITE_GATEWAY_CONFIG` 加载；后台保存的配置优先于文件，且随时可一键恢复为文件配置。
2. 配置 `meting` 环境变量（无需配置 `MUSIC_ORIGIN_SECRET`；启用后台时 `METING_API_TOKEN` 也可省略，网关会自动签发进程内临时令牌）：
   ```sh
   PUBLIC_BASE_URL=https://music.example.com
   METING_DATA_DIR=/var/lib/openmusic-meting-go
   METING_NATIVE_ADMIN=true
   ADMIN_CLIENT_IP_HEADER=X-Real-IP
   SITE_GATEWAY_CLIENT_IP_HEADER=X-Real-IP
   METING_SITE_GATEWAY_ADDR=127.0.0.1:3358
   ```
3. 使用 [openmusic-meting.service.example](../deploy/openmusic-meting.service.example) 启动并加固 `systemd` 服务，并在前端架设 [Caddyfile.example](../deploy/Caddyfile.example) 或 [nginx-standalone.conf.example](../deploy/nginx-standalone.conf.example)，将 `/api` 反代至 `127.0.0.1:3358`，`/admin` 反代至 `127.0.0.1:3357`。

**单机直连模式内置保护：**
- 严格 HTTPS `Origin` 白名单与无条件 `Vary: Origin`（防缓存投毒）。
- 仅放行白名单内的歌单/专辑及其媒体资源（`url`、`pic`、`lrc`、可选 `format=json`）。
- 内置有界内存的按 IP 令牌桶限流（超限返回 `429 RATE_LIMITED` 与 `Retry-After`，默认每分钟 180 次、突发 45 次）。
- `type=url` 具备 2 分钟短时缓存与 `singleflight` 并发合并（只缓存有效 302，绝不返回过期直链，同时消除 Safari `<audio>` 二次探测回源）。

---

## 模式 B：VPS + Cloudflare Worker 边缘代理

适合将流量先过 Cloudflare Worker 做全球 TLS/缓存/边缘防护再回源的场景。

1. 生成 32 位以上随机共享密钥，分别设为源站环境变量 `MUSIC_ORIGIN_SECRET` 与 Worker Secret `MUSIC_ORIGIN_KEY`。
2. 设置 `SITE_GATEWAY_CLIENT_IP_HEADER=CF-Connecting-IP` 与 `ADMIN_CLIENT_IP_HEADER=CF-Connecting-IP`，确保限流和登录锁按真实访客 IP 独立统计。
3. 使用 [cloudflare-worker.example.js](../deploy/cloudflare-worker.example.js) 与 [nginx-with-worker.conf.example](../deploy/nginx-with-worker.conf.example)。

当设置了 `MUSIC_ORIGIN_SECRET` 时，网关会严格常量时间校验 `X-Music-Origin-Key`，任何绕过 Worker 的源站直连请求都会收到 `403 SITE_GATEWAY_FORBIDDEN` JSON 错误。

---

## 轻量浏览器客户端接入示例

网关就绪后，白名单域名下的浏览器前端无需任何 API Token 即可直接调用 `https://music.example.com/api`：

### 1. 拉取歌单并用原生 `<audio>` 播放

```js
const BASE = 'https://music.example.com/api'

const tracks = await fetch(`${BASE}?server=netease&type=playlist&id=123456`).then(r => {
  if (!r.ok) throw new Error(`HTTP ${r.status}`)
  return r.json()
})

const audio = new Audio(tracks[0].url) // 网关自动 302 重定向至有效音源直链
await audio.play()
```

### 2. 拉取公开共享 FM 漫游池（需在后台或配置中开启 `fm.enabled`）

```js
const fmTracks = await fetch(`${BASE}?server=netease&type=fm`).then(r => r.json())
// 所有访客共享同一批缓存推荐，按 refreshMinutes（默认 15 分钟）最多回源上游 1 次；
// 仅放行当前缓冲池及白名单歌单内的曲目音频、歌词与封面，陌生歌曲 ID 仍返回 403。
```

### 3. 获取结构化 JSON 歌词（需开启 `"allowJSONLyrics": true`）

```js
const res = await fetch(`${BASE}?server=netease&type=lrc&id=${trackId}&format=json`)
const data = await res.json()
// data: { version: 1, lyric, translation, romanization, wordLyric, wordFormat, source }
```

### 3. 统一 JSON 错误处理

网关所有异常响应均返回标准 JSON（`application/json`）：

```json
{"success":false,"code":"RATE_LIMITED","error":"请求过于频繁，请稍后重试"}
```

常见错误码：
- `SITE_GATEWAY_FORBIDDEN`（`403`）：`Origin` 不在白名单、缺少 `X-Music-Origin-Key` 或请求了未授权的歌单/歌曲。
- `RATE_LIMITED`（`429`）：触发单 IP 限流，按 `Retry-After` 等待后再重试。
- `MUSIC_URL_UNAVAILABLE`（`403`）：上游暂无该曲可用版权/音质，客户端可直接跳过播放下一首。
- `UPSTREAM_TIMEOUT`（`504`）/ `UPSTREAM_REQUEST_FAILED`（`502`）：上游瞬时故障，可重试。

### 4. 直连 `/api` 时按需跳过外置响度分析

如果后端启用了 `LOUDNESS_SERVICE_URL`，追求秒开首播的客户端可在直连 `/api?type=url` 请求中附带 `&loudness=0`（或 `loudness=false`）跳过外置响度分析阻塞。
