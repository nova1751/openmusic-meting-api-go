# 实现说明

## 服务结构

| 目录 | 职责 |
| --- | --- |
| `cmd/meting` | 加载配置，打开数据库，组装依赖，复用出站连接，捕获 SIGINT 和 SIGTERM 后有界关闭 |
| `internal/config` | 解析和验证环境变量及账号文件模式的 JSON；拒绝已删除的兼容模式变量 |
| `internal/httpapi` | HTTP 路由、参数校验、签名入口、状态码映射、歌词格式和资源链接 |
| `internal/auth` | Bearer、HMAC、断言时效及 nonce 防重放 |
| `internal/music` | 请求与响应类型、音质规则、账号选择、失效切换与 FM 冷却 |
| `internal/netease` | 网易云 API 请求、分页、字段转换、取链和歌词回退 |
| `internal/tencent` | QQ 曲库、取链、FM、MQTT 5 扫码与续期 |
| `internal/kugou` | 酷狗签名请求、曲库、KRC、取链和扫码 |
| `internal/qishui` | 汽水曲库、漫游、签名取链、音频解密和 Chromium 扫码 |
| `internal/store` | SQLite 存储：迁移、用户、账号、Token、设置、监测记录、凭据加密和快照 |
| `internal/nodeimport` | 把 Node.js 数据目录读成快照，供空数据库一次性导入；只读 |
| `internal/adminapi` | 管理接口的 JSON 契约，生成前端的 TypeScript 类型 |
| `internal/nativeadmin` | 管理接口、会话、双重验证、扫码、监测、Webhook 和备份 |
| `internal/sitegateway` | 面向受限站点的歌单及媒体 ID 白名单 |

管理页使用 `go-qrcode` 在本机生成二维码，QQ 扫码使用 MQTT 5 WebSocket，汽水扫码使用 CDP。HTTP 客户端由入口注入，平台测试用实现 `http.RoundTripper` 的固定响应验证真实序列化行为。平台调用沿用请求的 context，取消、超时和关停信号可传到出站请求。服务使用 `slog` 写结构化日志，记录路由、平台、错误码和状态。请求头、请求体、查询参数和上游错误文本不进入业务日志。

## 存储

- 数据库为 `METING_DATA_DIR/meting.db`，驱动是纯 Go 的 `modernc.org/sqlite`，构建保持 `CGO_ENABLED=0`。连接启用 WAL、`busy_timeout`、外键和 `synchronous=NORMAL`，写事务以 `BEGIN IMMEDIATE` 开始，避免读后升级写锁时的死锁。
- 表结构由 `internal/store/migrations` 中按编号排序的 SQL 文件定义，`PRAGMA user_version` 记录已应用的版本。表使用 `STRICT`；“每个平台最多一个 FM 优先账号”由部分唯一索引保证。
- 音源凭据用 AES-256-GCM 加密，随机 nonce，以账号 ID 和平台作为附加数据，格式与 Node 版相同，因此导入时可以直接解密。API Token 只保存 SHA-256 摘要，密码使用 Argon2id；导入的 scrypt 等旧哈希在登录成功后升级。
- 设置在内存中缓存，修改时同步更新。取链使用的账号列表按版本号缓存，账号变更后下一次请求重新读取。Token 的使用次数和最后使用时间在内存中累计，定期批量写入，关停时再写一次。
- 快照用 `VACUUM INTO` 生成一致的数据库副本，写入 `backups/<时间>/`，与密钥文件副本一起保留最近 7 份。

## 处理一条请求

1. `GET /api` 对缺省参数使用 `netease / playlist / 6907557348`。网易云 `search` 默认返回 30 首，显式分页的 `dj` 默认每页 100 条，`offset` 优先于 `page`，并验证限制和整数边界。
2. 服务先校验 Bearer 令牌和签名断言，再进入业务处理。令牌可以是 `METING_API_TOKEN`，也可以是数据库中的 Token。
3. 网易云适配器在固定上游域名生成 API、WEAPI 或 EAPI 请求。WEAPI 使用随机请求密钥、两层 AES-CBC 和原协议的 RSA 封装。EAPI 以 API 路径、JSON、MD5 摘要组成明文，再按原协议使用 AES-ECB。签名密钥、服务 Token 和会员 Cookie 各自独立。
4. 歌单先查轨道 ID，再按 200 个一批请求歌曲信息。歌曲 ID 保留为 `json.Number` 或字符串，避免大整数在 float64 转换时丢失精度。电台显式分页只取一页，无分页时逐页合并、按节目 ID 去重，并处理限频重试。
5. 公共响应写回 JSON 数组、LRC 文本或 302。曲目里的播放、封面和歌词链接使用 URL 编码，保留 `quality`、`redirect` 和 FM 标记。电台搜索链接跳到 `type=dj`，歌单搜索链接跳到 `type=playlist`。房间私有入口沿用原版的原始资源 ID 和响应结构。

## 授权及账号细节

