package nativeadmin

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"time"

	"github.com/nova1751/openmusic-meting-api-go/internal/adminapi"
	"github.com/nova1751/openmusic-meting-api-go/internal/music"
	"github.com/nova1751/openmusic-meting-api-go/internal/providerhttp"
	"github.com/nova1751/openmusic-meting-api-go/internal/sitegateway"
)

// SiteGatewayProbe tests whether a target playlist, album, or FM feed is
// reachable upstream using the live provider and account pool.
type SiteGatewayProbe func(ctx context.Context, server, kind, id string) (trackCount int, sampleTitle string, err error)

// SiteGatewayRuntime connects the native admin UI to the optional live
// sitegateway listener and startup configuration.
type SiteGatewayRuntime struct {
	Reloader              *sitegateway.Reloader
	ListenAddr            string
	RequireSecret         bool
	FileConfig            *sitegateway.Config
	EnvClientIPHeader     string
	DefaultClientIPHeader string
	Probe                 SiteGatewayProbe
}

// AttachSiteGateway wires the live sitegateway reloader and startup metadata
// before the HTTP servers start accepting requests.
func (a *Admin) AttachSiteGateway(rt SiteGatewayRuntime) {
	a.siteGateway = rt
}

func (a *Admin) resolveSiteGatewayState(ctx context.Context) (adminapi.SiteGatewayState, error) {
	rt := a.siteGateway
	state := adminapi.SiteGatewayState{
		Listening:             rt.Reloader != nil,
		ListenAddr:            rt.ListenAddr,
		RequireSecret:         rt.RequireSecret,
		Source:                "none",
		FileConfigured:        rt.FileConfig != nil,
		PublicBase:            a.origin,
		ClientIPHeaderFromEnv: rt.EnvClientIPHeader != "",
		DefaultClientIPHeader: rt.DefaultClientIPHeader,
	}

	raw, err := a.Store.SiteGatewayConfig(ctx)
	if err != nil {
		return adminapi.SiteGatewayState{}, err
	}
	var active *sitegateway.Config
	if raw = strings.TrimSpace(raw); raw != "" {
		var parsed sitegateway.Config
		if err := json.Unmarshal([]byte(raw), &parsed); err == nil {
			parsed.PublicBase = a.origin
			if norm, err := sitegateway.NormalizeConfig(parsed); err == nil {
				active = &norm
				state.Source = "database"
			}
		}
	}
	if active == nil && rt.FileConfig != nil {
		copied := *rt.FileConfig
		copied.PublicBase = a.origin
		active = &copied
		state.Source = "file"
	}
	if active != nil {
		dto := siteGatewayConfigToDTO(*active)
		if rt.EnvClientIPHeader != "" {
			dto.ClientIPHeader = rt.EnvClientIPHeader
		}
		state.Config = &dto
	}
	return state, nil
}

func siteGatewayConfigToDTO(cfg sitegateway.Config) adminapi.SiteGatewayConfig {
	collections := make([]adminapi.SiteGatewayCollection, len(cfg.Collections))
	for i, c := range cfg.Collections {
		collections[i] = adminapi.SiteGatewayCollection{
			Server:  c.Server,
			Type:    c.Type,
			ID:      c.ID,
			Quality: c.Quality,
		}
	}
	origins := cfg.Origins
	if origins == nil {
		origins = []string{}
	}
	rl := adminapi.SiteGatewayRateLimit{
		RequestsPerMinute: sitegateway.DefaultRateLimitPerMinute,
		Burst:             sitegateway.DefaultRateLimitBurst,
		Disabled:          false,
	}
	if cfg.RateLimit != nil {
		rl.Disabled = cfg.RateLimit.Disabled
		if cfg.RateLimit.RequestsPerMinute > 0 {
			rl.RequestsPerMinute = cfg.RateLimit.RequestsPerMinute
		}
		if cfg.RateLimit.Burst > 0 {
			rl.Burst = cfg.RateLimit.Burst
		}
	}
	fm := adminapi.SiteGatewayFM{
		Enabled:        false,
		Servers:        []string{},
		RefreshMinutes: sitegateway.DefaultFMRefreshMinutes,
		Quality:        "",
	}
	if cfg.FM != nil {
		fm.Enabled = cfg.FM.Enabled
		if cfg.FM.Servers != nil {
			fm.Servers = append([]string(nil), cfg.FM.Servers...)
		}
		if cfg.FM.RefreshMinutes > 0 {
			fm.RefreshMinutes = cfg.FM.RefreshMinutes
		}
		fm.Quality = cfg.FM.Quality
	}
	return adminapi.SiteGatewayConfig{
		PublicBase:      cfg.PublicBase,
		Origins:         origins,
		Collections:     collections,
		DefaultQuality:  cfg.DefaultQuality,
		MaxQuality:      cfg.MaxQuality,
		AllowJSONLyrics: cfg.AllowJSONLyrics,
		ClientIPHeader:  cfg.ClientIPHeader,
		RateLimit:       rl,
		FM:              fm,
	}
}

