package main

import (
	"context"
	"encoding/hex"
	"errors"
	"io"
	"log/slog"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/nova1751/openmusic-meting-api-go/internal/config"
	"github.com/nova1751/openmusic-meting-api-go/internal/store"
)

var quiet = slog.New(slog.NewTextHandler(io.Discard, nil))

func open(t *testing.T, cfg config.Config) (*store.Store, error) {
	t.Helper()
	db, _, err := openStore(context.Background(), cfg, quiet)
	if err == nil {
		t.Cleanup(func() { _ = db.Close() })
	}
	return db, err
}

func TestAPITokenCheck(t *testing.T) {
	ctx := context.Background()
	db, err := open(t, config.Config{DataDir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	if err := checkAPIToken(ctx, config.Config{}, db, quiet); err == nil {
		t.Fatal("started without any way to authorise API requests")
	}
	if err := checkAPIToken(ctx, config.Config{NativeAdmin: true}, db, quiet); err != nil {
		t.Fatalf("admin enabled, no token yet: %v", err)
	}
	if err := checkAPIToken(ctx, config.Config{Token: strings.Repeat("t", 32)}, db, quiet); err != nil {
		t.Fatal(err)
	}
	if _, _, err := db.CreateToken(ctx, "site", "root"); err != nil {
		t.Fatal(err)
	}
	if err := checkAPIToken(ctx, config.Config{}, db, quiet); err != nil {
		t.Fatalf("stored token: %v", err)
	}
}

func TestOpenStoreGuardsTheCredentialKey(t *testing.T) {
	dir := t.TempDir()
	db, err := open(t, config.Config{DataDir: dir})
	if err != nil {
		t.Fatal(err)
	}
	_ = db.Close()
	keyFile := filepath.Join(dir, "cookie-encryption.key")
	if _, err := os.Stat(keyFile); err != nil {
		t.Fatalf("first start did not create the key: %v", err)
	}
	if _, err := open(t, config.Config{DataDir: dir}); err != nil {
		t.Fatalf("restart with the key: %v", err)
	}

	other := hex.EncodeToString(make([]byte, 32))
	if _, err := open(t, config.Config{DataDir: dir, CookieKeyValue: other}); !errors.Is(err, store.ErrKeyMismatch) {
		t.Fatalf("another key: %v", err)
	}
	if err := os.Rename(keyFile, keyFile+".lost"); err != nil {
		t.Fatal(err)
	}
	if _, err := open(t, config.Config{DataDir: dir}); err == nil || !strings.Contains(err.Error(), "is missing") {
		t.Fatalf("missing key file: %v", err)
	}
	if _, err := os.Stat(keyFile); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("a replacement key was created")
	}
}

func TestImportFromAnEmptyDirectoryFails(t *testing.T) {
	dir, empty := t.TempDir(), t.TempDir()
	if _, err := open(t, config.Config{DataDir: dir, ImportNodeDir: empty}); err == nil || !strings.Contains(err.Error(), "no users, accounts or API tokens") {
		t.Fatalf("empty import: %v", err)
	}
	db, err := open(t, config.Config{DataDir: dir})
	if err != nil {
		t.Fatal(err)
	}
	if isEmpty, err := db.Empty(context.Background()); err != nil || !isEmpty {
		t.Fatalf("failed import left data behind: %v %v", isEmpty, err)
	}
	// Once the mount is fixed, the import runs.
	if err := os.WriteFile(filepath.Join(empty, "api_tokens.json"),
		[]byte(`{"t1":{"name":"site","token":"plain-token-value-that-is-long-enough-0001","createdAt":5}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	_ = db.Close()
	db, err = open(t, config.Config{DataDir: dir, ImportNodeDir: empty})
	if err != nil {
		t.Fatal(err)
	}
	if found, err := db.HasTokens(context.Background()); err != nil || !found {
		t.Fatalf("import after fixing the mount: %v %v", found, err)
	}
}

func TestLoadSiteGatewayDefaults(t *testing.T) {
	base, err := url.Parse("https://music.example")
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	gwPath := filepath.Join(dir, "gw.json")
	if err := os.WriteFile(gwPath, []byte(`{"origins":["https://blog.example"],"collections":[{"server":"netease","type":"playlist","id":"1"}]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	got, err := loadSiteGateway(config.Config{
		PublicBase:                base,
		SiteGatewayConfig:         gwPath,
		AdminClientIPHeader:       "X-Real-Ip",
		SiteGatewayClientIPHeader: "Cf-Connecting-Ip",
	})
	if err != nil {
		t.Fatal(err)
	}
	if got.PublicBase != "https://music.example" || got.ClientIPHeader != "Cf-Connecting-Ip" {
		t.Fatalf("unexpected defaults: %+v", got)
	}

	gotAdminFallback, err := loadSiteGateway(config.Config{
		PublicBase:          base,
		SiteGatewayConfig:   gwPath,
		AdminClientIPHeader: "X-Real-Ip",
	})
	if err != nil {
		t.Fatal(err)
	}
	if gotAdminFallback.ClientIPHeader != "X-Real-Ip" {
		t.Fatalf("expected AdminClientIPHeader fallback, got %q", gotAdminFallback.ClientIPHeader)
	}

	stored, err := parseStoredSiteGateway(`{"origins":["https://blog.example"],"collections":[{"server":"netease","type":"playlist","id":"9"}]}`, config.Config{
		PublicBase:          base,
		AdminClientIPHeader: "X-Real-Ip",
	})
	if err != nil {
		t.Fatalf("parseStoredSiteGateway: %v", err)
	}
	if stored.PublicBase != "https://music.example" || stored.ClientIPHeader != "X-Real-Ip" || len(stored.Collections) != 1 {
		t.Fatalf("unexpected stored config: %+v", stored)
	}
}
