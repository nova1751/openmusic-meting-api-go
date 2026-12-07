package nativeadmin

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/nova1751/openmusic-meting-api-go/internal/adminapi"
	"github.com/nova1751/openmusic-meting-api-go/internal/sitegateway"
	"github.com/nova1751/openmusic-meting-api-go/internal/store"
)

func TestSiteGatewayAdminLifecycleAndHotReload(t *testing.T) {
	admin, db := newTestAdmin(t)

	upstream := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		switch r.URL.Query().Get("id") {
		case "111":
			_, _ = w.Write([]byte(`[{"name":"FileTrack","url":"https://music.example/api?server=netease&type=url&id=1"}]`))
		case "222":
			_, _ = w.Write([]byte(`[{"name":"DBTrack","url":"https://music.example/api?server=netease&type=url&id=2"}]`))
		default:
			if r.URL.Query().Get("type") == "fm" {
				_, _ = w.Write([]byte(`[{"name":"FMTrack","url":"https://music.example/api?server=netease&type=url&id=901&fm=1"}]`))
				return
			}
			w.WriteHeader(http.StatusNotFound)
		}
	})
	reloader, err := sitegateway.NewReloader(upstream, strings.Repeat("t", 32), strings.Repeat("s", 32))
	if err != nil {
		t.Fatal(err)
	}
	fileCfg := sitegateway.Config{
		PublicBase:     origin,
		Origins:        []string{"https://blog.example"},
		DefaultQuality: "standard",
		Collections:    []sitegateway.Collection{{Server: "netease", Type: "playlist", ID: "111"}},
		ClientIPHeader: "X-Real-Ip",
	}
	if _, err := reloader.Apply(fileCfg); err != nil {
		t.Fatal(err)
	}
	admin.AttachSiteGateway(SiteGatewayRuntime{
		Reloader:              reloader,
		ListenAddr:            "127.0.0.1:3358",
		RequireSecret:         true,
		FileConfig:            &fileCfg,
		EnvClientIPHeader:     "Cf-Connecting-Ip",
		DefaultClientIPHeader: "X-Real-Ip",
		Probe: func(_ context.Context, server, kind, id string) (int, string, error) {
			if server == "netease" && kind == "playlist" && id == "222" {
				return 18, "晴天 - 周杰伦", nil
			}
			if server == "netease" && kind == "fm" {
				return 5, "夜曲 - 周杰伦", nil
			}
			return 0, "", nil
		},
	})

	c := login(t, admin, "admin", "local-fixture-password", "")

	// Initial GET reports file-backed state and env-locked ClientIPHeader.
	res := c.do(http.MethodGet, "/admin/api/site-gateway", nil)
	if res.Code != http.StatusOK {
		t.Fatalf("GET site-gateway = %d: %s", res.Code, res.Body.String())
	}
	var state adminapi.SiteGatewayState
	if err := json.Unmarshal(res.Body.Bytes(), &state); err != nil {
		t.Fatal(err)
	}
	if !state.Listening || !state.RequireSecret || state.Source != "file" || !state.FileConfigured || !state.ClientIPHeaderFromEnv {
		t.Fatalf("unexpected initial state: %+v", state)
	}
	if state.Config == nil || state.Config.ClientIPHeader != "Cf-Connecting-Ip" || len(state.Config.Collections) != 1 {
		t.Fatalf("unexpected initial config: %+v", state.Config)
	}

	// Reject invalid cross-platform default quality (higher is netease-only).
	bad := c.do(http.MethodPut, "/admin/api/site-gateway", adminapi.UpdateSiteGatewayRequest{
		Origins:        []string{"https://blog.example"},
		DefaultQuality: "higher",
		Collections:    []adminapi.SiteGatewayCollection{{Server: "tencent", Type: "playlist", ID: "222"}},
		RateLimit:      adminapi.SiteGatewayRateLimit{RequestsPerMinute: 120, Burst: 30},
	})
	if bad.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for incompatible quality, got %d: %s", bad.Code, bad.Body.String())
	}

	// Save valid config via GUI API and verify immediate live hot-reload.
	put := c.do(http.MethodPut, "/admin/api/site-gateway", adminapi.UpdateSiteGatewayRequest{
		Origins:         []string{"https://site.example"},
		DefaultQuality:  "exhigh",
		AllowJSONLyrics: true,
		ClientIPHeader:  "X-Ignored-Because-Env-Locked",
		Collections:     []adminapi.SiteGatewayCollection{{Server: "netease", Type: "playlist", ID: "222", Quality: "standard"}},
		RateLimit:       adminapi.SiteGatewayRateLimit{RequestsPerMinute: 240, Burst: 60},
		FM:              adminapi.SiteGatewayFM{Enabled: true, Servers: []string{"netease"}, RefreshMinutes: 20, Quality: "standard"},
	})
	if put.Code != http.StatusOK {
		t.Fatalf("PUT site-gateway = %d: %s", put.Code, put.Body.String())
	}
	var updated adminapi.SiteGatewayState
	if err := json.Unmarshal(put.Body.Bytes(), &updated); err != nil {
		t.Fatal(err)
	}
	if updated.Source != "database" || updated.Config == nil || updated.Config.DefaultQuality != "exhigh" || !updated.Config.AllowJSONLyrics {
		t.Fatalf("unexpected updated state: %+v", updated)
	}
	if updated.Config.ClientIPHeader != "Cf-Connecting-Ip" {
		t.Fatalf("env clientIPHeader lock bypassed: %q", updated.Config.ClientIPHeader)
	}
	if got, err := db.SiteGatewayConfig(context.Background()); err != nil || got == "" {
		t.Fatalf("expected site_gateway persisted in SQLite: %q %v", got, err)
	}

	// Live reloader now serves playlist 222 for https://site.example and rejects old 111.
	reqNew := httptest.NewRequest(http.MethodGet, "/api?server=netease&type=playlist&id=222", nil)
	reqNew.Header.Set("X-Music-Origin-Key", strings.Repeat("s", 32))
	reqNew.Header.Set("Origin", "https://site.example")
	recNew := httptest.NewRecorder()
	reloader.ServeHTTP(recNew, reqNew)
	if recNew.Code != http.StatusOK {
		t.Fatalf("reloaded playlist 222 = %d: %s", recNew.Code, recNew.Body.String())
	}
	reqOld := httptest.NewRequest(http.MethodGet, "/api?server=netease&type=playlist&id=111", nil)
	reqOld.Header.Set("X-Music-Origin-Key", strings.Repeat("s", 32))
	reqOld.Header.Set("Origin", "https://site.example")
	recOld := httptest.NewRecorder()
	reloader.ServeHTTP(recOld, reqOld)
	if recOld.Code != http.StatusForbidden {
		t.Fatalf("old playlist 111 = %d, want 403", recOld.Code)
	}
	// Shared FM endpoint is now live for netease and blocked for tencent.
	reqFM := httptest.NewRequest(http.MethodGet, "/api?server=netease&type=fm", nil)
	reqFM.Header.Set("X-Music-Origin-Key", strings.Repeat("s", 32))
	reqFM.Header.Set("Origin", "https://site.example")
	recFM := httptest.NewRecorder()
	reloader.ServeHTTP(recFM, reqFM)
	if recFM.Code != http.StatusOK || !strings.Contains(recFM.Body.String(), "FMTrack") {
		t.Fatalf("reloaded netease FM = %d: %s", recFM.Code, recFM.Body.String())
	}

	// Probe endpoint verifies playlist, FM, and empty results.
	probeOK := c.do(http.MethodPost, "/admin/api/site-gateway/test", adminapi.TestSiteGatewayTargetRequest{
		Server: "netease", Type: "playlist", ID: "222",
	})
	if probeOK.Code != http.StatusOK {
		t.Fatalf("POST site-gateway/test = %d: %s", probeOK.Code, probeOK.Body.String())
	}
	probeRes := decode[adminapi.TestSiteGatewayTargetResponse](t, probeOK)
	if !probeRes.OK || probeRes.TrackCount != 18 || probeRes.SampleTitle != "晴天 - 周杰伦" {
		t.Fatalf("unexpected probe response: %+v", probeRes)
	}
	probeEmpty := c.do(http.MethodPost, "/admin/api/site-gateway/test", adminapi.TestSiteGatewayTargetRequest{
		Server: "netease", Type: "playlist", ID: "999",
	})
	if probeEmpty.Code != http.StatusOK || decode[adminapi.TestSiteGatewayTargetResponse](t, probeEmpty).OK {
		t.Fatalf("expected ok=false for empty playlist, got %d %s", probeEmpty.Code, probeEmpty.Body.String())
	}

	// Non-admin user cannot access or mutate site-gateway config.
	if _, err := db.CreateUser(context.Background(), store.User{Username: "viewer", Role: "user", PasswordHash: nodeScrypt}); err != nil {
		t.Fatal(err)
	}
	viewer := login(t, admin, "viewer", "local-fixture-password", "")
	if got := viewer.do(http.MethodGet, "/admin/api/site-gateway", nil).Code; got != http.StatusForbidden {
		t.Fatalf("non-admin GET = %d, want 403", got)
	}

	// DELETE resets back to file config and hot-reloads playlist 111 back into service.
	del := c.do(http.MethodDelete, "/admin/api/site-gateway", nil)
	if del.Code != http.StatusOK {
		t.Fatalf("DELETE site-gateway = %d: %s", del.Code, del.Body.String())
	}
	var reset adminapi.SiteGatewayState
	if err := json.Unmarshal(del.Body.Bytes(), &reset); err != nil {
		t.Fatal(err)
	}
	if got, err := db.SiteGatewayConfig(context.Background()); err != nil || reset.Source != "file" || got != "" {
		t.Fatalf("expected reset to file source, got %+v raw=%q err=%v", reset, got, err)
	}
	reqBack := httptest.NewRequest(http.MethodGet, "/api?server=netease&type=playlist&id=111", nil)
	reqBack.Header.Set("X-Music-Origin-Key", strings.Repeat("s", 32))
	reqBack.Header.Set("Origin", "https://blog.example")
	recBack := httptest.NewRecorder()
	reloader.ServeHTTP(recBack, reqBack)
	if recBack.Code != http.StatusOK {
		t.Fatalf("restored playlist 111 = %d: %s", recBack.Code, recBack.Body.String())
	}
}
