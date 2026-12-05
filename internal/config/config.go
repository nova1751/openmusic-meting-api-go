package config

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/nova1751/openmusic-meting-api-go/internal/music"
	"github.com/nova1751/openmusic-meting-api-go/internal/providerhttp"
)

type Config struct {
	Addr       string
	PublicBase *url.URL
	// Token is the API token from the environment; stored tokens may add more.
	Token            string
	RequireAssertion bool
	// AssertionFromEnv is true when OPENMUSIC_AUTH_ENABLED fixes RequireAssertion.
	AssertionFromEnv bool
	// Accounts come from the *_ACCOUNTS_FILE variables when there is no data directory.
	Accounts                  map[string][]music.Account
	QishuiSigner              string
	LoudnessURL               string
	RequestTimeout            time.Duration
	DJPageDelay               time.Duration
	SiteGatewayConfig         string
	SiteGatewayAddr           string
	SiteGatewaySecret         string
	SiteGatewayClientIPHeader string
	// DataDir holds the SQLite database, the credential key and backups.
	DataDir string
	// ImportNodeDir is a Node.js data directory loaded once into an empty database.
	ImportNodeDir  string
	CookieKeyFile  string
	CookieKeyValue string
	NativeAdmin    bool
	AdminUsername  string
	AdminPassword  string
	// AdminClientIPHeader names the header the reverse proxy sets to the
	// client address; empty means every visitor shares the proxy's address.
	AdminClientIPHeader string
}

// removed lists variables of the Node.js compatibility mode, which no longer exists.
var removed = map[string]string{
	"LEGACY_URL":             "the Node.js compatibility mode was removed; run the Go service on its own",
	"LEGACY_BRIDGE_KEY":      "the Node.js compatibility mode was removed; run the Go service on its own",
	"METING_NODE_DATA_DIR":   "set METING_DATA_DIR for the new database and METING_IMPORT_NODE_DIR to import the Node data once",
	"METING_NODE_TOKEN_NAME": "stored API tokens are imported with METING_IMPORT_NODE_DIR and all remain valid",
	"ADMIN_PATH":             "the admin path is now a setting in the admin (imported from the Node.js config.json); remove the variable and change it there",
}

func Load() (Config, error) {
	for name, hint := range removed {
		if os.Getenv(name) != "" {
			return Config{}, fmt.Errorf("%s is no longer supported: %s", name, hint)
		}
	}
	cfg := Config{
		Addr: os.Getenv("LISTEN_ADDR"), Token: strings.TrimSpace(os.Getenv("METING_API_TOKEN")),
		RequireAssertion: true, RequestTimeout: 45 * time.Second, DJPageDelay: 400 * time.Millisecond,
		SiteGatewayConfig: os.Getenv("METING_SITE_GATEWAY_CONFIG"),
		SiteGatewayAddr:   os.Getenv("METING_SITE_GATEWAY_ADDR"),
		SiteGatewaySecret: os.Getenv("MUSIC_ORIGIN_SECRET"),
		DataDir:           os.Getenv("METING_DATA_DIR"), ImportNodeDir: os.Getenv("METING_IMPORT_NODE_DIR"),
		CookieKeyFile:  os.Getenv("METING_COOKIE_KEY_FILE"),
		CookieKeyValue: os.Getenv("METING_COOKIE_ENCRYPTION_KEY"),
		QishuiSigner:   strings.TrimSpace(os.Getenv("QISHUI_SIGNER_URL")),
		LoudnessURL:    strings.TrimSpace(os.Getenv("LOUDNESS_SERVICE_URL")),
		AdminUsername:  os.Getenv("ADMIN_USERNAME"),
		AdminPassword:  os.Getenv("ADMIN_PASSWORD"),
	}
	if value := strings.TrimSpace(os.Getenv("ADMIN_CLIENT_IP_HEADER")); value != "" {
		if !providerhttp.ValidHeaderName(value) {
			return cfg, errors.New("ADMIN_CLIENT_IP_HEADER must be a header name such as X-Forwarded-For or X-Real-IP")
		}
		cfg.AdminClientIPHeader = http.CanonicalHeaderKey(value)
	}
	if value := strings.TrimSpace(os.Getenv("SITE_GATEWAY_CLIENT_IP_HEADER")); value != "" {
		if !providerhttp.ValidHeaderName(value) {
			return cfg, errors.New("SITE_GATEWAY_CLIENT_IP_HEADER must be a header name such as X-Forwarded-For or X-Real-IP")
		}
		cfg.SiteGatewayClientIPHeader = http.CanonicalHeaderKey(value)
	}
	if cfg.Addr == "" {
		port := os.Getenv("PORT")
		if port == "" {
			port = "3000"
		}
		cfg.Addr = net.JoinHostPort("127.0.0.1", port)
	}
	if cfg.QishuiSigner != "" {
		if err := validateServiceURL("QISHUI_SIGNER_URL", cfg.QishuiSigner); err != nil {
			return cfg, err
		}
	}
	if cfg.LoudnessURL != "" {
		if err := validateServiceURL("LOUDNESS_SERVICE_URL", cfg.LoudnessURL); err != nil {
			return cfg, err
		}
	}
	var err error
	if cfg.PublicBase, err = parseURL("PUBLIC_BASE_URL"); err != nil {
		return cfg, err
	}
	if cfg.Token != "" && (len(cfg.Token) < 32 || strings.ContainsAny(cfg.Token, " \r\n\t")) {
		return cfg, errors.New("METING_API_TOKEN needs at least 32 characters without whitespace")
	}
	if cfg.Token == "" && cfg.DataDir == "" {
		return cfg, errors.New("set METING_API_TOKEN, or METING_DATA_DIR to use tokens created in the admin")
	}
	if cfg.ImportNodeDir != "" && cfg.DataDir == "" {
		return cfg, errors.New("METING_IMPORT_NODE_DIR needs METING_DATA_DIR for the new database")
	}
	if value := os.Getenv("OPENMUSIC_AUTH_ENABLED"); value != "" {
		if cfg.RequireAssertion, err = strconv.ParseBool(value); err != nil {
			return cfg, errors.New("invalid OPENMUSIC_AUTH_ENABLED")
		}
		cfg.AssertionFromEnv = true
	}
	if value := os.Getenv("METING_NATIVE_ADMIN"); value != "" {
		if cfg.NativeAdmin, err = strconv.ParseBool(value); err != nil {
			return cfg, errors.New("invalid METING_NATIVE_ADMIN")
		}
	}
	if cfg.NativeAdmin && (cfg.DataDir == "" || cfg.PublicBase == nil || cfg.PublicBase.Scheme != "https") {
		return cfg, errors.New("the native admin needs METING_DATA_DIR and an HTTPS PUBLIC_BASE_URL")
	}
	if value := os.Getenv("REQUEST_TIMEOUT"); value != "" {
		cfg.RequestTimeout, err = time.ParseDuration(value)
		if err != nil || cfg.RequestTimeout < time.Second || cfg.RequestTimeout > 2*time.Minute {
			return cfg, errors.New("REQUEST_TIMEOUT must be a Go duration between 1s and 2m")
		}
	}
	if value := os.Getenv("NETEASE_DJ_PAGE_DELAY_MS"); value != "" {
		ms, err := strconv.Atoi(value)
		if err != nil || ms < 0 || ms > 10_000 {
			return cfg, errors.New("NETEASE_DJ_PAGE_DELAY_MS must be an integer between 0 and 10000")
		}
		cfg.DJPageDelay = time.Duration(ms) * time.Millisecond
	}
	cfg.Accounts = make(map[string][]music.Account)
	for _, platform := range []string{"netease", "tencent", "kugou", "qishui"} {
		name := strings.ToUpper(platform) + "_ACCOUNTS_FILE"
		path := os.Getenv(name)
		if path != "" && cfg.DataDir != "" {
			return cfg, fmt.Errorf("%s cannot be combined with METING_DATA_DIR; add the accounts in the admin instead", name)
		}
		if cfg.Accounts[platform], err = accounts(path, name); err != nil {
			return cfg, err
		}
	}
	return cfg, nil
}