func (a *Admin) effectiveSiteGatewayConfig(stored sitegateway.Config) sitegateway.Config {
	effective := stored
	effective.PublicBase = a.origin
	if a.siteGateway.EnvClientIPHeader != "" {
		effective.ClientIPHeader = a.siteGateway.EnvClientIPHeader
	} else if effective.ClientIPHeader == "" && a.siteGateway.DefaultClientIPHeader != "" {
		effective.ClientIPHeader = a.siteGateway.DefaultClientIPHeader
	}
	return effective
}

func (a *Admin) getSiteGateway(w http.ResponseWriter, r *http.Request, _ *session) {
	state, err := a.resolveSiteGatewayState(r.Context())
	if a.storeError(w, r, err, "") {
		return
	}
	writeJSON(w, http.StatusOK, state)
}

func (a *Admin) updateSiteGateway(w http.ResponseWriter, r *http.Request, s *session) {
	var input adminapi.UpdateSiteGatewayRequest
	if decodeJSON(r, &input) != nil {
		writeError(w, http.StatusBadRequest, "站点网关配置格式无效")
		return
	}

	clientIPHeader := strings.TrimSpace(input.ClientIPHeader)
	if a.siteGateway.EnvClientIPHeader != "" {
		clientIPHeader = ""
	}
	collections := make([]sitegateway.Collection, len(input.Collections))
	for i, c := range input.Collections {
		collections[i] = sitegateway.Collection{
			Server:  c.Server,
			Type:    c.Type,
			ID:      c.ID,
			Quality: c.Quality,
		}
	}

	candidate := sitegateway.Config{
		PublicBase:      a.origin,
		Origins:         input.Origins,
		Collections:     collections,
		DefaultQuality:  input.DefaultQuality,
		MaxQuality:      input.MaxQuality,
		AllowJSONLyrics: input.AllowJSONLyrics,
		ClientIPHeader:  clientIPHeader,
		RateLimit: &sitegateway.RateLimitConfig{
			RequestsPerMinute: input.RateLimit.RequestsPerMinute,
			Burst:             input.RateLimit.Burst,
			Disabled:          input.RateLimit.Disabled,
		},
		FM: &sitegateway.FMConfig{
			Enabled:        input.FM.Enabled,
			Servers:        input.FM.Servers,
			RefreshMinutes: input.FM.RefreshMinutes,
			Quality:        input.FM.Quality,
		},
	}

	if msg := validateSiteGatewayInput(candidate); msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}
	norm, err := sitegateway.NormalizeConfig(candidate)
	if err != nil {
		writeError(w, http.StatusBadRequest, "站点网关配置不合法，请检查来源域名、歌单列表、音质与限流参数")
		return
	}
	effective := a.effectiveSiteGatewayConfig(norm)
	if _, err := sitegateway.NormalizeConfig(effective); err != nil {
		writeError(w, http.StatusBadRequest, "站点网关运行时配置不合法")
		return
	}

	raw, err := json.Marshal(norm)
	if err != nil {
		a.internalError(w, r, err)
		return
	}
	if err := a.Store.SetSiteGatewayConfig(r.Context(), string(raw)); a.storeError(w, r, err, "") {
		return
	}

	if a.siteGateway.Reloader != nil {
		if _, err := a.siteGateway.Reloader.Apply(effective); err != nil {
			a.internalError(w, r, err)
			return
		}
	}
	a.Logger.Info("site gateway configuration updated",
		"user", s.username,
		"origins", len(norm.Origins),
		"collections", len(norm.Collections),
		"defaultQuality", norm.DefaultQuality,
		"maxQuality", norm.MaxQuality,
		"allowJSONLyrics", norm.AllowJSONLyrics,
		"reloaded", a.siteGateway.Reloader != nil,
	)
	state, err := a.resolveSiteGatewayState(r.Context())
	if a.storeError(w, r, err, "") {
		return
	}
	writeJSON(w, http.StatusOK, state)
}

