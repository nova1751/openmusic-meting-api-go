<div align="center">

# OpenMusic Meting API Go

**Self-hosted Meting-compatible music API for NetEase, QQ Music, Kugou and Qishui — one static binary with a built-in admin.**

[![CI](https://img.shields.io/github/actions/workflow/status/nova1751/openmusic-meting-api-go/ci.yml?branch=main&label=CI&logo=githubactions&logoColor=white)](https://github.com/nova1751/openmusic-meting-api-go/actions/workflows/ci.yml)
[![Release](https://img.shields.io/github/v/release/nova1751/openmusic-meting-api-go?sort=semver&logo=github)](https://github.com/nova1751/openmusic-meting-api-go/releases/latest)
[![Container](https://img.shields.io/badge/ghcr.io-image-2496ED?logo=docker&logoColor=white)](https://github.com/nova1751/openmusic-meting-api-go/pkgs/container/openmusic-meting-api-go)
[![Go version](https://img.shields.io/github/go-mod/go-version/nova1751/openmusic-meting-api-go?logo=go&logoColor=white)](./go.mod)
[![License: MIT](https://img.shields.io/github/license/nova1751/openmusic-meting-api-go?color=blue)](./LICENSE)

[简体中文](./README.zh-CN.md) · [Deployment Guide](./docs/DEPLOYMENT.md) · [Releases](https://github.com/nova1751/openmusic-meting-api-go/releases) · [Migration guide (Chinese)](./docs/MIGRATE_NODE_TO_GO.md)

</div>

A Go port of [OpenMusic-Meting-API](https://github.com/qq01-hub/OpenMusic-Meting-API) with native adapters for NetEase, QQ Music, Qishui Music, and Kugou Music. It is a single static binary: state lives in an embedded SQLite database, and the admin UI is built into the binary.

## Features

- **NetEase Cloud Music**: tracks, playlists, albums, search, artists, radio, cover art, and plain or structured lyrics.
- **Four providers** (NetEase, QQ Music, Kugou, Qishui): catalog, playback and FM. Playback depends on provider credentials and, for Qishui, a signer.
- **Private room mode**: `/admin/openmusic` and `/admin/fm` serve music and FM with the room's own provider credentials, bypassing the cache.
- **Qishui audio**: source mode, decryption and range requests.
- **Admin UI**: provider accounts, QR login, API tokens, users and roles, 2FA, contributions, monitoring, webhooks and backups. QR login runs in pure Go for NetEase, QQ and Kugou; Qishui login and QQ verification are guided in your local Chrome.
- **Website gateway**: collection and origin allowlists, per-IP rate limiting and short-lived playback URL caching, hot-reloaded from the admin. See the [Deployment Guide](./docs/DEPLOYMENT.md).
- **OpenMusic auth**: token and request signing.
- **Node.js migration**: one-time import of an OpenMusic-Meting-API data directory. See [Migrating from Node.js](#migrating-from-nodejs).
- **Health checks**: `/livez` (liveness) and `/readyz` (readiness).

## Quick start

Building from source requires Go 1.26 or later. The container builds and CI use Go 1.27.4.

```sh
git clone https://github.com/nova1751/openmusic-meting-api-go.git
cd openmusic-meting-api-go
```

**POSIX shell with OpenSSL**

```sh
export METING_API_TOKEN="$(openssl rand -hex 32)"
go run ./cmd/meting
```

**PowerShell**

```powershell
$tokenBytes = [byte[]]::new(32)
$rng = [System.Security.Cryptography.RandomNumberGenerator]::Create()
try { $rng.GetBytes($tokenBytes) } finally { $rng.Dispose() }
$env:METING_API_TOKEN = [System.BitConverter]::ToString($tokenBytes).Replace('-', '').ToLowerInvariant()
go run ./cmd/meting
```

The service listens on `127.0.0.1:3000` by default. In another terminal, check readiness with `curl -fsS http://127.0.0.1:3000/readyz` or, in PowerShell, `Invoke-RestMethod http://127.0.0.1:3000/readyz`. Both health endpoints are available without a token.

### Signed API request

By default, `/api` requires a Bearer token and a signed OpenMusic assertion. In a terminal with the same `METING_API_TOKEN`, run this Python 3 example to search NetEase Cloud Music. Sign the exact path and query string sent on the wire.

```sh
python3 - <<'PY'
import base64
import hashlib
import hmac
import json
import os
import secrets
import time
import urllib.parse
import urllib.request

def b64url(value):
    return base64.urlsafe_b64encode(value).decode().rstrip("=")

token = os.environ["METING_API_TOKEN"]
query = urllib.parse.urlencode({
    "server": "netease", "type": "search", "id": "海阔天空", "limit": 3,
})
target = "/api?" + query
claims = {
    "v": 1, "sub": "openmusic:system", "purpose": "system",
    "ts": int(time.time()), "nonce": b64url(secrets.token_bytes(18)),
}
assertion = b64url(json.dumps(claims, separators=(",", ":")).encode())
payload = "\n".join([assertion, "GET", target, hashlib.sha256(b"").hexdigest()])
signature = b64url(hmac.new(token.encode(), payload.encode(), hashlib.sha256).digest())
request = urllib.request.Request("http://127.0.0.1:3000" + target, headers={
    "Authorization": "Bearer " + token,
    "X-OpenMusic-Assertion": assertion,
    "X-OpenMusic-Signature": signature,
})
with urllib.request.urlopen(request, timeout=50) as response:
    print(response.read().decode())
PY
```

To check signing on your local service, set `target = "/test"` in the example. This endpoint returns `{"api":"/api","status":"ok"}` without contacting NetEase.

Keep the token on the server. See the [OpenMusic authorization protocol](https://github.com/qq01-hub/OpenMusic-Meting-API/blob/fb1d08dcf81ea1f63a75fb344f7a60b49492d9f5/docs/OPENMUSIC_AUTH.md) for the signing and request rules, and the [implementation notes (Chinese)](./docs/IMPLEMENTATION.md) for response formats and compatibility details.

### Configuration

The service keeps state in one of two ways.

- **Account files**, for a stateless deployment: set `METING_API_TOKEN` and point `NETEASE_ACCOUNTS_FILE` (and the other `*_ACCOUNTS_FILE` variables) at JSON files. Nothing is written to disk.
- **Data directory**, for everything else: set `METING_DATA_DIR`. Accounts, API tokens, admin users and settings live in a SQLite database there and are managed in the admin.

The two cannot be combined. In the account-file mode, list each account with its actual tier (`free`, `vip` or `svip`); the provider decides playback eligibility. At most one account per file can have `fmPriority`. On Unix, restrict the files to mode `0600`.

```json
[
  {"cookie": "MUSIC_U=<account credential>", "membership": "vip", "fmPriority": true}
]
```

QQ Music, Kugou and Qishui use the same format with `TENCENT_ACCOUNTS_FILE`, `KUGOU_ACCOUNTS_FILE` and `QISHUI_ACCOUNTS_FILE`.

| Environment variable | Default | Purpose |
| --- | --- | --- |
| `PORT` | `3000` | Port used when `LISTEN_ADDR` is unset |
| `LISTEN_ADDR` | `127.0.0.1:$PORT` | Full listen address. The container image sets `:3000`. The admin and the website gateway require a loopback address. |
| `METING_API_TOKEN` | Unset | Fixed API token with at least 32 non-whitespace characters. Optional with `METING_DATA_DIR` (tokens created in the admin work alongside it); also optional for the internal site gateway, which generates an ephemeral in-process token when unset. |
| `OPENMUSIC_AUTH_ENABLED` | Admin setting, else `true` | Require signed assertions. When set, it overrides the admin setting. Bearer authentication still applies when `false`. |
| `METING_DATA_DIR` | Unset | Directory for the database, the credential key, backups and the Qishui audio cache |
| `METING_IMPORT_NODE_DIR` | Unset | Node.js data directory to import into an empty database on first start; it is only read. Needs `METING_DATA_DIR`. |
| `METING_COOKIE_KEY_FILE` | `<data dir>/cookie-encryption.key`, created on first start | Credential encryption key: 32 bytes as hex or base64 |
| `METING_COOKIE_ENCRYPTION_KEY` | Unset | The same key from the environment; takes precedence over the file and is not included in backups. The service refuses to start with a key other than the one the database was created with. |
| `METING_NATIVE_ADMIN` | `false` | Serve the admin. Needs `METING_DATA_DIR`, an HTTPS `PUBLIC_BASE_URL` and a loopback `LISTEN_ADDR`. |
| `ADMIN_CLIENT_IP_HEADER` | Unset | Header in which the reverse proxy passes the client address (`X-Forwarded-For` or `X-Real-IP`), used for login lockouts. See [Data directory and admin](#data-directory-and-admin). |
| `ADMIN_USERNAME`, `ADMIN_PASSWORD` | `admin`, unset | Create the first administrator when the database has no users. The password needs at least 8 characters. |
| `NETEASE_ACCOUNTS_FILE` | Unset | NetEase account file for the account-file mode |
| `TENCENT_ACCOUNTS_FILE`, `KUGOU_ACCOUNTS_FILE`, `QISHUI_ACCOUNTS_FILE` | Unset | Account files for the other providers |
| `QISHUI_SIGNER_URL`, `LOUDNESS_SERVICE_URL` | Unset | Fallback service addresses; values saved in the admin take precedence. Direct `/api?type=url` callers can append `&loudness=0` to skip external loudness probing. |
| `METING_SITE_GATEWAY_CONFIG` | Unset | Optional fallback website gateway JSON file; values saved in the admin UI (`站点网关`) take precedence and hot-reload without restarting |
| `METING_SITE_GATEWAY_ADDR` | `127.0.0.1:3358` | Loopback-only website gateway listener (set explicitly to start the listener even before creating a config in the admin UI) |
| `MUSIC_ORIGIN_SECRET` | Unset | Shared key (`>= 32` chars) for edge proxies such as Cloudflare Workers (`X-Music-Origin-Key`). Leave unset for direct standalone single-VPS reverse-proxy deployments. |
| `SITE_GATEWAY_CLIENT_IP_HEADER` | Falls back to `ADMIN_CLIENT_IP_HEADER` | Reverse-proxy client IP header (`X-Real-IP`, `X-Forwarded-For`, or `CF-Connecting-IP`) used by the gateway's per-IP rate limiter |
| `PUBLIC_BASE_URL` | Request origin | Public base URL used in generated resource links. It can include a path prefix. |
| `REQUEST_TIMEOUT` | `45s` | Timeout for each API request |
| `NETEASE_DJ_PAGE_DELAY_MS` | `400` | Delay in milliseconds between NetEase radio page requests |

`LEGACY_URL`, `LEGACY_BRIDGE_KEY`, `METING_NODE_DATA_DIR` and `METING_NODE_TOKEN_NAME` belonged to the removed Node.js compatibility mode. The service refuses to start while any of them is set and names the replacement.

### Data directory and admin

`METING_DATA_DIR` contains:

| Path | Contents |
| --- | --- |
| `meting.db` | SQLite database (WAL mode). Provider credentials are encrypted with AES-256-GCM; API tokens are stored as SHA-256 hashes and passwords as Argon2id. |
| `cookie-encryption.key` | Credential key, created with mode `0600` unless a key is configured |
| `backups/<time>/` | Consistent database snapshots, plus a copy of the key file when it lives in the data directory. The newest seven are kept. |
| `meting.db.v<N>-<time>.bak` | Snapshot taken before a schema upgrade from version N, for rolling back to the previous release. Delete it once the upgrade is confirmed. |
| `qishui-audio-cache/` | Bounded cache for decrypted Qishui audio |

Only one process may use a data directory at a time. With backups enabled in the admin settings, a snapshot is taken at startup, after account, token or user changes, and shortly after local midnight. Back up the key separately when it comes from `METING_COOKIE_ENCRYPTION_KEY` or from a `METING_COOKIE_KEY_FILE` outside the data directory; backups never copy it out of where you put it.

The admin is served at `/admin` by default; the path can be changed in its settings. It uses same-origin HttpOnly sessions with CSRF protection, so put it behind a TLS reverse proxy whose public origin matches `PUBLIC_BASE_URL`, and do not expose the loopback listener directly. Failed logins lock a username only for the client that guessed wrong, and lock a client that guesses many usernames. Set `ADMIN_CLIENT_IP_HEADER` to the one header your proxy writes with the client address: `X-Real-IP` for nginx with `proxy_set_header X-Real-IP $remote_addr`, or `X-Forwarded-For` for Caddy or nginx with `$proxy_add_x_forwarded_for` (the rightmost entry is used). Only that header is trusted, because a proxy passes other client-supplied headers through. Without it every visitor shares the proxy's address, so a lockout applies to everyone. QQ account renewal requires saved device and refresh credentials. The service does not run headless Chromium: NetEase, QQ and Kugou support direct QR login in Go, while Qishui login and QQ interactive verification guide operators to use their own local Chrome browser.

The optional website gateway restricts collections and media IDs, checks HTTPS `Origin` headers, enforces a built-in per-IP token bucket rate limiter, caches short-lived playback URLs (2m), and optionally enforces `MUSIC_ORIGIN_SECRET` (`X-Music-Origin-Key`) when fronted by an edge proxy such as Cloudflare Workers. Collections, per-collection quality limits, allowed origins, JSON lyrics and rate limits can be managed and hot-reloaded live from the admin UI (`Site Gateway`), with `METING_SITE_GATEWAY_CONFIG` acting as an optional read-only fallback; see [Deployment & Browser Client Guide](./docs/DEPLOYMENT.md) and [deploy templates](./deploy).

## Upgrading from v0.3.x

The Node.js compatibility mode is gone. The service refuses to start while any of `LEGACY_URL`, `LEGACY_BRIDGE_KEY`, `METING_NODE_DATA_DIR`, `METING_NODE_TOKEN_NAME` or `ADMIN_PATH` is set, and says what replaces it. `compose.yaml` no longer passes these variables, so with Docker Compose that check cannot see them: remove them from `.env` yourself, set the admin path in the admin settings, and import the Node.js data as described below.

## Migrating from Node.js

Point `METING_IMPORT_NODE_DIR` at a copy of the OpenMusic-Meting-API data directory. On the first start with an empty database, the service imports administrators (including 2FA), provider accounts, API tokens, settings and monitoring history, then logs a summary and any entries it skipped. Each upstream user keeps one account: when the Node.js data holds several, the operator's is kept over a contribution, then a valid one, then the most recently updated. Later starts see existing data and skip the import, so the variable can stay set. Existing passwords keep working and are rehashed with Argon2id on the next login; existing API tokens remain valid.

The import only reads the Node.js directory, and the Go service never writes back to it. After cutover, changes exist only in SQLite, so rolling back to Node.js means returning to the data as it was before the import. The [migration guide (Chinese)](./docs/MIGRATE_NODE_TO_GO.md) covers backup, verification, cutover and rollback.

## Docker Compose

`compose.yaml` runs the service with a data volume and the admin enabled. The admin requires a loopback listener, so the container uses host networking and listens on `127.0.0.1:$PORT`; put a TLS reverse proxy on the host in front of it. Host networking needs Linux, or Docker Desktop with host networking turned on.

```sh
cp .env.example .env
# Set PUBLIC_BASE_URL and ADMIN_PASSWORD before starting.
docker compose up -d --build --wait
curl -fsS http://127.0.0.1:3000/readyz
```

To import a Node.js data directory on the first start, make a copy readable by UID 65532, set `NODE_DATA_COPY` in `.env`, and add the import override:

```sh
docker compose -f compose.yaml -f compose.import.yaml up -d --build --wait
docker compose logs meting | grep -i import
```

## Release binaries and container images

[GitHub Releases](https://github.com/nova1751/openmusic-meting-api-go/releases) provides AMD64 and ARM64 binaries for Linux, macOS, and Windows. Download the archive and `SHA256SUMS` into the same directory and run `sha256sum -c --ignore-missing SHA256SUMS` where GNU coreutils is available. Run `meting --version` after extraction to check the version.

Releases also include container archives for Linux AMD64 and ARM64. Verify them against `SHA256SUMS.docker` and import your archive with `docker load -i <archive>`. To deploy the matching image from GHCR, configure `.env` as above and set the release version.

```sh
export METING_VERSION=<release tag>
docker compose -f compose.yaml -f compose.release.yaml pull
docker compose -f compose.yaml -f compose.release.yaml up -d --no-build --wait
```

If the GHCR packages are private, authenticate before pulling. Public packages support anonymous pulls. See [GitHub Packages visibility and access](https://docs.github.com/en/packages/learn-github-packages/configuring-a-packages-access-control-and-visibility).

## Development

```sh
go vet ./...
go test -race ./...
go build ./cmd/meting
```

The SQLite driver is pure Go (`modernc.org/sqlite`), so builds stay `CGO_ENABLED=0`. Schema changes go in a new
numbered file in `internal/store/migrations`; applied files must not be edited.

### Admin UI

The native admin UI lives in `web/admin` (React, Vite, Tailwind CSS, shadcn/ui and TanStack Query). Its build
output, `internal/nativeadmin/ui/dist`, is not committed: CI, the Dockerfile and `scripts/build-release.sh` build it
and embed it into the binary. A plain `go build` without it still works, but the admin page then answers
`503 admin UI is not built`; use the Vite dev server below during development.

```sh
cd web/admin
pnpm install
pnpm run lint
pnpm test
pnpm run build   # only needed for a self-contained local binary; writes ../../internal/nativeadmin/ui/dist
```

The admin API contract is defined once in Go, in `internal/adminapi`. After changing it, regenerate the
TypeScript types and commit them; CI fails when they are stale.

```sh
go generate ./internal/adminapi   # writes web/admin/src/lib/api-types.ts
```

For day-to-day development, run `meting` with `METING_NATIVE_ADMIN=true` and start the Vite dev server. It proxies
`/admin/api` to `ADMIN_BACKEND` and sets its `Origin` to `ADMIN_ORIGIN`, which must equal
`PUBLIC_BASE_URL`. Open `http://localhost:5173/admin/`.

```sh
ADMIN_BACKEND=http://127.0.0.1:3000 ADMIN_ORIGIN=https://music.example.com pnpm dev
```

UI primitives in `web/admin/src/components/ui` are lean Tailwind + Radix UI components (derived from shadcn/ui and trimmed to the exports used by the admin). Keep the CSP `nonce` on `SelectPrimitive.Viewport` in `select.tsx` and avoid inline style attributes.

The release workflow builds and verifies archives from version tags and publishes the multi-architecture Linux container image. To build the release archives locally, use a Buildx builder that supports the Docker exporter.

```sh
./scripts/build-release.sh v0.1.0
docker buildx create --name meting-release --driver docker-container
BUILDX_BUILDER=meting-release ./scripts/build-docker-release.sh v0.1.0
```

## Credits

The Go port is maintained by [nova1751](https://github.com/nova1751). It follows the API contract and selected NetEase request formats from [OpenMusic-Meting-API at `fb1d08d`](https://github.com/qq01-hub/OpenMusic-Meting-API/tree/fb1d08dcf81ea1f63a75fb344f7a60b49492d9f5). The upstream package credits xizeyoupan as its author and declares MIT. This is an independent community project with no affiliation with the upstream project or the supported music services. See [NOTICE.md](./NOTICE.md) for upstream and third-party attribution.

## License

The Go implementation is licensed under [MIT](./LICENSE). See [NOTICE.md](./NOTICE.md) for third-party licenses.
