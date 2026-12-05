package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/nova1751/openmusic-meting-api-go/internal/auth"
	"github.com/nova1751/openmusic-meting-api-go/internal/config"
	"github.com/nova1751/openmusic-meting-api-go/internal/httpapi"
	"github.com/nova1751/openmusic-meting-api-go/internal/kugou"
	"github.com/nova1751/openmusic-meting-api-go/internal/music"
	"github.com/nova1751/openmusic-meting-api-go/internal/nativeadmin"
	"github.com/nova1751/openmusic-meting-api-go/internal/netease"
	"github.com/nova1751/openmusic-meting-api-go/internal/nodeimport"
	"github.com/nova1751/openmusic-meting-api-go/internal/qishui"
	"github.com/nova1751/openmusic-meting-api-go/internal/sitegateway"
	"github.com/nova1751/openmusic-meting-api-go/internal/store"
	"github.com/nova1751/openmusic-meting-api-go/internal/tencent"
)

var version = "dev"

func main() {
	showVersion := flag.Bool("version", false, "print the Meting version")
	flag.Parse()
	if *showVersion {
		fmt.Println(version)
		return
	}
	logger := slog.New(slog.NewJSONHandler(os.Stderr, nil))
	slog.SetDefault(logger)
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := run(ctx, logger); err != nil {
		logger.Error("server stopped", "error", err)
		os.Exit(1)
	}
}

