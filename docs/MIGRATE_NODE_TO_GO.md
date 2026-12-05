# 从 Node.js 迁移到 Go

Go 服务在首次启动时把 OpenMusic-Meting-API（Node.js）的数据目录一次性导入 SQLite 数据库，之后只读写该数据库。
旧目录只被读取，不会被修改；Go 也不会把之后的改动写回 Node.js 格式。旧版的 Node.js 兼容部署（`LEGACY_URL`、
`compat/bridge.mjs`）已删除。

## 导入的内容

| 旧文件 | 导入为 | 说明 |
| --- | --- | --- |
| `users.json`、`go-admin-auth.json` | 后台用户、角色、双重验证 | scrypt、PBKDF2 等旧密码哈希可直接登录，登录成功后改存 Argon2id |
| `cookies.json` | 音源账号、会员信息、共享账号 | 用旧密钥解密，再用新数据库的密钥加密 |
| `api_tokens.json` | API Token | 只保存 SHA-256 摘要，原 Token 继续有效 |
| `config.json` | 后台路径、签名开关、备份开关、汽水签名与响度服务、FM 优先账号、监测和 Webhook | |
| `monitor_logs.json` | 监测记录 | |

请求日志、Node.js 的日常备份和音频缓存不导入。无法识别的条目被跳过，原因写入启动日志，例如未知平台、空 Cookie
或无法解析的 Webhook 模板。同一平台用户有多个账号时只保留一个（管理员添加的优先于共享账号，其次有效的，再其次最近
更新的），其余写入警告；被跳过账号的漫游优先设置转给保留的账号。

旧 Cookie 的解密密钥按以下顺序查找：`METING_COOKIE_ENCRYPTION_KEY`、`METING_COOKIE_KEY_FILE`、旧目录中的
`cookie-encryption.key`。前两者同时也是新数据库的密钥，导入后每次启动都要继续提供（使用 Docker Compose 时留在
`.env` 中即可，`compose.yaml` 会传入）；都未设置时，新数据库在数据目录中生成自己的 `cookie-encryption.key`。
密钥与创建数据库时的不一致或密钥文件丢失时，服务拒绝启动，不会生成新密钥覆盖。

导入目录中找不到任何用户、账号或 API Token 时，导入会报错并停止启动，通常说明挂载路径不对；数据库保持为空，
修正路径后重新启动即可。

## 1. 记录旧配置

记录 Node.js 的版本、`DATA_DIR`、调用地址和监听端口，并保留旧的启动配置。Node.js 默认读取工作目录中的
`./data`，原版 Docker 镜像的容器路径为 `/app/data`。已有 Docker 容器时，可用下面的命令查看挂载。

```sh
docker inspect --format '{{range .Mounts}}{{println .Type .Name .Source .Destination}}{{end}}' openmusic-meting-api
```

旧版通过环境变量设置的 `QISHUI_SIGNER_URL`、`LOUDNESS_SERVICE_URL` 需要同样设置给 Go 服务；`config.json`
中保存过的值优先。`ADMIN_PATH` 不再读取（设置了会拒绝启动）：后台路径从 `config.json` 导入，若旧版只在环境变量中
设置过，导入后在后台设置中修改，并同步调整反向代理规则。旧环境用 `localhost` 访问的辅助服务，需要确认 Go 服务所在位置也能访问。

## 2. 停止旧服务并备份

用原有的方式停止旧实例，例如 `docker stop openmusic-meting-api` 或 `systemctl stop <服务名>`。从旧数据目录做一份
备份，再复制一份供 Go 导入。

```sh
old_data=/opt/meting-api/data
backup_dir="$(sudo mktemp -d /var/tmp/openmusic-meting-backup.XXXXXXXX)"
copy_dir=/opt/openmusic-meting-go/node-data-copy

sudo cp -a "$old_data/." "$backup_dir/"
sudo install -d -m 0700 "$copy_dir"
sudo cp -a "$backup_dir/." "$copy_dir/"
# 让运行 Go 服务的用户可以读取副本；容器镜像使用 UID 65532。
sudo chown -R 65532:65532 "$copy_dir"
```

数据在 Docker 命名卷中时，可以从已停止的旧容器导出：`docker cp "openmusic-meting-api:/app/data/." "$backup_dir/"`。

备份需要包含整个数据目录和实际使用的 Cookie 加密密钥。外置密钥、旧配置和备份应一起保存在受限位置。

## 3. 在测试端口启动并导入

使用新的空数据目录。下面以二进制运行为例，配置可以放进服务管理器的受限环境文件。

```sh
LISTEN_ADDR=127.0.0.1:3001 \
METING_DATA_DIR=/opt/openmusic-meting-go/data \
METING_IMPORT_NODE_DIR=/opt/openmusic-meting-go/node-data-copy \
METING_NATIVE_ADMIN=true \
PUBLIC_BASE_URL=https://music.example.com \
./meting
```

使用 Docker Compose 时，在 `.env` 中设置 `PUBLIC_BASE_URL`、`PORT=3001` 和 `NODE_DATA_COPY`，再叠加导入配置：

```sh
docker compose -f compose.yaml -f compose.import.yaml up -d --build --wait
```

启动日志中应出现 `imported Node data`，并列出导入的用户、账号、Token 和监测记录数量。逐条检查
`Node import` 警告。之后再启动时日志显示 `Node import skipped`，表示数据库已有数据，不会重复导入。