- 断言使用 base64url JSON，验证服务身份或 OpenMusic 账户格式。服务按原协议用换行连接断言、HTTP 方法、原始路径与查询串、请求体 SHA-256，再用对应 Bearer Token 做 HMAC-SHA256。
- 检查 60 秒时差，用进程内存储原子登记 nonce，保留 120 秒，最多 100,000 条。程序化写请求在读取请求体前检查令牌和签名头，对请求体限制 1 MiB 和 10 秒。单个签名信任域部署一个进程；多副本要引入共享 nonce 存储。
- 未设置 `OPENMUSIC_AUTH_ENABLED` 时，是否要求断言由后台设置决定，修改后下一个请求即生效。删除 Token 后，使用它的请求立即失败。
- 程序化响应统一发送 `Cache-Control: no-store, private`，媒体代理透传 `Range`、`Content-Range`、状态码和流式响应。
- 公共取链以配置中的会员档位挑选账号，FM 播放优先使用满足该档位的 FM 账号，单次最多试四个账号。显式 Cookie 只用于当前请求。FM 失败账号冷却 30 秒，成功但无候选返回空数组，多账号尝试期间遇到请求取消会立即退出。
- 音质别名 `128`、`320`、`flac` 映射到标准、极高和无损。网易云按档位降级，响应以实际获得的音质为准。无响度字段时输出 `loudness: null`。
- 网易云普通歌词按时间戳合并翻译。结构化接口尝试 YRC，再调用 AMLL 精确 ID 的 TTML 接口。降级保留已有逐行歌词。AMLL 请求仅发送歌曲 ID。
- 可选网站网关通过来源密钥、Origin、集合白名单及集合中的媒体 ID 限制访问，边缘限流仍须由代理独立提供。

## 管理接口

- 路由使用 Go 1.22 起 `http.ServeMux` 的方法和路径模式，每条路由声明访问级别：公开、已登录或仅管理员。错误方法返回 405，未知路径返回 404。
- 会话是同源 HttpOnly Cookie。修改类请求必须带与会话匹配的 `X-CSRF-Token`，且 `Origin` 等于 `PUBLIC_BASE_URL` 的源站。修改角色或重置密码会结束该用户的其他会话。
- 资源直接作为 JSON 返回，错误统一为 `{"error": "..."}`。401 只表示未登录；密码错误、CSRF 失败或权限不足返回 403，冲突返回 409，创建返回 201，删除返回 204。
- 契约定义在 `internal/adminapi`，`go generate ./internal/adminapi` 用 tygo 生成 `web/admin/src/lib/api-types.ts`，CI 检查生成结果是否最新。

## 兼容差异与验证范围

- `/` 和 `/test` 返回 JSON，不提供原版的文档页面和测试页面。
- 原版 README 描述网易云时长为秒，固定版本的实现与实测歌曲响应直接返回毫秒值。服务保留实际响应值，避免既有调用方再次换算。
- 账号文件在启动时加载；数据库中的账号在后台修改后立即生效。FM 冷却存于内存。交互式验证由官方页面完成，QQ 验证窗口接受管理员鼠标动作，汽水二次验证在隔离的 iframe 中运行。
- 会员取链、私人漫游、扫码确认和汽水远程签名需要有效外部凭证，应在独立数据副本上验证后再切流。

- 汽水取链用随机的 30 分钟票据保存上游地址和播放材料，常规 JSON 返回代理 URL。音频端点使用相同的 Bearer 和签名鉴权，校验 CDN 域名后下载，按样本处理音频容器并支持 Range。解密路径使用有界内存和磁盘缓存。
- QQ 续期复用扫码 Cookie 的设备档案。
- QQ 普通歌词和逐字歌词分别请求。逐字歌词按协议解码 QRC、翻译和罗马音，在未取得
  QRC 时用数字歌曲 ID 或原请求 ID 查询 AMLL。酷狗取得 KRC 后以同一结构返回。
- 监测按后台设置的间隔复验活跃账号，QQ 异常时尝试原设备续期。Webhook 只在配置启用或管理员点测试时发送，
  域名解析后按允许的目标 IP 建连。

### 受控响应时间

Node v3.4.4 与 Go 使用同一台机器、相同的模拟 HTTPS 上游和八并发。模拟上游每次
请求延迟 30 ms。表内为三轮中位数，单位为毫秒。

| 接口 | Node p50 | Go p50 | Node p95 | Go p95 |
| --- | ---: | ---: | ---: | ---: |
| 网易云单曲 | 32.19 | 31.50 | 35.22 | 33.04 |
| 网易云 201 首歌单 | 101.56 | 97.62 | 113.73 | 113.54 |
| 网易云搜索 | 33.19 | 31.66 | 38.51 | 34.23 |
| QQ 搜索 | 33.56 | 31.51 | 39.69 | 34.21 |

测试末进程 RSS 约为 Node 235.2 MiB 和 Go 20.1 MiB，未启用 Chromium 或音频缓存。
真实接口的响应还取决于平台网络、账号状态和辅助服务，无固定加速百分比。
