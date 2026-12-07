// Package nativeadmin serves the account manager UI and its JSON API. Music
// cookies never leave the server: the API only reports account metadata.
package nativeadmin

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"net/url"
	"path/filepath"
	"strings"
	"sync"

	"github.com/nova1751/openmusic-meting-api-go/internal/kugou"
	"github.com/nova1751/openmusic-meting-api-go/internal/music"
	"github.com/nova1751/openmusic-meting-api-go/internal/netease"
	"github.com/nova1751/openmusic-meting-api-go/internal/store"
	"github.com/nova1751/openmusic-meting-api-go/internal/tencent"
)

type Options struct {
	Store *store.Store
	// DataDir holds the backups directory.
	DataDir string
	// KeyFile is the credential key file; empty when the key comes from the
	// environment. Backups include it only when it lives inside DataDir, so a
	// key kept elsewhere on purpose is never copied next to the database.
	KeyFile string
	// Origin is the HTTPS origin the browser uses; state-changing requests must match it.
	Origin string
	Logger *slog.Logger

	Netease    *netease.Client
	Kugou      *kugou.Client
	Tencent    *tencent.Client
	Validators map[string]music.AccountValidator

	// OpenMusicAuthFromEnv is true when OPENMUSIC_AUTH_ENABLED overrides the stored setting.
	OpenMusicAuthFromEnv bool
	// ClientIPHeader is the header in which the reverse proxy passes the
	// client address (X-Forwarded-For uses its rightmost entry). Only this one
	// header is trusted; when empty, every visitor shares the proxy's address.
	ClientIPHeader string
}

type Admin struct {
	Options
	origin string
	// backupKey is KeyFile when backups may copy it.
	backupKey string
	mux       *http.ServeMux
	sessions  *sessionStore
	logins    *loginLimiter
	// passwordSlots bounds concurrent password hashing so a login flood cannot exhaust memory.
	passwordSlots chan struct{}
	backupMu      sync.Mutex
	backups       chan struct{}
	monitor       monitorState
	siteGateway   SiteGatewayRuntime
}

func New(opts Options) (*Admin, error) {
	u, err := url.Parse(opts.Origin)
	if err != nil || u.Scheme != "https" || u.Host == "" || u.User != nil || strings.Trim(u.Path, "/") != "" ||
		u.RawQuery != "" || u.Fragment != "" {
		return nil, errors.New("native admin requires an HTTPS origin without a path")
	}
	if opts.Store == nil || opts.Netease == nil || opts.DataDir == "" {
		return nil, errors.New("native admin requires a store, a data directory and the NetEase client")
	}
	if opts.Logger == nil {
		opts.Logger = slog.Default()
	}
	origin, _ := canonicalOrigin(opts.Origin)
	a := &Admin{Options: opts, origin: origin, mux: http.NewServeMux(),
		sessions: newSessionStore(), logins: newLoginLimiter(), passwordSlots: make(chan struct{}, passwordChecks),
		backups: make(chan struct{}, 1)}
	if opts.KeyFile != "" {
		if insideDir(opts.DataDir, opts.KeyFile) {
			a.backupKey = opts.KeyFile
		} else {
			opts.Logger.Info("credential key file is outside the data directory and not included in backups; back it up separately",
				"key_file", opts.KeyFile)
		}
	}
	a.routes()
	return a, nil
}

// insideDir reports whether path lies within dir after resolving symlinks.
func insideDir(dir, path string) bool {
	absDir, errDir := filepath.Abs(dir)
	absPath, errPath := filepath.Abs(path)
	if errDir != nil || errPath != nil {
		return false
	}
	if resolved, err := filepath.EvalSymlinks(absDir); err == nil {
		absDir = resolved
	}
	if resolved, err := filepath.EvalSymlinks(absPath); err == nil {
		absPath = resolved
	} else if parent, err := filepath.EvalSymlinks(filepath.Dir(absPath)); err == nil {
		absPath = filepath.Join(parent, filepath.Base(absPath))
	}
	rel, err := filepath.Rel(absDir, absPath)
	return err == nil && filepath.IsLocal(rel)
}

// Close releases active sessions and any background QR listeners on shutdown.
func (a *Admin) Close() {
	if a == nil || a.sessions == nil {
		return
	}
	a.sessions.closeAll()
}

// hashPassword bounds concurrent Argon2id allocations using the shared password slot pool.
func (a *Admin) hashPassword(ctx context.Context, password string) (string, error) {
	select {
	case a.passwordSlots <- struct{}{}:
		defer func() { <-a.passwordSlots }()
	case <-ctx.Done():
		return "", ctx.Err()
	}
	return hashPassword(password)
}

// Initialize creates the first administrator when the database has no users.
func (a *Admin) Initialize(ctx context.Context, username, password string) error {
	exists, err := a.Store.HasUsers(ctx)
	if err != nil || exists {
		return err
	}
	if username == "" {
		username = "admin"
	}
	if !validUsername(username) || !validPassword(password) {
		return errors.New("a new installation needs ADMIN_PASSWORD with at least 8 characters")
	}
	hash, err := hashPassword(password)
	if err != nil {
		return err
	}
	_, err = a.Store.CreateUser(ctx, store.User{Username: username, Role: "admin", PasswordHash: hash, CreatedBy: "system"})
	return err
}