func parseURL(variable string) (*url.URL, error) {
	raw := strings.TrimSpace(os.Getenv(variable))
	if raw == "" {
		return nil, nil
	}
	u, err := ParseBaseURL(raw)
	if err != nil {
		return nil, fmt.Errorf("invalid %s", variable)
	}
	return u, nil
}

// ParseBaseURL parses an absolute HTTP(S) base URL into the form browsers
// send as Origin: a lowercase host without the scheme's default port and no
// trailing slash, so equivalent spellings compare equal.
func ParseBaseURL(raw string) (*url.URL, error) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.ForceQuery ||
		u.Fragment != "" || (u.Scheme != "https" && u.Scheme != "http") {
		return nil, errors.New("not an absolute HTTP(S) URL without credentials, query or fragment")
	}
	u.Path = strings.TrimRight(u.Path, "/")
	u.RawPath = strings.TrimRight(u.RawPath, "/")
	host, port := strings.ToLower(u.Hostname()), u.Port()
	if u.Scheme == "https" && port == "443" || u.Scheme == "http" && port == "80" {
		port = ""
	}
	if port != "" || strings.Contains(host, ":") {
		host = strings.TrimSuffix(net.JoinHostPort(host, port), ":")
	}
	u.Host = host
	return u, nil
}

func accounts(path, name string) ([]music.Account, error) {
	if path == "" {
		return nil, nil
	}
	file, err := os.Open(path)
	if err != nil {
		return nil, fmt.Errorf("open %s: %w", name, err)
	}
	defer file.Close()
	const limit = 1 << 20
	data, err := io.ReadAll(io.LimitReader(file, limit+1))
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", name, err)
	}
	if len(data) > limit {
		return nil, fmt.Errorf("%s exceeds 1 MiB", name)
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	var result []music.Account
	if decoder.Decode(&result) != nil || decoder.Decode(new(any)) != io.EOF || result == nil {
		return nil, fmt.Errorf("%s must be a JSON array of accounts", name)
	}
	seen := make(map[string]bool)
	priority := false
	for i, account := range result {
		cookie := strings.TrimSpace(account.Cookie)
		if cookie == "" || strings.ContainsAny(cookie, "\r\n") || seen[cookie] {
			return nil, fmt.Errorf("invalid or duplicate Cookie in %s entry %d", name, i+1)
		}
		switch account.Membership {
		case music.Free, music.VIP, music.SVIP:
		default:
			return nil, fmt.Errorf("invalid membership in %s entry %d", name, i+1)
		}
		if account.FMPriority && priority {
			return nil, fmt.Errorf("%s permits one FM priority account", name)
		}
		priority = priority || account.FMPriority
		seen[cookie] = true
		result[i].Cookie = cookie
	}
	return result, nil
}

func validateServiceURL(name, raw string) error {
	u, err := url.Parse(raw)
	if err != nil || u.Hostname() == "" || u.User != nil || u.Fragment != "" || (u.Scheme != "http" && u.Scheme != "https") {
		return fmt.Errorf("invalid %s: must be an HTTP or HTTPS URL without credentials or fragment", name)
	}
	return nil
}