func run(ctx context.Context, logger *slog.Logger) error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	siteConfig, err := loadSiteGateway(cfg)
	if err != nil {
		return err
	}
	var db *store.Store
	var keyFile string
	if cfg.DataDir != "" {
		db, keyFile, err = openStore(ctx, cfg, logger)
		if err != nil {
			return err
		}
		defer db.Close()
		if err := checkAPIToken(ctx, cfg, db, logger); err != nil {
			return err
		}
	}

	client := upstreamClient(12*time.Second, true)
	defer client.CloseIdleConnections()
	audioClient := upstreamClient(60*time.Second, true)
	defer audioClient.CloseIdleConnections()
	// Settings saved in the admin take precedence over the environment.
	setting := func(stored func(store.Settings) string, fallback string) func() string {
		return func() string {
			if db != nil {
				if value := strings.TrimSpace(stored(db.Settings())); value != "" {
					return value
				}
			}
			return fallback
		}
	}
	signer := setting(func(v store.Settings) string { return v.QishuiSignerURL }, cfg.QishuiSigner)
	loudness := setting(func(v store.Settings) string { return v.LoudnessServiceURL }, cfg.LoudnessURL)

	neteaseClient := netease.New(client, cfg.DJPageDelay)
	qqClient, kgClient, qsClient := tencent.New(client), kugou.New(client), qishui.New(client, signer)
	media := qishui.NewAudio(audioClient)
	if cfg.DataDir != "" {
		if err := media.EnableDiskCache(filepath.Join(cfg.DataDir, "qishui-audio-cache")); err != nil {
			logger.Warn("Qishui media disk cache could not be enabled", "error", err)
		}
	}
	options := httpapi.Options{
		Verifier:    auth.New(cfg.Token, cfg.RequireAssertion),
		LoudnessURL: loudness, LoudnessClient: client,
		Sources:    map[string]httpapi.Source{},
		Audio:      media,
		PublicBase: cfg.PublicBase,
		Timeout:    cfg.RequestTimeout, Logger: logger,
	}
	for platform, provider := range map[string]music.Provider{
		"netease": neteaseClient, "tencent": qqClient, "kugou": kgClient, "qishui": qsClient,
	} {
		pool := music.NewAccountPool(cfg.Accounts[platform])
		if db != nil {
			pool.SetVersionedLoader(db.AccountsVersion, func() ([]music.Account, error) {
				ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
				defer cancel()
				accounts, err := db.CachedPlaybackAccounts(ctx)
				return accounts[platform], err
			})
		}
		options.Sources[platform] = httpapi.Source{Provider: provider, Accounts: pool}
	}
	if db != nil {
		options.Ready = db.Ping
		options.Verifier.SetStoredTokens(func(token string) (string, bool) {
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			id, err := db.TokenID(ctx, token)
			return id, err == nil
		}, db.RecordTokenUse)
		if !cfg.AssertionFromEnv {
			options.Verifier.SetAssertionSetting(func() bool { return db.Settings().OpenMusicAuth })
		}
	}

	var admin *nativeadmin.Admin
	if cfg.NativeAdmin {
		if admin, err = newAdmin(ctx, cfg, db, keyFile, logger, neteaseClient, kgClient, qqClient, qsClient); err != nil {
			return err
		}
		options.Admin = admin
		options.AdminPage = admin.PagePath
		options.Contributions = admin.Contributions
	}
	api := httpapi.New(options)

	serverLog := slog.NewLogLogger(logger.Handler(), slog.LevelWarn)
	servers := []*http.Server{{
		Addr: cfg.Addr, Handler: api, ErrorLog: serverLog,
		ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 15 * time.Second,
		WriteTimeout: 125 * time.Second, IdleTimeout: 60 * time.Second, MaxHeaderBytes: 64 << 10,
	}}
	var gateway *sitegateway.Gateway
	if cfg.SiteGatewayConfig != "" {
		gateway, err = sitegateway.New(api, cfg.Token, cfg.SiteGatewaySecret, siteConfig)
		if err != nil {
			return err
		}
		addr := cfg.SiteGatewayAddr
		if addr == "" {
			addr = "127.0.0.1:3358"
		}
		if !loopback(addr) {
			return errors.New("site gateway must listen on a loopback IP")
		}
		servers = append(servers, &http.Server{
			Addr: addr, Handler: gateway, ErrorLog: serverLog, ReadHeaderTimeout: 5 * time.Second,
			ReadTimeout: 15 * time.Second, WriteTimeout: 30 * time.Second,
			IdleTimeout: 60 * time.Second, MaxHeaderBytes: 16 << 10,
		})
	}
	listeners := make([]net.Listener, 0, len(servers))
	for _, server := range servers {
		listener, err := net.Listen("tcp", server.Addr)
		if err != nil {
			return fmt.Errorf("listen on %s: %w", server.Addr, err)
		}
		defer listener.Close()
		listeners = append(listeners, listener)
	}
	logger.Info("server listening", "address", listeners[0].Addr().String(), "admin", admin != nil, "database", db != nil, "version", version)

	var background sync.WaitGroup
	backgroundCtx, stopBackground := context.WithCancel(ctx)
	if admin != nil {
		background.Go(func() { admin.RunBackups(backgroundCtx) })
		background.Go(func() { admin.RunMonitor(backgroundCtx) })
	}
	if db != nil {
		background.Go(func() { flushTokenUsage(backgroundCtx, db, logger) })
	}
	if gateway != nil {
		background.Go(func() { gateway.Warm(backgroundCtx) })
	}

	result := make(chan error, len(servers))
	for i := range servers {
		go func() { result <- servers[i].Serve(listeners[i]) }()
	}
	var runErr error
	select {
	case err := <-result:
		if !errors.Is(err, http.ErrServerClosed) {
			runErr = err
		}
	case <-ctx.Done():
	}
	timeout, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	for _, server := range servers {
		if err := server.Shutdown(timeout); err != nil {
			_ = server.Close()
			if runErr == nil {
				runErr = fmt.Errorf("shutdown: %w", err)
			}
		}
	}
	stopBackground()
	background.Wait()
	return runErr
}

// checkAPIToken refuses to start a service that could never authorise an API
// request: without METING_API_TOKEN, a stored token or the admin to create one.
func checkAPIToken(ctx context.Context, cfg config.Config, db *store.Store, logger *slog.Logger) error {
	if cfg.Token != "" {
		return nil
	}
	found, err := db.HasTokens(ctx)
	switch {
	case err != nil:
		return fmt.Errorf("check API tokens: %w", err)
	case !found && !cfg.NativeAdmin:
		return errors.New("no API token: set METING_API_TOKEN, or enable METING_NATIVE_ADMIN and create one there")
	case !found:
		// The admin is the only place a token can be created, so it must start.
		logger.Warn("no API token yet; /api rejects every request until one is created in the admin")
	}
	return nil
}

