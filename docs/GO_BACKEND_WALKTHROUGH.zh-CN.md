# 从 main 到一次网易云搜索

读完这条链路，你应该能接手一个小需求，例如“把网易云歌曲搜索的默认数量从 30 改为 20”，自己找到改动位置，说明影响范围，并判断现有用例验证了什么。

分两次读比较轻松。第一次读第 1、2 节，弄清楚程序怎样从一条命令变成一个 HTTP 服务。第二次读第 3～6 节，跟一次搜索，再跟一次失败。全程以独立 Go 模式为例，先跳过管理后台和其他三个音源。阅读和调试已有用例都不需要音乐账号。

## 1　读懂 main 的两条启动路径

打开 `cmd/meting/main.go` 第 37 行。已经读过版本开关的话，直接从第 53 行的 `run` 开始。[main 与 run](../cmd/meting/main.go#L37)

**先沿着两种启动方式各走一遍。**

- 带 `-version` 时，`flag.Parse()` 解析出开关，`*showVersion` 为真。程序打印版本，随后 `return`。此时连配置文件和监听端口都用不上。
- 正常启动时，`main` 创建日志对象，用 `signal.NotifyContext` 订阅退出信号，随后调用 `run(ctx, logger)`。这个调用会等到 `run` 返回。读 `if err := run(...); err != nil` 时，把它拆成“先执行，后检查错误”。

**现在进入 `run`，只读这四行。**

```go
cfg, err := config.Load()
if err != nil {
    return err
}
```

这里能看到一次完整的错误传递。若配置无效，`Load` 返回原因，`run` 当场把错误交回，`main` 统一记录日志并以退出码 1 结束。沿着这个分支走一遍，就能确认服务还没开始监听。

**动手推演。** 假设其他配置有效，只看监听地址。在纸上写下三种情况下的 `cfg.Addr`，再打开 `config.Load` 第 79～85 行核对。注意是谁决定优先级。[地址选择逻辑](../internal/config/config.go#L79)

| 环境变量 | 预期的监听地址 |
| --- | --- |
| 两个都没设 | `127.0.0.1:3000` |
| 只设置 `PORT=8080` | `127.0.0.1:8080` |
| 同时设置 `PORT=8080` 和 `LISTEN_ADDR=127.0.0.1:9000` | `127.0.0.1:9000` |

关键是 `if cfg.Addr == ""`。只有完整地址为空，程序才进入读取 `PORT` 的分支。读到这里就回到 `run`。

## 2　看音源和 HTTP 服务怎样组装

在 `run` 里依次搜索下面四处。每到一处，回答“它创建了什么？谁会用它？”

| 找到这句 | 你要读出的关系 |
| --- | --- |
| `client := upstreamClient(12*time.Second, true)` | 创建向外发请求的 HTTP 客户端。下一行的 `defer` 把空闲连接的清理安排在 `run` 返回时。[客户端创建](../cmd/meting/main.go#L77) |
| `neteaseClient := netease.New(client, cfg.DJPageDelay)` | 打开 `New`，你会看到它把传进来的客户端保存在结构体里。后续请求可以复用连接，测试时也能传入自己控制的客户端。这就是本项目里的依赖注入。[网易云构造函数](../internal/netease/client.go#L53) |
| `options.Sources[platform] = ...` | 启动时把平台名和对应音源、账号池关联起来。处理请求时可以按名字取出音源，调用共同的 `Lookup` 方法。[音源注册](../cmd/meting/main.go#L123) |
| `api := httpapi.New(options)` | `api` 被放进 `http.Server.Handler`。`net.Listen` 打开端口，`servers[i].Serve(listeners[i])` 开始接受连接。请求到来后，标准库调用 `api.ServeHTTP`。[处理器与监听器](../cmd/meting/main.go#L147) · [Serve 调用](../cmd/meting/main.go#L195) |

**停在音源注册处看一下接口。** `music.Provider` 只有一个方法，签名是 `Lookup(context.Context, Request) (Result, error)`。网易云的 `*Client` 有这个签名的方法，Go 就允许把它放进 `map[string]music.Provider`。调用方只需知道怎样调用 `Lookup`，具体向哪个平台发请求由注册进来的客户端决定。[Provider 定义](../internal/music/music.go#L84) · [网易云的 Lookup](../internal/netease/catalog.go#L112)

**自查。** 用户按 Ctrl+C 时，正在运行的 `Serve` 怎样收尾？在 `run` 末尾，`Serve` 在一个 goroutine 中运行，`run` 用 `select` 等待服务返回或 `ctx.Done()`。收到退出信号后，程序调用 `Shutdown`，给正在处理的请求留出最多 10 秒的收尾时间。现在可以合上 `main.go`。[等待与关闭](../cmd/meting/main.go#L198)

## 3　把一条 HTTP 请求翻译成 Go 数据

用现有搜索用例里的输入做例子。方法是 GET，路径是 `/api`，搜索词是“海 阔&天空”，还带了 `page=3&offset=15&limit=5&quality=flac`。这里的空格和 `&` 都属于搜索词，所以用例用 `url.QueryEscape` 编码。下面跟踪鉴权已经通过的情况。[用例里的原始请求](../internal/httpapi/server_test.go#L45)

1. 在 `ServeHTTP` 找到 `case "/api", ...`，它把请求交给 `programmatic`。这里的 `r` 用于读请求，`w` 用于写响应。[路由入口](../internal/httpapi/server.go#L96)
2. 在 `programmatic` 顺着 GET 分支，会依次看到方法检查、请求超时和鉴权，随后才调用 `s.lookup(w, r, cookie)`。这一步先记住顺序，签名算法可以跳过。[进入业务处理前](../internal/httpapi/server.go#L107)
3. 在 `lookup` 找到 `req := publicRequest(q)` 和 `req.Page, err = pagination(q, req)`。前者把查询参数装进 `music.Request`，并给缺省的 `server` 填上 `netease`。后者负责把页码转换为音源能直接使用的数量和偏移量。[lookup](../internal/httpapi/server.go#L177) · [参数转换](../internal/httpapi/params.go#L12)

**先猜再看。** 第 3 页、每页 5 首，按页码算应该跳过 10 首，为什么用例期望 `Offset == 15`？去 `pagination` 找控制计算公式的那一行。[分页实现](../internal/httpapi/params.go#L33)

**核对。** 只有缺少 `offset` 时才执行 `offset = (page - 1) * limit`。这个请求显式给了 15，所以到达音源时，你应该能读出下面的值。

```text
Platform = "netease"     Type = "search"     ID = "海 阔&天空"
Page.Limit = 5          Page.Offset = 15    Page.Explicit = true
```

## 4　看搜索词怎么发出去，播放链接怎么回来

**去程先跟到真正发请求的那一行。** 在 `lookup` 找 `source, ok := s.Sources[req.Platform]`，它取出的就是第 2 节装进去的对象。本例走 `source.Accounts.Lookup`。在账号池中，普通搜索最终调用 `provider.Lookup(ctx, req)`。跳到网易云的同名方法，找到 `case "search", ...`，再进入 `c.search`。[取出音源](../internal/httpapi/server.go#L219) · [账号池](../internal/music/accounts.go#L46) · [进入网易云搜索](../internal/netease/catalog.go#L149)

在 `search` 中找 `fields := parameters{...}`。本例中，上游字段 `s` 是“海 阔&天空”，`limit` 是 5，`offset` 是 15。`c.request` 构造携带同一个 `ctx` 的 HTTP 请求，真正发出去的是 `c.http.Do(req)`。成功拿到响应后，`defer resp.Body.Close()` 负责在函数返回时关闭响应体。读到这里就回到 `search`。[组装上游字段](../internal/netease/catalog.go#L238) · [发出请求](../internal/netease/client.go#L109)

**回程只看一首歌。** 网易云把结果转成 `music.Item`，其中 `URL` 可以暂时保存歌曲 ID。回到 HTTP 处理器的 `writeResult`，普通搜索走 `default`，逐首调用 `makeLink`，最后返回 JSON 数组。[歌曲字段映射](../internal/netease/catalog.go#L75) · [写出搜索结果](../internal/httpapi/result.go#L41)

**自查。** 假设音源返回歌曲 ID `123`，封面已经是 `https://p.example/cover`。使用用例中的公开基址时，播放链接的路径应是 `/meting/api`，查询中有 `type=url`、`id=123`、`redirect=1` 和 `quality=flac`。封面仍是原地址。找到 `makeLink` 中分别负责“生成地址”和“原样返回”的分支，你就能解释为什么音源包无需知道这个服务部署在哪个域名。[公开链接生成](../internal/httpapi/result.go#L88)

## 5　跟一次失败请求

现在把输入换成 `GET /api?type=search&limit=0`。先分别预测下面两个结果，再读失败用例开头的两行数据。[失败用例](../internal/httpapi/server_test.go#L72)

| 条件 | 第一个拦下它的位置 | 结果 |
| --- | --- | --- |
| 没带令牌 | `programmatic` 的鉴权预检 | HTTP 401，响应中含 `OPENMUSIC_AUTH_REQUIRED` |
| 已通过鉴权 | `lookup` 调用的 `pagination` | HTTP 400，响应中有分页参数提示 |

两次都在调用音源之前返回。用例给替代音源的函数写了 `t.Fatal("provider reached")`，所以即使状态码碰巧正确，一旦程序意外访问音源，用例仍会失败。这里的测试配置只要求 Bearer 令牌，默认独立服务还要求签名断言。[测试配置](../internal/httpapi/server_test.go#L27) · [默认配置](../internal/config/config.go#L65)

**进阶追问。** 如果参数都合法，但网易云一次调用要等 15 秒才返回，把 `REQUEST_TIMEOUT` 从 45 秒调到 90 秒有用吗？沿着 `config.Load → httpapi.Options.Timeout → context.WithTimeout` 找到处理请求的总时限，再回看第 2 节创建客户端时传入的 12 秒。单次出站请求仍受 12 秒限制。该超时从音源返回到 HTTP 层后，`classify` 将它映射为 504。判断超时问题时，需要先找到哪个时限先到。[请求总时限](../internal/httpapi/server.go#L125) · [出站客户端时限](../cmd/meting/main.go#L365) · [超时映射](../internal/httpapi/server.go#L345)

## 6　用断点观察搜索参数和返回值

在仓库根目录执行。仓库要求 Go 1.26 或更高版本。这三个是已有用例，依赖就绪后可以离线运行。

```sh
go test -count=1 -v -run '^(TestNativeSearchAndLinkContract|TestRejectionsPrecedeProvider|TestSearchPaginationAndLargeIDs)$' ./internal/httpapi ./internal/netease
```

看到两个包都是 `ok` 后，用 IDE 的 **Debug Test** 调试下面两个用例。它们各自替换了一处外部依赖，所以观察的位置也不同。

| 调试哪个用例 | 断点放在哪里 | 停下来观察什么 |
| --- | --- | --- |
| `TestNativeSearchAndLinkContract` | `server_test.go` 第 47 行和第 64 行 | 第一次看 `req.ID` 和 `req.Page`，第二次看 `items[0].URL`。这里用一个实现了 `Lookup` 的函数代替网易云客户端，调用的是真实 HTTP 处理器。[HTTP 用例](../internal/httpapi/server_test.go#L45) |
| `TestSearchPaginationAndLargeIDs` | `client_test.go` 第 63 行和第 73 行 | 先看发给上游的 `s`、`limit`、`offset`，再看返回的歌曲 ID。这里运行真实的网易云客户端，用自定义 `Transport` 接住出站请求并返回固定数据。该用例自己的输入是“爱与海”、10、20。[音源用例](../internal/netease/client_test.go#L57) |

### 最后自己做一次改动评估

需求是“只把网易云**歌曲搜索**的默认数量从 30 改为 20，显式传了数量就按用户的值”。先在源码里圈出改动位置，再回答下面三问，不用实际改文件。

1. 完全没有分页参数时，是哪里选了 30？只传 `page=2` 时，又是哪里选了 30？
2. 如果直接把 `search` 开头的 30 改成 20，会连带影响哪两种搜索？
3. 上面三个已有用例都通过，足以验证这条新需求吗？

**对照答案。** 没有分页参数时，`pagination` 提前返回，`Explicit` 为假，数量取自网易云 `search` 的初始值。只传页码时，`pagination` 会用自己的默认数量计算偏移量。若新默认值是 20，那第 2 页就应该得到 `Limit=20, Offset=20`。另外，`search_playlist` 和 `search_dj` 也共用 `search` 开头的初始值，改动时需要单独保留它们的默认行为。[分页默认值](../internal/httpapi/params.go#L33) · [三种搜索共享的代码](../internal/netease/catalog.go#L238)

现有的两个搜索成功用例都显式传了数量，失败用例关注非法参数。它们可以帮你检查旧行为，但要确认这条新需求，还要分别观察“完全不传分页”“只传页码”和“显式传数量”三种输入，并核对另外两种搜索的数量。能独立指出这些差别，这一轮源码阅读就可以结束。