func (a *Admin) resetSiteGateway(w http.ResponseWriter, r *http.Request, s *session) {
	if err := a.Store.SetSiteGatewayConfig(r.Context(), ""); a.storeError(w, r, err, "") {
		return
	}

	if a.siteGateway.Reloader != nil {
		if a.siteGateway.FileConfig != nil {
			effective := a.effectiveSiteGatewayConfig(*a.siteGateway.FileConfig)
			if _, err := a.siteGateway.Reloader.Apply(effective); err != nil {
				a.internalError(w, r, err)
				return
			}
		} else {
			a.siteGateway.Reloader.Clear()
		}
	}
	a.Logger.Info("site gateway configuration reset",
		"user", s.username,
		"fallbackToFile", a.siteGateway.FileConfig != nil,
		"reloaded", a.siteGateway.Reloader != nil,
	)
	state, err := a.resolveSiteGatewayState(r.Context())
	if a.storeError(w, r, err, "") {
		return
	}
	writeJSON(w, http.StatusOK, state)
}

func (a *Admin) testSiteGatewayTarget(w http.ResponseWriter, r *http.Request, _ *session) {
	var input adminapi.TestSiteGatewayTargetRequest
	if decodeJSON(r, &input) != nil {
		writeError(w, http.StatusBadRequest, "探测参数格式无效")
		return
	}
	server := strings.ToLower(strings.TrimSpace(input.Server))
	kind := strings.ToLower(strings.TrimSpace(input.Type))
	id := strings.TrimSpace(input.ID)
	if !music.KnownPlatform(server) {
		writeError(w, http.StatusBadRequest, "仅支持探测网易云（netease）、QQ（tencent）、酷狗（kugou）与汽水（qishui）")
		return
	}
	switch kind {
	case "playlist":
		if id == "" || len(id) > 256 {
			writeError(w, http.StatusBadRequest, "请先填写有效的歌单 ID")
			return
		}
	case "song":
		if id == "" || len(id) > 256 {
			writeError(w, http.StatusBadRequest, "请先填写有效的单曲 ID")
			return
		}
	case "album":
		if server != "netease" || id == "" || len(id) > 256 {
			writeError(w, http.StatusBadRequest, "仅网易云音乐支持专辑探测，且专辑 ID 不能为空")
			return
		}
	case "fm":
		id = ""
	default:
		writeError(w, http.StatusBadRequest, "仅支持探测歌单（playlist）、单曲（song）、专辑（album）或共享 FM（fm）")
		return
	}
	if a.siteGateway.Probe == nil {
		writeError(w, http.StatusServiceUnavailable, "当前运行模式未挂载上游探测器")
		return
	}
	probeCtx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()
	start := time.Now()
	count, sample, err := a.siteGateway.Probe(probeCtx, server, kind, id)
	latencyMs := time.Since(start).Milliseconds()
	if err != nil {
		writeJSON(w, http.StatusOK, adminapi.TestSiteGatewayTargetResponse{
			OK:        false,
			LatencyMs: latencyMs,
			Error:     "上游探测失败：" + err.Error(),
		})
		return
	}
	if count == 0 {
		writeJSON(w, http.StatusOK, adminapi.TestSiteGatewayTargetResponse{
			OK:        false,
			LatencyMs: latencyMs,
			Error:     "上游返回空列表，请检查 ID 是否正确或歌单是否设为公开",
		})
		return
	}
	writeJSON(w, http.StatusOK, adminapi.TestSiteGatewayTargetResponse{
		OK:          true,
		TrackCount:  count,
		SampleTitle: sample,
		LatencyMs:   latencyMs,
	})
}