// openStore opens the database, creating the credential key on first use and
// importing a Node.js data directory into an empty database. keyFile is the
// key's path when it lives in a file, so backups can include it.
func openStore(ctx context.Context, cfg config.Config, logger *slog.Logger) (*store.Store, string, error) {
	if err := os.MkdirAll(cfg.DataDir, 0o700); err != nil {
		return nil, "", fmt.Errorf("create data directory: %w", err)
	}
	var key []byte
	var err error
	keyFile := cfg.CookieKeyFile
	switch {
	case cfg.CookieKeyValue != "":
		keyFile = ""
		key, err = store.ParseKey(cfg.CookieKeyValue)
	case keyFile != "":
		key, err = store.ReadKeyFile(keyFile)
	default:
		keyFile = filepath.Join(cfg.DataDir, "cookie-encryption.key")
		// Only a new database gets a new key; an existing one needs the key it was sealed with.
		if _, statErr := os.Stat(store.DefaultPath(cfg.DataDir)); statErr == nil {
			key, err = store.ReadKeyFile(keyFile)
			if errors.Is(err, os.ErrNotExist) {
				err = fmt.Errorf("%s is missing but the database already exists; restore it, or set "+
					"METING_COOKIE_ENCRYPTION_KEY or METING_COOKIE_KEY_FILE to the key the database uses", keyFile)
			}
		} else {
			key, err = store.LoadOrCreateKeyFile(keyFile)
		}
	}
	if err != nil {
		return nil, "", fmt.Errorf("credential key: %w", err)
	}
	db, err := store.Open(ctx, store.DefaultPath(cfg.DataDir), key)
	if err != nil {
		return nil, "", err
	}
	db.SetLogger(logger)
	if cfg.ImportNodeDir != "" {
		if err := importNode(ctx, cfg, db, logger); err != nil {
			_ = db.Close()
			return nil, "", fmt.Errorf("import %s: %w", cfg.ImportNodeDir, err)
		}
	}
	return db, keyFile, nil
}

func importNode(ctx context.Context, cfg config.Config, db *store.Store, logger *slog.Logger) error {
	empty, err := db.Empty(ctx)
	if err != nil {
		return err
	}
	if !empty {
		source, _ := db.Meta(ctx, "imported_from")
		logger.Info("database already has data; Node import skipped", "imported_from", source)
		return nil
	}
	nodeKey, err := nodeimport.KeyFromEnvironment(cfg.CookieKeyValue, cfg.CookieKeyFile)
	if err != nil {
		return err
	}
	snapshot, warnings, err := nodeimport.Read(nodeimport.Options{Dir: cfg.ImportNodeDir, Key: nodeKey})
	if err != nil {
		return err
	}
	for _, warning := range warnings {
		logger.Warn("Node import", "detail", warning)
	}
	// An empty snapshot almost always means a wrong mount; importing it would
	// make the database non-empty and block the real import for good.
	if len(snapshot.Users) == 0 && len(snapshot.Accounts) == 0 && len(snapshot.Tokens) == 0 {
		return errors.New("no users, accounts or API tokens found; check that the directory is the Node.js data " +
			"directory (users.json, cookies.json, api_tokens.json)")
	}
	if err := db.Import(ctx, snapshot); err != nil {
		return err
	}
	logger.Info("imported Node data", "users", len(snapshot.Users), "accounts", len(snapshot.Accounts),
		"tokens", len(snapshot.Tokens), "events", len(snapshot.MonitorEvents))
	return nil
}

