<div align="center">

# OpenMusic Meting API Go

**自托管、兼容 Meting 的音乐 API，支持网易云、QQ 音乐、酷狗和汽水音乐 —— 单个静态二进制，内置管理后台。**

[![CI](https://img.shields.io/github/actions/workflow/status/nova1751/openmusic-meting-api-go/ci.yml?branch=main&label=CI&logo=githubactions&logoColor=white)](https://github.com/nova1751/openmusic-meting-api-go/actions/workflows/ci.yml)
[![Release](https://img.shields.io/github/v/release/nova1751/openmusic-meting-api-go?sort=semver&logo=github)](https://github.com/nova1751/openmusic-meting-api-go/releases/latest)
[![Container](https://img.shields.io/badge/ghcr.io-image-2496ED?logo=docker&logoColor=white)](https://github.com/nova1751/openmusic-meting-api-go/pkgs/container/openmusic-meting-api-go)
[![Go version](https://img.shields.io/github/go-mod/go-version/nova1751/openmusic-meting-api-go?logo=go&logoColor=white)](./go.mod)
[![License: MIT](https://img.shields.io/github/license/nova1751/openmusic-meting-api-go?color=blue)](./LICENSE)

[English](./README.md) · [部署与客户端指南](./docs/DEPLOYMENT.zh-CN.md) · [发行版本](https://github.com/nova1751/openmusic-meting-api-go/releases) · [迁移指南](./docs/MIGRATE_NODE_TO_GO.md)

</div>

[OpenMusic-Meting-API](https://github.com/qq01-hub/OpenMusic-Meting-API) 的 Go 移植版，原生接入网易云、QQ 音乐、酷狗和汽水音乐。服务是一个静态二进制文件：状态保存在内嵌的 SQLite 数据库中，管理后台也编译进二进制。

## 功能

- **网易云音乐**：歌曲、歌单、专辑、搜索、歌手、电台、封面，以及普通和结构化歌词。
- **四平台**（网易云、QQ 音乐、酷狗、汽水）：曲库、取链和漫游。取链依赖授权账号，汽水还需要签名服务。
- **房间私有模式**：`/admin/openmusic` 和 `/admin/fm` 使用房间自带的音源凭证提供音乐和漫游，不经过缓存。
- **汽水音频**：音频源信息、解密和范围读取。
- **管理后台**：音源账号、扫码登录、API Token、多用户与角色、双重验证、共享账号、监测、Webhook 和备份。网易云、QQ、酷狗支持纯 Go 扫码；汽水登录与 QQ 交互验证引导在本机 Chrome 完成。
- **站点网关**：歌单与来源域名白名单、按 IP 限流、音频直链短缓存，可在后台热更新。见 [部署与客户端指南](./docs/DEPLOYMENT.zh-CN.md)。
- **OpenMusic 鉴权**：令牌和请求签名。
- **Node.js 迁移**：一次性导入 OpenMusic-Meting-API 数据目录，见 [从 Node.js 迁移](#从-nodejs-迁移)。
- **健康检查**：`/livez`（存活）和 `/readyz`（就绪）。

## 快速开始

从源码构建需要 Go 1.26 或更高版本。容器构建和 CI 使用 Go 1.27.4。

```sh
git clone https://github.com/nova1751/openmusic-meting-api-go.git
cd openmusic-meting-api-go
```

**POSIX Shell（需要 OpenSSL）**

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

服务默认监听 `127.0.0.1:3000`。在另一个终端运行 `curl -fsS http://127.0.0.1:3000/readyz` 检查就绪状态。PowerShell 下可用 `Invoke-RestMethod http://127.0.0.1:3000/readyz`。两个健康检查端点均可直接访问。

### 签名请求

`/api` 默认要求 Bearer 令牌和已签名的 OpenMusic 断言。在设有相同 `METING_API_TOKEN` 的终端运行以下 Python 3 示例，即可搜索网易云歌曲。签名使用的路径和查询字符串须与实际发送的内容完全一致。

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

如果只想验证本地签名，把示例中的目标改为 `target = "/test"`。该端点直接返回 `{"api":"/api","status":"ok"}`，无需访问网易云。

请将令牌保留在服务端。签名和请求规则见 [OpenMusic 授权协议](https://github.com/qq01-hub/OpenMusic-Meting-API/blob/fb1d08dcf81ea1f63a75fb344f7a60b49492d9f5/docs/OPENMUSIC_AUTH.md)，响应格式和兼容差异见 [实现说明](./docs/IMPLEMENTATION.md)。

### 配置

服务有两种保存状态的方式。

- **账号文件**，适合无状态部署：设置 `METING_API_TOKEN`，并用 `NETEASE_ACCOUNTS_FILE` 等 `*_ACCOUNTS_FILE` 变量指向 JSON 文件。服务不写磁盘。
- **数据目录**，适合其他情况：设置 `METING_DATA_DIR`。账号、API Token、后台用户和设置保存在该目录的 SQLite 数据库中，通过管理后台维护。

两种方式不能同时使用。使用账号文件时，`membership` 按实际会员档位填写 `free`、`vip` 或 `svip`，播放权益由平台校验。每个文件最多一个账号启用 `fmPriority`。在 Unix 上将文件权限设为 `0600`。

```json
[
  {"cookie": "MUSIC_U=<账号凭证>", "membership": "vip", "fmPriority": true}
]
```

QQ、酷狗、汽水使用同样的格式，分别由 `TENCENT_ACCOUNTS_FILE`、`KUGOU_ACCOUNTS_FILE` 和 `QISHUI_ACCOUNTS_FILE` 加载。

| 环境变量 | 默认值 | 用途 |
| --- | --- | --- |
| `PORT` | `3000` | 未设置 `LISTEN_ADDR` 时使用的端口 |
| `LISTEN_ADDR` | `127.0.0.1:$PORT` | 完整监听地址。容器镜像设为 `:3000`。管理后台和网站网关要求回环地址。 |
| `METING_API_TOKEN` | 未设置 | 至少 32 个非空白字符的固定 API 令牌。设置了 `METING_DATA_DIR` 时可选，后台创建的 Token 与它同时有效；仅启用网站网关时也可选（未设置时自动签发进程内临时令牌）。 |
| `OPENMUSIC_AUTH_ENABLED` | 后台设置，否则为 `true` | 是否要求签名断言。设置后优先于后台设置。设为 `false` 后仍校验 Bearer 令牌。 |
| `METING_DATA_DIR` | 未设置 | 保存数据库、凭据密钥、备份和汽水音频缓存的目录 |
| `METING_IMPORT_NODE_DIR` | 未设置 | 首次启动且数据库为空时导入的 Node.js 数据目录，只读不写。需要同时设置 `METING_DATA_DIR`。 |
| `METING_COOKIE_KEY_FILE` | `<数据目录>/cookie-encryption.key`，首次启动时生成 | 凭据加密密钥文件，内容为 32 字节的 hex 或 base64 |
| `METING_COOKIE_ENCRYPTION_KEY` | 未设置 | 通过环境变量提供同一密钥；优先于密钥文件，不进入备份。密钥与创建数据库时的不一致时，服务拒绝启动。 |
| `METING_NATIVE_ADMIN` | `false` | 启用管理后台。需要 `METING_DATA_DIR`、HTTPS `PUBLIC_BASE_URL` 和回环 `LISTEN_ADDR`。 |
| `ADMIN_CLIENT_IP_HEADER` | 未设置 | 反向代理传递客户端地址的请求头（`X-Forwarded-For` 或 `X-Real-IP`），用于登录失败锁定，见下文管理后台说明 |
| `ADMIN_USERNAME`、`ADMIN_PASSWORD` | `admin`、未设置 | 数据库中没有用户时创建第一个管理员，密码至少 8 个字符 |
| `NETEASE_ACCOUNTS_FILE` | 未设置 | 账号文件模式的网易云账号 |
| `TENCENT_ACCOUNTS_FILE`、`KUGOU_ACCOUNTS_FILE`、`QISHUI_ACCOUNTS_FILE` | 未设置 | 其他平台的账号文件 |
| `QISHUI_SIGNER_URL`、`LOUDNESS_SERVICE_URL` | 未设置 | 外置服务的后备地址；后台保存的值优先。直连 `/api?type=url` 客户端可附加 `&loudness=0` 跳过响度探测 |
| `METING_SITE_GATEWAY_CONFIG` | 未设置 | 可选的网站网关兜底 JSON 配置文件；在管理后台「站点网关」保存后优先使用数据库配置并免重启热生效 |
| `METING_SITE_GATEWAY_ADDR` | `127.0.0.1:3358` | 网站网关监听地址（只允许回环地址）；显式设置后即使无配置文件也会开启监听，便于直接在后台 GUI 完成配置 |
| `MUSIC_ORIGIN_SECRET` | 未设置 | 网站网关与 Cloudflare Worker 等边缘代理的共享密钥（至少 32 字节）；单机 VPS 反代直连模式留空即可 |
| `SITE_GATEWAY_CLIENT_IP_HEADER` | 默认沿用 `ADMIN_CLIENT_IP_HEADER` | 反向代理传递客户端 IP 的请求头（如 `X-Real-IP`、`X-Forwarded-For`、`CF-Connecting-IP`），用于网站网关按 IP 限流 |
| `PUBLIC_BASE_URL` | 当前请求的协议和主机 | 生成资源链接时使用的公开基址，可包含子路径。 |
| `REQUEST_TIMEOUT` | `45s` | 每个 API 请求的总时限 |
| `NETEASE_DJ_PAGE_DELAY_MS` | `400` | 网易云电台分页请求之间的间隔，单位为毫秒 |

`LEGACY_URL`、`LEGACY_BRIDGE_KEY`、`METING_NODE_DATA_DIR` 和 `METING_NODE_TOKEN_NAME` 属于已删除的 Node.js 兼容模式。设置了其中任意一个时，服务拒绝启动并提示替代方式。

### 数据目录与管理后台

`METING_DATA_DIR` 中包含：

| 路径 | 内容 |
| --- | --- |
| `meting.db` | SQLite 数据库（WAL 模式）。音源凭据用 AES-256-GCM 加密，API Token 只保存 SHA-256 摘要，密码使用 Argon2id。 |
| `cookie-encryption.key` | 凭据密钥；未另行配置时以 `0600` 权限生成 |
| `backups/<时间>/` | 数据库的一致性快照；密钥文件位于数据目录内时附带其副本。保留最近 7 份 |
| `meting.db.v<N>-<时间>.bak` | 从第 N 版表结构升级前的快照，用于回退到上一个版本。确认升级无误后可删除 |
| `qishui-audio-cache/` | 有容量上限的汽水解密音频缓存 |

同一数据目录同一时间只能由一个进程使用。后台设置中开启备份后，服务在启动时、账号/Token/用户变更后以及本地每天零点后创建快照。密钥通过 `METING_COOKIE_ENCRYPTION_KEY` 提供，或 `METING_COOKIE_KEY_FILE` 位于数据目录之外时，需要单独备份密钥；备份不会把它复制到别处。

管理后台默认位于 `/admin`，可在后台设置中修改路径。后台使用同源 HttpOnly 会话和 CSRF 防护，应部署在 TLS 反向代理之后，代理的公开源站须与 `PUBLIC_BASE_URL` 一致，不要直接暴露回环监听端口。登录失败只会对猜错的客户端锁定该用户名，猜测大量用户名的客户端本身也会被锁定。请把 `ADMIN_CLIENT_IP_HEADER` 设为代理写入客户端地址的那一个请求头：nginx 配置 `proxy_set_header X-Real-IP $remote_addr` 时用 `X-Real-IP`；Caddy 或 nginx 使用 `$proxy_add_x_forwarded_for` 时用 `X-Forwarded-For`（取最右侧一项）。只信任这一个请求头，因为代理会原样转发客户端自带的其他请求头。未设置时所有访客共用代理的地址，锁定会作用于所有人。QQ 续期需要已保存的设备档案和续期凭据。服务端不运行无头 Chromium：网易云、QQ 与酷狗均支持纯 Go 扫码登录，汽水账号添加与 QQ 交互验证则在后台引导管理员在本机 Chrome 中完成。

网站网关仅放行配置中的歌单、专辑和对应媒体 ID，严格校验 HTTPS `Origin`，内置按 IP 限流与 2 分钟音频直链短缓存；歌单白名单、单歌单音质限制、来源域名、逐字歌词与限流参数均可直接在 `/admin` 后台「站点网关」页面可视化修改并免重启热生效（`METING_SITE_GATEWAY_CONFIG` 可作为兜底文件配置）。同时支持单机 VPS 直连 Nginx/Caddy（无需 `MUSIC_ORIGIN_SECRET`）或接入 Cloudflare Worker 边缘代理（配置 `MUSIC_ORIGIN_SECRET` 校验 `X-Music-Origin-Key`）。完整接入方式见 [部署与轻量浏览器客户端接入指南](./docs/DEPLOYMENT.zh-CN.md) 与 [deploy/](./deploy)。

## 从 v0.3.x 升级

Node.js 兼容模式已移除。设置了 `LEGACY_URL`、`LEGACY_BRIDGE_KEY`、`METING_NODE_DATA_DIR`、`METING_NODE_TOKEN_NAME` 或 `ADMIN_PATH` 时，服务拒绝启动并提示替代方式。`compose.yaml` 不再传入这些变量，所以使用 Docker Compose 时这项检查看不到它们：请自行从 `.env` 中删除，在后台设置中修改后台路径，并按下文导入 Node.js 数据。

## 从 Node.js 迁移

将 `METING_IMPORT_NODE_DIR` 指向 OpenMusic-Meting-API 数据目录的副本。数据库为空时首次启动会导入管理员（含双重验证）、音源账号、API Token、设置和监测记录，并在日志中输出汇总和被跳过的条目。同一平台用户只保留一个账号：Node.js 数据中有多个时，管理员添加的优先于共享账号，其次保留有效的，再其次保留最近更新的。之后启动时数据库已有数据，导入自动跳过，因此该变量可以一直保留。原密码继续可用，下次登录时改用 Argon2id 重新哈希；原 API Token 继续有效。

导入只读取 Node.js 目录，Go 服务也不会回写。切换后的改动只存在于 SQLite 中，回滚到 Node.js 只能回到导入前的数据。备份、验收、切换和回滚步骤见 [迁移指南](./docs/MIGRATE_NODE_TO_GO.md)。

## Docker Compose

`compose.yaml` 启动带数据卷和管理后台的服务。管理后台要求回环监听，因此容器使用 host 网络，监听 `127.0.0.1:$PORT`，由宿主机上的 TLS 反向代理对外提供服务。host 网络需要 Linux，或开启了 host 网络功能的 Docker Desktop。

```sh
cp .env.example .env
# 启动前设置 PUBLIC_BASE_URL 和 ADMIN_PASSWORD。
docker compose up -d --build --wait
curl -fsS http://127.0.0.1:3000/readyz
```

首次启动时导入 Node.js 数据目录：准备一份 UID 65532 可读的副本，在 `.env` 中设置 `NODE_DATA_COPY`，再叠加导入配置。

```sh
docker compose -f compose.yaml -f compose.import.yaml up -d --build --wait
docker compose logs meting | grep -i import
```

## 预编译发行包与容器镜像

[GitHub Releases](https://github.com/nova1751/openmusic-meting-api-go/releases) 提供 Linux、macOS 和 Windows 的 AMD64、ARM64 发行包。将发行包和 `SHA256SUMS` 下载到同一目录，在有 GNU coreutils 的环境中运行 `sha256sum -c --ignore-missing SHA256SUMS` 校验。解压后可运行 `meting --version` 确认版本。

发行页还提供 Linux AMD64 和 ARM64 的容器归档。按 `SHA256SUMS.docker` 校验后，用 `docker load -i <归档文件>` 导入。要从 GHCR 部署同版本的镜像，先按上节配置 `.env`，再设置版本。

```sh
export METING_VERSION=<发行标签>
docker compose -f compose.yaml -f compose.release.yaml pull
docker compose -f compose.yaml -f compose.release.yaml up -d --no-build --wait
```

GHCR 容器包为私有时，需要登录后才能拉取。公开包支持匿名拉取。参见 [GitHub Packages 可见性和访问权限](https://docs.github.com/zh/packages/learn-github-packages/configuring-a-packages-access-control-and-visibility)。

## 开发

```sh
go vet ./...
go test -race ./...
go build ./cmd/meting
```

SQLite 驱动是纯 Go 实现（`modernc.org/sqlite`），构建保持 `CGO_ENABLED=0`。修改表结构时在 `internal/store/migrations`
中新增带编号的文件，已发布的迁移文件不能修改。

### 管理后台前端

原生管理后台位于 `web/admin`（React、Vite、Tailwind CSS、shadcn/ui 和 TanStack Query）。构建产物
`internal/nativeadmin/ui/dist` 不提交到仓库，由 CI、Dockerfile 和 `scripts/build-release.sh` 临时构建并嵌入二进制文件。
未构建前端时 `go build` 依然可用，但管理页面会返回 `503 admin UI is not built`；本地开发请使用下面的 Vite 开发服务器。

```sh
cd web/admin
pnpm install
pnpm run lint
pnpm test
pnpm run build   # 仅在需要本地自包含二进制时执行；输出到 ../../internal/nativeadmin/ui/dist
```

管理接口的契约只在 Go 的 `internal/adminapi` 中定义一次。修改后重新生成 TypeScript 类型并提交；类型过期时 CI 会失败。

```sh
go generate ./internal/adminapi   # 输出到 web/admin/src/lib/api-types.ts
```

日常开发时，先以 `METING_NATIVE_ADMIN=true` 运行 `meting`，再启动 Vite 开发服务器。它把 `/admin/api`
请求代理到 `ADMIN_BACKEND`，并把 `Origin` 改为 `ADMIN_ORIGIN`（必须与 `PUBLIC_BASE_URL` 相同）。然后打开 `http://localhost:5173/admin/`。

```sh
ADMIN_BACKEND=http://127.0.0.1:3000 ADMIN_ORIGIN=https://music.example.com pnpm dev
```

`web/admin/src/components/ui` 下的基础组件为精简后的 Tailwind + Radix UI 封装（源自 shadcn/ui 并裁剪了未使用的子组件）。修改时请保留 `select.tsx` 中 `SelectPrimitive.Viewport` 上的 CSP `nonce`，并避免引入内联 `style` 属性。

发布工作流根据版本标签构建并校验发行包，然后发布多架构 Linux 容器镜像。本地构建 Docker 归档需要支持 Docker 导出器的 Buildx 构建器。

```sh
./scripts/build-release.sh v0.1.0
docker buildx create --name meting-release --driver docker-container
BUILDX_BUILDER=meting-release ./scripts/build-docker-release.sh v0.1.0
```

## 致谢

Go 移植版由 [nova1751](https://github.com/nova1751) 维护，沿用了 [OpenMusic-Meting-API 的 `fb1d08d` 版本](https://github.com/qq01-hub/OpenMusic-Meting-API/tree/fb1d08dcf81ea1f63a75fb344f7a60b49492d9f5) 的接口约定和部分网易云请求格式。上游软件包标注的作者为 xizeyoupan，并声明采用 MIT 许可证。本项目是独立的社区项目，与上游项目和所支持的音乐平台均无隶属关系。上游和第三方署名见 [NOTICE.md](./NOTICE.md)。

## 许可证

Go 实现采用 [MIT 许可证](./LICENSE)。第三方许可证见 [NOTICE.md](./NOTICE.md)。