func validateSiteGatewayInput(cfg sitegateway.Config) string {
	if len(cfg.Origins) == 0 {
		return "请至少配置一个允许访问的 HTTPS 来源域名"
	}
	if len(cfg.Origins) > sitegateway.MaxOrigins {
		return "允许的来源域名数量不能超过 64 个"
	}
	for _, raw := range cfg.Origins {
		if _, ok := canonicalOrigin(strings.TrimSpace(raw)); !ok {
			return "来源域名必须是完整的 HTTPS 地址，且不能包含路径或参数（如 https://blog.example.com）"
		}
	}
	fmEnabled := cfg.FM != nil && cfg.FM.Enabled
	if len(cfg.Collections) == 0 && !fmEnabled {
		return "请至少配置一个白名单歌单或专辑，或启用公开共享 FM 池"
	}
	if len(cfg.Collections) > sitegateway.MaxCollections {
		return "白名单歌单或专辑数量不能超过 32 个"
	}
	if cfg.ClientIPHeader != "" && !providerhttp.ValidHeaderName(cfg.ClientIPHeader) {
		return "真实 IP 请求头名称不合法（示例：X-Real-IP 或 X-Forwarded-For）"
	}
	if cfg.RateLimit != nil {
		if cfg.RateLimit.RequestsPerMinute < 0 || cfg.RateLimit.RequestsPerMinute > sitegateway.MaxRateLimitSetting ||
			cfg.RateLimit.Burst < 0 || cfg.RateLimit.Burst > sitegateway.MaxRateLimitSetting {
			return "限流参数超出允许范围（0 至 100000）"
		}
	}
	defaultQuality := strings.ToLower(strings.TrimSpace(cfg.DefaultQuality))
	maxQuality := strings.ToLower(strings.TrimSpace(cfg.MaxQuality))
	if maxQuality != "" && !music.KnownQuality(maxQuality) {
		return "允许客户端自选的最高音质上限不合法：" + maxQuality
	}
	seen := make(map[string]bool, len(cfg.Collections))
	for _, c := range cfg.Collections {
		server := strings.ToLower(strings.TrimSpace(c.Server))
		kind := strings.ToLower(strings.TrimSpace(c.Type))
		id := strings.TrimSpace(c.ID)
		quality := strings.ToLower(strings.TrimSpace(c.Quality))
		if !music.KnownPlatform(server) {
			return "站点网关仅支持网易云（netease）、QQ（tencent）、酷狗（kugou）与汽水（qishui）"
		}
		if kind != "playlist" && kind != "song" && !(server == "netease" && kind == "album") {
			return "仅网易云音乐支持专辑（album），其他平台支持歌单（playlist）与单曲（song）"
		}
		if id == "" || len(id) > 256 {
			return "歌单、专辑或单曲 ID 不能为空，且不能超过 256 个字符"
		}
		key := server + ":" + kind + ":" + id
		if seen[key] {
			return "白名单中存在重复条目：" + id
		}
		seen[key] = true
		if quality != "" && !music.ValidQuality(server, quality) {
			return "存在该平台不支持的单曲音质覆盖：" + quality
		}
		if defaultQuality != "" && !music.ValidQuality(server, defaultQuality) {
			return "全局默认音质「" + defaultQuality + "」与白名单中的平台不兼容（跨平台建议使用 standard、exhigh 或 lossless）"
		}
	}
	if cfg.FM != nil {
		refresh := cfg.FM.RefreshMinutes
		if refresh != 0 && (refresh < sitegateway.MinFMRefreshMinutes || refresh > sitegateway.MaxFMRefreshMinutes) {
			return "共享 FM 池刷新间隔需要在 5 至 120 分钟之间"
		}
		fmQuality := strings.ToLower(strings.TrimSpace(cfg.FM.Quality))
		for _, rawServer := range cfg.FM.Servers {
			s := strings.ToLower(strings.TrimSpace(rawServer))
			if !music.KnownPlatform(s) {
				return "公开共享 FM 池仅支持网易云（netease）、QQ（tencent）、酷狗（kugou）与汽水（qishui）"
			}
			if cfg.FM.Enabled {
				if fmQuality != "" {
					if !music.ValidQuality(s, fmQuality) {
						return "共享 FM 音质「" + fmQuality + "」与所选平台不兼容"
					}
				} else if defaultQuality != "" && !music.ValidQuality(s, defaultQuality) {
					return "全局默认音质「" + defaultQuality + "」与共享 FM 所选平台不兼容"
				}
			}
		}
		if cfg.FM.Enabled && len(cfg.FM.Servers) == 0 {
			return "启用公开共享 FM 池时，请至少选择一个音乐平台"
		}
	}
	return ""
}