func newAdmin(ctx context.Context, cfg config.Config, db *store.Store, keyFile string, logger *slog.Logger,
	neteaseClient *netease.Client, kgClient *kugou.Client, qqClient *tencent.Client, qsClient *qishui.Client) (*nativeadmin.Admin, error) {
	if !loopback(cfg.Addr) {
		return nil, errors.New("the native admin requires a loopback listener behind a TLS proxy")
	}
	if cfg.AdminClientIPHeader == "" {
		logger.Warn("ADMIN_CLIENT_IP_HEADER is not set, so every visitor shares the proxy's address for login " +
			"lockouts; set it to the header your reverse proxy writes (X-Forwarded-For or X-Real-IP)")
	}
	var qishuiQR *qishui.QRBrowser
	if cfg.QishuiAssetsDir != "" {
		var err error
		if qishuiQR, err = qishui.NewQRBrowser(ctx, cfg.QishuiAssetsDir, cfg.QishuiChromiumPath); err != nil {
			return nil, fmt.Errorf("initialize Qishui scanner: %w", err)
		}
	}
	admin, err := nativeadmin.New(nativeadmin.Options{
		Store: db, DataDir: cfg.DataDir, KeyFile: keyFile, Origin: cfg.PublicBase.String(), Logger: logger,
		Netease: neteaseClient, Kugou: kgClient, Tencent: qqClient, QishuiQR: qishuiQR,
		QQBrowser:            tencent.NewVerificationBrowser(ctx, cfg.QishuiChromiumPath),
		Validators:           map[string]music.AccountValidator{"tencent": qqClient.Account, "kugou": kgClient.Account, "qishui": qsClient.Account},
		OpenMusicAuthFromEnv: cfg.AssertionFromEnv,
		ClientIPHeader:       cfg.AdminClientIPHeader,
	})
	if err != nil {
		return nil, fmt.Errorf("initialize native admin: %w", err)
	}
	if err := admin.Initialize(ctx, cfg.AdminUsername, cfg.AdminPassword); err != nil {
		return nil, fmt.Errorf("initialize administrator: %w", err)
	}
	return admin, nil
}

func loadSiteGateway(cfg config.Config) (sitegateway.Config, error) {
	var siteConfig sitegateway.Config
	if cfg.SiteGatewayConfig == "" {
		return siteConfig, nil
	}
	file, err := os.Open(cfg.SiteGatewayConfig)
	if err != nil {
		return siteConfig, fmt.Errorf("open site gateway config: %w", err)
	}
	defer file.Close()
	decoder := json.NewDecoder(io.LimitReader(file, 64<<10))
	decoder.DisallowUnknownFields()
	err = decoder.Decode(&siteConfig)
	if err == nil && decoder.Decode(new(any)) != io.EOF {
		err = errors.New("trailing site gateway config data")
	}
	if err != nil {
		return siteConfig, fmt.Errorf("invalid site gateway config: %w", err)
	}
	siteBase, err := config.ParseBaseURL(siteConfig.PublicBase)
	if cfg.PublicBase == nil || err != nil || cfg.PublicBase.String() != siteBase.String() {
		return siteConfig, errors.New("PUBLIC_BASE_URL must match the site gateway public base")
	}
	return siteConfig, nil
}

// flushTokenUsage writes token statistics every ten seconds and once more on shutdown.
func flushTokenUsage(ctx context.Context, db *store.Store, logger *slog.Logger) {
	ticker := time.NewTicker(10 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ticker.C:
		case <-ctx.Done():
			final, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			if err := db.FlushTokenUsage(final); err != nil {
				logger.Warn("could not store API token usage", "error", err)
			}
			return
		}
		if err := db.FlushTokenUsage(ctx); err != nil {
			logger.Warn("could not store API token usage", "error", err)
		}
	}
}

func loopback(addr string) bool {
	host, _, err := net.SplitHostPort(addr)
	ip := net.ParseIP(host)
	return err == nil && ip != nil && ip.IsLoopback()
}

func upstreamClient(timeout time.Duration, useEnvProxy bool) *http.Client {
	transport := &http.Transport{
		DialContext:       (&net.Dialer{Timeout: 4 * time.Second, KeepAlive: 30 * time.Second}).DialContext,
		ForceAttemptHTTP2: true, MaxIdleConns: 64, MaxIdleConnsPerHost: 16, MaxConnsPerHost: 50,
		IdleConnTimeout: 60 * time.Second, TLSHandshakeTimeout: 5 * time.Second,
		ResponseHeaderTimeout: 20 * time.Second, ExpectContinueTimeout: time.Second,
	}
	if useEnvProxy {
		transport.Proxy = http.ProxyFromEnvironment
	}
	return &http.Client{Transport: transport, Timeout: timeout,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
}
