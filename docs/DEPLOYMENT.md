# Deployment & Browser Client Guide

[简体中文](./DEPLOYMENT.zh-CN.md) · [Back to README](../README.md)

`openmusic-meting-api-go` supports three deployment topologies out of the box so you can run it on a single standalone VPS or behind an edge proxy like Cloudflare Workers.

---

## Choosing a Deployment Mode

| Mode | Topology | Public Browser Access | Required Proxy Secret | Ready-to-Use Templates |
| --- | --- | --- | --- | --- |
| **Mode A: Standalone Single-VPS** | Browser → Caddy / Nginx TLS → `sitegateway` (`127.0.0.1:3358`) & Admin (`127.0.0.1:3357`) | Direct public collections (`/api`), built-in per-IP rate limiting + CORS | **Not required** (leave `MUSIC_ORIGIN_SECRET` unset) | [Caddyfile.example](../deploy/Caddyfile.example), [nginx-standalone.conf.example](../deploy/nginx-standalone.conf.example) |
| **Mode B: VPS + Edge Worker** | Browser → Cloudflare Worker → Origin Nginx TLS → `sitegateway` (`127.0.0.1:3358`) | Public collections via Worker with edge origin authentication + caching | **Required** (`MUSIC_ORIGIN_SECRET` + `X-Music-Origin-Key`) | [cloudflare-worker.example.js](../deploy/cloudflare-worker.example.js), [nginx-with-worker.conf.example](../deploy/nginx-with-worker.conf.example) |
| **Mode C: Server-to-Server API** | Backend App → TLS → Main API (`127.0.0.1:3000`) | None (server-held `METING_API_TOKEN` / stored Bearer token + HMAC assertion) | N/A | See [README](../README.md#signed-api-request) |

---

## Mode A: Standalone Single-VPS (No Cloudflare Worker)

Ideal when you want to deploy a lightweight server once and point a blog, APlayer/MetingJS widget, or custom web player directly at your VPS.

1. **Configure the Site Gateway (GUI or JSON file)**:
   - **Recommended (Admin GUI, zero-downtime hot reload)**: Set `METING_SITE_GATEWAY_ADDR=127.0.0.1:3358` (no JSON file required), sign in to `/admin`, open **站点网关 (Site Gateway)**, add your allowed HTTPS `origins`, playlist/album `collections`, and global/per-collection quality caps, then click **Save** — changes apply immediately without restarting.
   - **Optional JSON file fallback**: Create `/etc/openmusic-meting/site-gateway.json` from [site-gateway.example.json](../deploy/site-gateway.example.json) and pass `METING_SITE_GATEWAY_CONFIG`. Settings saved in the admin UI take precedence over the file, and can be reset back to the file at any time.
2. Configure `meting` environment variables (leave `MUSIC_ORIGIN_SECRET` unset; `METING_API_TOKEN` is also optional when running the admin):
   ```sh
   PUBLIC_BASE_URL=https://music.example.com
   METING_DATA_DIR=/var/lib/openmusic-meting-go
   METING_NATIVE_ADMIN=true
   ADMIN_CLIENT_IP_HEADER=X-Real-IP
   SITE_GATEWAY_CLIENT_IP_HEADER=X-Real-IP
   METING_SITE_GATEWAY_ADDR=127.0.0.1:3358
   ```
3. Run `meting` with [openmusic-meting.service.example](../deploy/openmusic-meting.service.example) and put [Caddyfile.example](../deploy/Caddyfile.example) or [nginx-standalone.conf.example](../deploy/nginx-standalone.conf.example) in front of `127.0.0.1:3358` (`/api`) and `127.0.0.1:3357` (`/admin`).

**Built-in safeguards in standalone mode:**
- Strict HTTPS `Origin` allowlist + unconditional `Vary: Origin`.
- Collection & track ID whitelist (`album`, `playlist`, `url`, `pic`, `lrc`, optional `format=json` on `lrc`).
- Bounded per-IP token bucket rate limiter (`429 RATE_LIMITED` + `Retry-After` + `X-RateLimit-*` headers; default 180 req/min, burst 45).
- Short-TTL `2m` `type=url` playback redirect caching (cooperating with Safari/mobile `<audio>` `Range` probes without ever serving stale expired CDN URLs).

---

## Mode B: VPS + Cloudflare Worker

Use this mode when placing Cloudflare Workers or another trusted edge CDN in front of your VPS.

1. Generate a 32+ character shared secret and set `MUSIC_ORIGIN_SECRET` on the origin and `MUSIC_ORIGIN_KEY` as a Worker secret.
2. Set `SITE_GATEWAY_CLIENT_IP_HEADER=CF-Connecting-IP` and `ADMIN_CLIENT_IP_HEADER=CF-Connecting-IP` so rate limits and login lockouts apply per visitor rather than per Cloudflare edge POP.
3. Deploy [cloudflare-worker.example.js](../deploy/cloudflare-worker.example.js) and [nginx-with-worker.conf.example](../deploy/nginx-with-worker.conf.example).

When `MUSIC_ORIGIN_SECRET` is set, the gateway rejects any request to `/api` lacking a matching `X-Music-Origin-Key` header in constant time (`403 SITE_GATEWAY_FORBIDDEN` JSON).

---

## Lightweight Browser Client Usage

Once the gateway is running at `https://music.example.com/api`, any browser client on an allowed origin can consume it without API keys:

### 1. Fetch playlist and play with native `<audio>`

```js
const BASE = 'https://music.example.com/api'

const tracks = await fetch(`${BASE}?server=netease&type=playlist&id=123456`).then(r => {
  if (!r.ok) throw new Error(`HTTP ${r.status}`)
  return r.json()
})

const audio = new Audio(tracks[0].url) // server resolves & 302 redirects cleanly
await audio.play()
```

### 2. Fetch shared public FM recommendations (when `"fm.enabled": true`)

```js
const fmTracks = await fetch(`${BASE}?server=netease&type=fm`).then(r => r.json())
// Shared across all visitors and refreshed upstream at most once per refreshMinutes (default 15m).
// Only tracks from the active FM pool (and configured collections) are playable via type=url/lrc/pic.
```

### 3. Fetch structured JSON lyrics (when `"allowJSONLyrics": true`)

```js
const res = await fetch(`${BASE}?server=netease&type=lrc&id=${trackId}&format=json`)
const data = await res.json()
// data: { version: 1, lyric, translation, romanization, wordLyric, wordFormat, source }
```

### 3. Error handling

Gateway errors always return structured JSON (`application/json`):

```json
{"success":false,"code":"RATE_LIMITED","error":"请求过于频繁，请稍后重试"}
```

Common error codes:
- `SITE_GATEWAY_FORBIDDEN` (`403`) — Disallowed `Origin`, missing `X-Music-Origin-Key`, or unlisted track/collection.
- `RATE_LIMITED` (`429`) — Exceeded per-IP bucket; honor the `Retry-After` response header.
- `MUSIC_URL_UNAVAILABLE` (`403`) — Track has no playable source on the upstream provider (skip to next track).
- `UPSTREAM_TIMEOUT` (`504`) / `UPSTREAM_REQUEST_FAILED` (`502`) — Transient provider issue (safe to retry).

### 4. Skip external loudness probing on direct Mode C `/api` calls

If `LOUDNESS_SERVICE_URL` is configured on a server-to-server instance, direct `/api?type=url` clients prioritizing instant start over loudness normalization can append `&loudness=0` (or `loudness=false`).
