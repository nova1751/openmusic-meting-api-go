package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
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
	"runtime/debug"
	"strconv"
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
	"github.com/nova1751/openmusic-meting-api-go/internal/providerhttp"
	"github.com/nova1751/openmusic-meting-api-go/internal/qishui"
	"github.com/nova1751/openmusic-meting-api-go/internal/sitegateway"
	"github.com/nova1751/openmusic-meting-api-go/internal/store"
	"github.com/nova1751/openmusic-meting-api-go/internal/tencent"
)

var version = "dev"

func main() {
	showVersion := flag.Bool("version", false, "print the Meting version")
	healthcheck := flag.Bool("healthcheck", false, "check local /readyz readiness and exit")
	flag.Parse()
	if *showVersion {
		fmt.Println(version)
		return
	}
	if *healthcheck {
		os.Exit(runHealthcheck())
	}
	logger := slog.New(slog.NewJSONHandler(os.Stderr, nil))
	slog.SetDefault(logger)
	configureMemoryLimit(logger)
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := run(ctx, logger); err != nil {
		logger.Error("server stopped", "error", err)
		os.Exit(1)
	}
}

func runHealthcheck() int {
	addr := strings.TrimSpace(os.Getenv("LISTEN_ADDR"))
	if addr == "" {
		port := strings.TrimSpace(os.Getenv("PORT"))
		if port == "" {
			port = "3000"
		}
		addr = net.JoinHostPort("127.0.0.1", port)
	} else if strings.HasPrefix(addr, ":") {
		addr = "127.0.0.1" + addr
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://"+addr+"/readyz", nil)
	if err != nil {
		return 1
	}
	resp, err := (&http.Client{Timeout: 3 * time.Second}).Do(req)
	if err != nil {
		return 1
	}
	providerhttp.DrainAndClose(resp.Body)
	if resp.StatusCode == http.StatusOK {
		return 0
	}
	return 1
}

// configureMemoryLimit applies a conservative Go soft memory limit on constrained
// Linux hosts (<= 1 GiB RAM) when GOMEMLIMIT is not explicitly set.
func configureMemoryLimit(logger *slog.Logger) {
	if strings.TrimSpace(os.Getenv("GOMEMLIMIT")) != "" {
		return
	}
	totalBytes := detectLinuxMemoryLimit()
	if totalBytes <= 0 || totalBytes > 1<<30 {
		return
	}
	soft := max(totalBytes*3/4, 128<<20)
	debug.SetMemoryLimit(soft)
	logger.Info("configured automatic Go memory limit", "limit_mib", soft>>20, "detected_mib", totalBytes>>20)
}

func detectLinuxMemoryLimit() int64 {
	// Prefer cgroup v2 memory.max when running inside a container limit.
	if raw, err := os.ReadFile("/sys/fs/cgroup/memory.max"); err == nil {
		text := strings.TrimSpace(string(raw))
		if text != "" && text != "max" {
			if n, err := strconv.ParseInt(text, 10, 64); err == nil && n > 0 {
				return n
			}
		}
	}
	raw, err := os.ReadFile("/proc/meminfo")
	if err != nil {
		return 0
	}
	for line := range strings.SplitSeq(string(raw), "\n") {
		if rest, ok := strings.CutPrefix(line, "MemTotal:"); ok {
			fields := strings.Fields(rest)
			if len(fields) >= 1 {
				if kib, err := strconv.ParseInt(fields[0], 10, 64); err == nil && kib > 0 {
					return kib << 10
				}
			}
			break
		}
	}
	return 0
}

func run(ctx context.Context, logger *slog.Logger) error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	var fileSiteConfig *sitegateway.Config
	if cfg.SiteGatewayConfig != "" {
		loaded, err := loadSiteGateway(cfg)
		if err != nil {
			return err
		}
		fileSiteConfig = &loaded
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
	var dbSiteConfig *sitegateway.Config
	if db != nil {
		raw, err := db.SiteGatewayConfig(ctx)
		if err != nil {
			return fmt.Errorf("read site gateway configuration: %w", err)
		}
		if raw = strings.TrimSpace(raw); raw != "" {
			parsed, err := parseStoredSiteGateway(raw, cfg)
			if err != nil {
				logger.Warn("ignoring invalid stored site gateway configuration", "error", err)
			} else {
				dbSiteConfig = &parsed
			}
		}
	}
	activeSiteConfig := dbSiteConfig
	siteGatewaySource := "database"
	if activeSiteConfig == nil {
		activeSiteConfig = fileSiteConfig
		if activeSiteConfig != nil {
			siteGatewaySource = "file"
		} else {
			siteGatewaySource = "none"
		}
	}

	client := upstreamClient(12*time.Second, true)
	defer client.CloseIdleConnections()
	audioClient := upstreamClient(60*time.Second, true)
	defer audioClient.CloseIdleConnections()
	serviceClient := providerhttp.SafeServiceClient(12 * time.Second)
	defer serviceClient.CloseIdleConnections()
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
	qsClient.SetSignerClient(serviceClient)
	media := qishui.NewAudio(audioClient)
	defer media.Close()
	if cfg.DataDir != "" {
		if err := media.EnableDiskCache(filepath.Join(cfg.DataDir, "qishui-audio-cache")); err != nil {
			logger.Warn("Qishui media disk cache could not be enabled", "error", err)
		}
	}
	options := httpapi.Options{
		Verifier:    auth.New(cfg.Token, cfg.RequireAssertion),
		LoudnessURL: loudness, LoudnessClient: serviceClient,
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
		options.AccountsVersion = db.AccountsVersion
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
	var reloader *sitegateway.Reloader
	var gatewayAddr string
	if cfg.SiteGatewayConfig != "" || cfg.SiteGatewayAddr != "" || dbSiteConfig != nil {
		gwToken := cfg.Token
		if gwToken == "" {
			var raw [32]byte
			if _, err := rand.Read(raw[:]); err != nil {
				return fmt.Errorf("generate site gateway internal token: %w", err)
			}
			gwToken = hex.EncodeToString(raw[:])
			options.Verifier.SetInternalToken(gwToken)
		}
		reloader, err = sitegateway.NewReloader(api, gwToken, cfg.SiteGatewaySecret)
		if err != nil {
			return err
		}
		if activeSiteConfig != nil {
			if _, err := reloader.Apply(*activeSiteConfig); err != nil {
				return err
			}
		}
		addr := cfg.SiteGatewayAddr
		if addr == "" {
			addr = "127.0.0.1:3358"
		}
		if !loopback(addr) {
			return errors.New("site gateway must listen on a loopback IP")
		}
		gatewayAddr = addr
		servers = append(servers, &http.Server{
			Addr: addr, Handler: reloader, ErrorLog: serverLog, ReadHeaderTimeout: 5 * time.Second,
			ReadTimeout: 15 * time.Second, WriteTimeout: 30 * time.Second,
			IdleTimeout: 60 * time.Second, MaxHeaderBytes: 16 << 10,
		})
	}
	if admin != nil {
		admin.AttachSiteGateway(nativeadmin.SiteGatewayRuntime{
			Reloader:              reloader,
			ListenAddr:            gatewayAddr,
			RequireSecret:         cfg.SiteGatewaySecret != "",
			FileConfig:            fileSiteConfig,
			EnvClientIPHeader:     cfg.SiteGatewayClientIPHeader,
			DefaultClientIPHeader: cfg.AdminClientIPHeader,
			Probe: func(probeCtx context.Context, server, kind, id string) (int, string, error) {
				source, ok := options.Sources[server]
				if !ok {
					return 0, "", errors.New("平台未配置")
				}
				res, err := source.Accounts.Lookup(probeCtx, music.Request{Platform: server, Type: kind, ID: id}, source.Provider)
				if err != nil {
					return 0, "", err
				}
				sample := ""
				if len(res.Items) > 0 {
					first := res.Items[0]
					title := first.Name
					if title == "" {
						title = first.Title
					}
					artist := first.Artist
					if artist == "" {
						artist = first.Author
					}
					if title != "" && artist != "" {
						sample = title + " - " + artist
					} else {
						sample = title
					}
				}
				return len(res.Items), sample, nil
			},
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
	if reloader != nil {
		logger.Info("site gateway listening", "address", gatewayAddr, "configured", activeSiteConfig != nil, "source", siteGatewaySource, "originSecret", reloader.RequireSecret(), "rateLimit", reloader.RateLimitEnabled(), "clientIPHeader", reloader.ClientIPHeader())
		if reloader.RateLimitEnabled() && reloader.ClientIPHeader() == "" {
			logger.Warn("site gateway rate limiter uses the proxy peer address because no client IP header is set; set SITE_GATEWAY_CLIENT_IP_HEADER, ADMIN_CLIENT_IP_HEADER, or clientIPHeader in the gateway config")
		}
	}

	var background sync.WaitGroup
	backgroundCtx, stopBackground := context.WithCancel(ctx)
	if admin != nil {
		background.Go(func() { admin.RunBackups(backgroundCtx) })
		background.Go(func() { admin.RunMonitor(backgroundCtx) })
	}
	if db != nil {
		background.Go(func() { flushTokenUsage(backgroundCtx, db, logger) })
	}
	if reloader != nil {
		background.Go(func() { reloader.Start(backgroundCtx) })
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
	var shutdownMu sync.Mutex
	var shutdownWG sync.WaitGroup
	for _, server := range servers {
		shutdownWG.Go(func() {
			if err := server.Shutdown(timeout); err != nil {
				_ = server.Close()
				shutdownMu.Lock()
				if runErr == nil {
					runErr = fmt.Errorf("shutdown: %w", err)
				}
				shutdownMu.Unlock()
			}
		})
	}
	shutdownWG.Wait()
	if admin != nil {
		admin.Close()
	}
	media.Close()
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
	admin, err := nativeadmin.New(nativeadmin.Options{
		Store: db, DataDir: cfg.DataDir, KeyFile: keyFile, Origin: cfg.PublicBase.String(), Logger: logger,
		Netease: neteaseClient, Kugou: kgClient, Tencent: qqClient,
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
	if siteConfig.PublicBase == "" && cfg.PublicBase != nil {
		siteConfig.PublicBase = cfg.PublicBase.String()
	}
	siteBase, err := config.ParseBaseURL(siteConfig.PublicBase)
	if cfg.PublicBase == nil || err != nil || cfg.PublicBase.String() != siteBase.String() {
		return siteConfig, errors.New("PUBLIC_BASE_URL must match the site gateway public base")
	}
	applySiteGatewayEnvDefaults(&siteConfig, cfg)
	return siteConfig, nil
}

func parseStoredSiteGateway(raw string, cfg config.Config) (sitegateway.Config, error) {
	var siteConfig sitegateway.Config
	if err := json.Unmarshal([]byte(raw), &siteConfig); err != nil {
		return siteConfig, fmt.Errorf("invalid stored site gateway config: %w", err)
	}
	if cfg.PublicBase == nil {
		return siteConfig, errors.New("PUBLIC_BASE_URL is required for site gateway")
	}
	siteConfig.PublicBase = cfg.PublicBase.String()
	applySiteGatewayEnvDefaults(&siteConfig, cfg)
	return sitegateway.NormalizeConfig(siteConfig)
}

func applySiteGatewayEnvDefaults(siteConfig *sitegateway.Config, cfg config.Config) {
	if cfg.SiteGatewayClientIPHeader != "" {
		siteConfig.ClientIPHeader = cfg.SiteGatewayClientIPHeader
	} else if siteConfig.ClientIPHeader == "" && cfg.AdminClientIPHeader != "" {
		siteConfig.ClientIPHeader = cfg.AdminClientIPHeader
	}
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
		ResponseHeaderTimeout: min(timeout, 15*time.Second), ExpectContinueTimeout: time.Second,
	}
	if useEnvProxy {
		transport.Proxy = http.ProxyFromEnvironment
	}
	return &http.Client{Transport: transport, Timeout: timeout,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
}