func (a *Admin) routes() {
	a.handle("POST /admin/api/session", public, a.login)
	a.handle("GET /admin/api/session", signedIn, a.currentSession)
	a.handle("DELETE /admin/api/session", signedIn, a.logout)
	a.handle("GET /admin/api/overview", adminOnly, a.overview)

	a.handle("PUT /admin/api/profile/username", signedIn, a.changeUsername)
	a.handle("PUT /admin/api/profile/password", signedIn, a.changePassword)
	a.handle("GET /admin/api/profile/2fa", signedIn, a.twoFactorStatus)
	a.handle("POST /admin/api/profile/2fa/setup", signedIn, a.setupTwoFactor)
	a.handle("GET /admin/api/profile/2fa/qr", signedIn, a.twoFactorQR)
	a.handle("POST /admin/api/profile/2fa/enable", signedIn, a.enableTwoFactor)
	a.handle("POST /admin/api/profile/2fa/disable", signedIn, a.disableTwoFactor)

	a.handle("GET /admin/api/users", adminOnly, a.listUsers)
	a.handle("POST /admin/api/users", adminOnly, a.createUser)
	a.handle("PATCH /admin/api/users/{username}", adminOnly, a.updateUser)
	a.handle("DELETE /admin/api/users/{username}", adminOnly, a.deleteUser)

	a.handle("GET /admin/api/accounts", adminOnly, a.listAccounts)
	a.handle("POST /admin/api/accounts", adminOnly, a.createAccount)
	a.handle("POST /admin/api/accounts/validate", adminOnly, a.validateAccount)
	a.handle("PATCH /admin/api/accounts/{id}", adminOnly, a.updateAccount)
	a.handle("DELETE /admin/api/accounts/{id}", adminOnly, a.deleteAccount)
	a.handle("POST /admin/api/accounts/{id}/verify", adminOnly, a.verifyAccount)
	a.handle("POST /admin/api/accounts/{id}/refresh", adminOnly, a.refreshAccount)

	a.handle("GET /admin/api/accounts/challenges", adminOnly, a.listChallenges)
	a.handle("POST /admin/api/accounts/{id}/challenge/retry", adminOnly, a.retryChallenge)

	a.handle("POST /admin/api/qr", adminOnly, a.createQR)
	a.handle("GET /admin/api/qr/image", adminOnly, a.qrImage)
	a.handle("POST /admin/api/qr/poll", adminOnly, a.pollQR)
	a.handle("DELETE /admin/api/qr", adminOnly, a.cancelQR)

	a.handle("GET /admin/api/tokens", adminOnly, a.listTokens)
	a.handle("POST /admin/api/tokens", adminOnly, a.createToken)
	a.handle("PATCH /admin/api/tokens/{id}", adminOnly, a.renameToken)
	a.handle("DELETE /admin/api/tokens/{id}", adminOnly, a.deleteToken)

	a.handle("GET /admin/api/settings", adminOnly, a.getSettings)
	a.handle("PATCH /admin/api/settings", adminOnly, a.updateSettings)
	a.handle("GET /admin/api/site-gateway", adminOnly, a.getSiteGateway)
	a.handle("PUT /admin/api/site-gateway", adminOnly, a.updateSiteGateway)
	a.handle("DELETE /admin/api/site-gateway", adminOnly, a.resetSiteGateway)
	a.handle("POST /admin/api/site-gateway/test", adminOnly, a.testSiteGatewayTarget)
	a.handle("GET /admin/api/backups", adminOnly, a.getBackupStatus)
	a.handle("POST /admin/api/backups", adminOnly, a.triggerBackup)

	a.handle("GET /admin/api/monitor", adminOnly, a.getMonitor)
	a.handle("PATCH /admin/api/monitor", adminOnly, a.updateMonitor)
	a.handle("GET /admin/api/monitor/status", adminOnly, a.monitorStatus)
	a.handle("POST /admin/api/monitor/check", adminOnly, a.checkNow)
	a.handle("GET /admin/api/monitor/events", adminOnly, a.monitorEvents)

	a.handle("GET /admin/api/webhook", adminOnly, a.getWebhook)
	a.handle("PATCH /admin/api/webhook", adminOnly, a.updateWebhook)
	a.handle("POST /admin/api/webhook/test", adminOnly, a.testWebhook)

	a.mux.HandleFunc("GET "+assetsRoot, serveAsset)
}

// PagePath reports whether path is the configured admin page.
func (a *Admin) PagePath(path string) bool {
	name := strings.Trim(path, "/")
	return store.ValidAdminPath(name) && name == a.Store.Settings().AdminPath
}

// internalError logs err and answers with a generic message.
func (a *Admin) internalError(w http.ResponseWriter, r *http.Request, err error) {
	a.Logger.Error("admin request failed", "method", r.Method, "path", r.URL.Path, "error", err)
	writeError(w, http.StatusInternalServerError, "服务器内部错误，请查看日志")
}

// storeError maps store errors to responses; it reports whether err was non-nil.
func (a *Admin) storeError(w http.ResponseWriter, r *http.Request, err error, notFound string) bool {
	switch {
	case err == nil:
		return false
	case errors.Is(err, store.ErrNotFound):
		writeError(w, http.StatusNotFound, notFound)
	case errors.Is(err, store.ErrStale):
		writeError(w, http.StatusConflict, "数据已被其他操作修改，请刷新后重试")
	default:
		a.internalError(w, r, err)
	}
	return true
}
