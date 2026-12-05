package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const token = "0123456789abcdef0123456789abcdef"

// isolate clears every variable Load reads so the host environment cannot leak in.
func isolate(t *testing.T) {
	t.Helper()
	for _, name := range []string{
		"LISTEN_ADDR", "PORT", "METING_API_TOKEN", "OPENMUSIC_AUTH_ENABLED", "METING_DATA_DIR",
		"METING_IMPORT_NODE_DIR", "METING_COOKIE_KEY_FILE", "METING_COOKIE_ENCRYPTION_KEY", "METING_NATIVE_ADMIN", "ADMIN_CLIENT_IP_HEADER",
		"ADMIN_USERNAME", "ADMIN_PASSWORD", "PUBLIC_BASE_URL", "REQUEST_TIMEOUT", "NETEASE_DJ_PAGE_DELAY_MS",
		"NETEASE_ACCOUNTS_FILE", "TENCENT_ACCOUNTS_FILE", "KUGOU_ACCOUNTS_FILE", "QISHUI_ACCOUNTS_FILE",
		"QISHUI_SIGNER_URL", "LOUDNESS_SERVICE_URL", "METING_SITE_GATEWAY_CONFIG", "METING_SITE_GATEWAY_ADDR",
		"MUSIC_ORIGIN_SECRET", "SITE_GATEWAY_CLIENT_IP_HEADER",
		"LEGACY_URL", "LEGACY_BRIDGE_KEY", "METING_NODE_DATA_DIR", "METING_NODE_TOKEN_NAME",
	} {
		t.Setenv(name, "")
	}
}

func TestLoadRejectsInvalidCombinations(t *testing.T) {
	accounts := filepath.Join(t.TempDir(), "netease.json")
	if err := os.WriteFile(accounts, []byte(`[{"cookie":"MUSIC_U=x","membership":"vip"}]`), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name string
		env  map[string]string
		want string
	}{
		{"no credentials", nil, "METING_API_TOKEN"},
		{"short token", map[string]string{"METING_API_TOKEN": "short"}, "32 characters"},
		{"removed compatibility mode", map[string]string{"METING_API_TOKEN": token, "LEGACY_URL": "http://legacy:3000"}, "no longer supported"},
		{"removed Node data variable", map[string]string{"METING_DATA_DIR": "/data", "METING_NODE_DATA_DIR": "/old"}, "METING_IMPORT_NODE_DIR"},
		{"import without database", map[string]string{"METING_API_TOKEN": token, "METING_IMPORT_NODE_DIR": "/old"}, "needs METING_DATA_DIR"},
		{"account file with database", map[string]string{"METING_DATA_DIR": "/data", "NETEASE_ACCOUNTS_FILE": accounts}, "cannot be combined"},
		{"admin without HTTPS origin", map[string]string{"METING_DATA_DIR": "/data", "METING_NATIVE_ADMIN": "true", "PUBLIC_BASE_URL": "http://music.example"}, "HTTPS PUBLIC_BASE_URL"},
		{"admin without database", map[string]string{"METING_API_TOKEN": token, "METING_NATIVE_ADMIN": "true", "PUBLIC_BASE_URL": "https://music.example"}, "METING_DATA_DIR"},
		{"invalid client IP header", map[string]string{"METING_DATA_DIR": "/data", "ADMIN_CLIENT_IP_HEADER": "X-Real-IP: 1.2.3.4"}, "ADMIN_CLIENT_IP_HEADER"},
		{"invalid gateway client IP header", map[string]string{"METING_DATA_DIR": "/data", "SITE_GATEWAY_CLIENT_IP_HEADER": "X-Forwarded-For; bad"}, "SITE_GATEWAY_CLIENT_IP_HEADER"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			isolate(t)
			for name, value := range tc.env {
				t.Setenv(name, value)
			}
			if _, err := Load(); err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("want error containing %q, got %v", tc.want, err)
			}
		})
	}
}

func TestLoadDataDirectoryMode(t *testing.T) {
	isolate(t)
	t.Setenv("METING_DATA_DIR", "/data")
	t.Setenv("METING_IMPORT_NODE_DIR", "/old")
	t.Setenv("METING_NATIVE_ADMIN", "true")
	t.Setenv("PUBLIC_BASE_URL", "https://music.example/meting/")
	t.Setenv("PORT", "8080")
	t.Setenv("ADMIN_CLIENT_IP_HEADER", "x-real-ip")
	t.Setenv("SITE_GATEWAY_CLIENT_IP_HEADER", "cf-connecting-ip")
	cfg, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.AdminClientIPHeader != "X-Real-Ip" || cfg.SiteGatewayClientIPHeader != "Cf-Connecting-Ip" {
		t.Fatalf("client IP headers admin=%q gw=%q", cfg.AdminClientIPHeader, cfg.SiteGatewayClientIPHeader)
	}
	if cfg.Addr != "127.0.0.1:8080" || cfg.DataDir != "/data" || cfg.ImportNodeDir != "/old" || !cfg.NativeAdmin ||
		cfg.PublicBase.String() != "https://music.example/meting" || !cfg.RequireAssertion || cfg.AssertionFromEnv {
		t.Fatalf("config: %+v", cfg)
	}
}

func TestLoadAccountFileMode(t *testing.T) {
	isolate(t)
	accounts := filepath.Join(t.TempDir(), "netease.json")
	if err := os.WriteFile(accounts, []byte(`[{"cookie":" MUSIC_U=x ","membership":"vip","fmPriority":true}]`), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("METING_API_TOKEN", token)
	t.Setenv("NETEASE_ACCOUNTS_FILE", accounts)
	t.Setenv("OPENMUSIC_AUTH_ENABLED", "false")
	cfg, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	got := cfg.Accounts["netease"]
	if len(got) != 1 || got[0].Cookie != "MUSIC_U=x" || !got[0].FMPriority || cfg.RequireAssertion || !cfg.AssertionFromEnv {
		t.Fatalf("config: %+v", cfg)
	}
}

func TestParseBaseURLCanonicalisesTheOrigin(t *testing.T) {
	for raw, want := range map[string]string{
		"https://Music.Example.com:443/": "https://music.example.com",
		"HTTPS://music.example.com/api/": "https://music.example.com/api",
		"http://LOCALHOST:80":            "http://localhost",
		"https://music.example.com:8443": "https://music.example.com:8443",
		"https://[::1]:443":              "https://[::1]",
	} {
		u, err := ParseBaseURL(raw)
		if err != nil || u.String() != want {
			t.Errorf("%s: %v %v, want %s", raw, u, err, want)
		}
	}
	for _, raw := range []string{"ftp://music.example", "https://user@music.example", "https://music.example/?q", "/relative"} {
		if _, err := ParseBaseURL(raw); err == nil {
			t.Errorf("%s accepted", raw)
		}
	}
}