需要重新导入时，先停止服务，删除数据目录中的 `meting.db`、`meting.db-wal` 和 `meting.db-shm`，再重新启动。

## 4. 验收

1. 用原管理员登录后台，检查双重验证、四平台账号、FM 优先账号、监测设置、Webhook 和 API Token。
2. 将 OpenMusic 的测试连接指向 Go 的测试端口，沿用原 API Token。发起一次签名搜索、单曲查询和取链。
   重放同一签名应得到 `401 OPENMUSIC_REPLAY`。也可以使用 README 中的签名示例，把端口改成测试端口。
3. 按启用的平台测试搜索、歌词、会员取链和 FM。汽水另测签名服务和带 `Range` 的音频请求，房间私有账号也单独验证。
4. 使用反向代理时，检查响应里的播放、歌词和封面地址；客户端依赖特定域名或前缀时设置 `PUBLIC_BASE_URL`。
   签名覆盖服务实际收到的路径和查询串，代理不能改写参与签名的部分。
5. 使用测试账号验证 QQ 续期、QQ 验证引导流程和手动粘贴汽水 Cookie，检查 Token 撤销后请求立即失败。

## 5. 切换

验收通过后，把反向代理或 OpenMusic 的服务地址切到 Go。若复用旧端口，修改 `LISTEN_ADDR` 或 `.env` 中的 `PORT`
后重启。以生产地址复测签名搜索、取链和后台。

如果验收期间旧服务继续对外提供服务，切换前要停止旧服务、重新备份，并按第 3 步删除数据库后用最新副本重新导入。

## 回滚

停止 Go 服务，用第 2 步的备份启动旧 Node.js 服务，再把流量切回去。切换后在 Go 后台做的改动（账号、Token、用户、设置）
不会带回 Node.js，需要在旧后台手工重做。回滚后重跑签名和播放验收。

## 不使用数据目录的部署

只需要取链、不需要后台时，可以不设 `METING_DATA_DIR`，改用 `METING_API_TOKEN` 和账号文件：

1. 下载对应架构的发行包并比对 `SHA256SUMS`，或从源码构建：`CGO_ENABLED=0 go build -trimpath -o bin/meting ./cmd/meting`。
2. 给 `METING_API_TOKEN` 配置原 OpenMusic Token 或新 Token，并同步更新 OpenMusic。默认要求签名断言。
3. 从可信来源取得 Cookie，按 README 的格式写入各平台的账号文件，填写实际会员档位，按需指定一个 FM 优先账号。
   账号文件和含 Token 的配置只给服务用户读取权限。
4. 先在额外端口验证，再切换流量。

## 汽水登录与 QQ 交互验证

服务端不再依赖无头 Chromium，也不再读取 `QISHUI_SECURITY_ASSETS_DIR` 或 `QISHUI_CHROMIUM_PATH`。网易云、QQ 音乐与酷狗均使用纯 Go 协议直接扫码登录；汽水音乐账号可在管理后台按引导在本机 Chrome 登录后手动复制 Cookie 添加，QQ 音乐触发上游安全校验时也在后台引导管理员通过重新扫码、本机 Chrome 验证页或更新 Cookie 完成恢复。

## 网站网关

需要网站网关时，参考 [示例](./site-gateway.example.json) 按实际站点和歌单创建配置文件，并设置
`METING_SITE_GATEWAY_CONFIG`、`MUSIC_ORIGIN_SECRET` 和回环 `METING_SITE_GATEWAY_ADDR`。保留 Cloudflare Worker
的来源校验和限流以及 Nginx 的源站限制；网关本身不提供分布式限流。验收时检查非允许来源和非允许媒体 ID 被拒绝。

## 常见问题

| 表现 | 检查 |
| --- | --- |
| 启动时报 `... is no longer supported` | 删除已废弃的 `LEGACY_*` 或 `METING_NODE_*` 变量，按错误提示改用 `METING_DATA_DIR` 和 `METING_IMPORT_NODE_DIR` |
| 导入失败或提示无法解密 Cookie | 核对 `METING_COOKIE_ENCRYPTION_KEY`、`METING_COOKIE_KEY_FILE` 或旧目录中的 `cookie-encryption.key`，以及服务用户的读取权限 |
| 日志显示 `Node import skipped`，但后台没有旧数据 | 数据目录里已有非空数据库；换用空目录，或按第 3 步删除数据库后重启 |
| 容器启动报权限错误 | 数据目录和旧数据副本需要 UID 65532 可读写（副本只需可读） |
| 原 Token 收到 401 | 核对签名路径、原始查询串、两端时钟和 `OPENMUSIC_AUTH_ENABLED` |
| 搜索成功，播放返回 503 | 检查已启用账号的会员资格和目标音质，可在后台重新验证账号 |
| 汽水播放或响度服务失效 | 核对后台设置中的服务地址（优先于环境变量）以及网络和 DNS |

## 验收边界

- Go 后台使用同源 HttpOnly 会话和 CSRF 防护，不提供原 Node 控制台的 `X-Auth-Username` / `X-Auth-Token` 接口。
- 汽水音频缓存位于数据目录的 `qishui-audio-cache`，上限 512 MiB，六小时过期。Node.js 的旧缓存不迁移。
- 已验证真实上游的网易云、QQ、酷狗搜索与扫码生成。扫码确认、会员取链与 QQ 续期已通过 mock 对照，
  生产环境仍需用部署方的真实账号与签名服务验收。
