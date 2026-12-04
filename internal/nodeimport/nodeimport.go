// Package nodeimport reads a data directory of the original Node.js service
// into a store.Snapshot. It never writes to that directory.
package nodeimport

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/nova1751/openmusic-meting-api-go/internal/music"
	"github.com/nova1751/openmusic-meting-api-go/internal/store"
)

// Options locate the directory and the key that sealed its cookies.
type Options struct {
	Dir string
	// Key overrides the key file inside Dir when the Node service received
	// its key from the environment or a separate file.
	Key []byte
}

// Read parses the directory. Warnings describe records that were skipped or
// need attention but do not stop the import.
func Read(opts Options) (store.Snapshot, []string, error) {
	r := reader{dir: opts.Dir, key: opts.Key}
	info, err := os.Stat(opts.Dir)
	if err != nil {
		return store.Snapshot{}, nil, err
	}
	if !info.IsDir() {
		return store.Snapshot{}, nil, fmt.Errorf("%s is not a directory", opts.Dir)
	}
	snap := store.Snapshot{Source: opts.Dir}
	steps := []func(*store.Snapshot) error{r.settings, r.users, r.accounts, r.tokens, r.monitorEvents}
	for _, step := range steps {
		if err := step(&snap); err != nil {
			return store.Snapshot{}, nil, err
		}
	}
	return snap, r.warnings, nil
}

type reader struct {
	dir      string
	key      []byte
	fm       map[string]string
	warnings []string
}

func (r *reader) warn(format string, args ...any) {
	r.warnings = append(r.warnings, fmt.Sprintf(format, args...))
}

// load decodes a JSON file; a missing file leaves out untouched.
func (r *reader) load(name string, out any) error {
	f, err := os.Open(filepath.Join(r.dir, name))
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	defer f.Close()
	const limit = 32 << 20
	data, err := io.ReadAll(io.LimitReader(f, limit+1))
	if err != nil {
		return err
	}
	if len(data) > limit {
		return fmt.Errorf("%s exceeds 32 MiB", name)
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.UseNumber()
	if err := decoder.Decode(out); err != nil {
		return fmt.Errorf("%s: %w", name, err)
	}
	return nil
}

func (r *reader) settings(snap *store.Snapshot) error {
	var c struct {
		AdminPath           string            `json:"adminPath"`
		LoudnessServiceURL  string            `json:"loudnessServiceUrl"`
		OpenMusicAuth       *bool             `json:"openmusicAuthEnabled"`
		BackupEnabled       *bool             `json:"backupEnabled"`
		QishuiSignerURL     string            `json:"qishuiSignerUrl"`
		FMPriority          map[string]string `json:"fmPriorityCookieIds"`
		MonitorEnabled      bool              `json:"monitorEnabled"`
		MonitorInterval     int               `json:"monitorInterval"`
		WebhookURL          string            `json:"webhookUrl"`
		WebhookEnabled      bool              `json:"webhookEnabled"`
		WebhookContentType  string            `json:"webhookContentType"`
		WebhookHeaders      map[string]string `json:"webhookHeaders"`
		WebhookBodyTemplate string            `json:"webhookBodyTemplate"`
	}
	if err := r.load("config.json", &c); err != nil {
		return err
	}
	s := store.DefaultSettings()
	if path := strings.Trim(c.AdminPath, "/"); path != "" {
		if store.ValidAdminPath(path) {
			s.AdminPath = path
		} else {
			r.warn("admin path %q is not allowed; using /admin", c.AdminPath)
		}
	}
	if c.OpenMusicAuth != nil {
		s.OpenMusicAuth = *c.OpenMusicAuth
	}
	if c.BackupEnabled != nil {
		s.BackupEnabled = *c.BackupEnabled
	}
	s.LoudnessServiceURL = strings.TrimSpace(c.LoudnessServiceURL)
	s.QishuiSignerURL = strings.TrimSpace(c.QishuiSignerURL)
	s.MonitorEnabled = c.MonitorEnabled
	if c.MonitorInterval >= 5 && c.MonitorInterval <= 1440 {
		s.MonitorInterval = c.MonitorInterval
	}
	s.WebhookEnabled, s.WebhookURL, s.WebhookBodyTemplate = c.WebhookEnabled, strings.TrimSpace(c.WebhookURL), c.WebhookBodyTemplate
	if c.WebhookContentType != "" {
		s.WebhookContentType = c.WebhookContentType
	}
	if c.WebhookHeaders != nil {
		s.WebhookHeaders = c.WebhookHeaders
	}
	if c.WebhookBodyTemplate != "" && !json.Valid([]byte(c.WebhookBodyTemplate)) {
		r.warn("webhook body template is not JSON; it was dropped")
		s.WebhookBodyTemplate = ""
	}
	snap.Settings = s
	r.fm = c.FMPriority
	return nil
}

func (r *reader) users(snap *store.Snapshot) error {
	var users map[string]struct {
		Password         string          `json:"password"`
		Role             string          `json:"role"`
		AuthKey          string          `json:"goAuthKey"`
		CreatedAt        json.RawMessage `json:"createdAt"`
		CreatedBy        string          `json:"createdBy"`
		LastLogin        json.RawMessage `json:"lastLogin"`
		TwoFactorEnabled bool            `json:"twoFactorEnabled"`
		TwoFactorSecret  string          `json:"twoFactorSecret"`
	}
	if err := r.load("users.json", &users); err != nil {
		return err
	}
	// Passwords changed in an earlier Go release live in a separate file.
	var goPasswords map[string]struct {
		Salt       string `json:"salt"`
		Hash       string `json:"hash"`
		Iterations int    `json:"iterations"`
	}
	if err := r.load("go-admin-auth.json", &goPasswords); err != nil {
		return err
	}
	for _, name := range sortedKeys(users) {
		u := users[name]
		if u.Role != "admin" && u.Role != "user" {
			r.warn("user %q has unknown role %q and was skipped", name, u.Role)
			continue
		}
		authKey := u.AuthKey
		if authKey == "" {
			authKey = name
		}
		var hash string
		switch record, ok := goPasswords[authKey]; {
		case ok:
			hash = fmt.Sprintf("$pbkdf2-sha256$i=%d$%s$%s", record.Iterations, record.Salt, record.Hash)
		case strings.HasPrefix(u.Password, "scrypt:v1:"), strings.HasPrefix(u.Password, "scrypt$"):
			hash = u.Password
		case u.Password != "":
			hash = "$java-hashcode$" + u.Password
			r.warn("user %q has a weak legacy password hash; it is upgraded at the next login", name)
		default:
			r.warn("user %q has no password and was skipped", name)
			continue
		}
		user := store.User{Username: name, Role: u.Role, PasswordHash: hash, CreatedBy: u.CreatedBy,
			CreatedAt: millis(u.CreatedAt), LastLoginAt: optionalMillis(u.LastLogin)}
		if u.TwoFactorEnabled && u.TwoFactorSecret != "" {
			user.TOTPSecret = u.TwoFactorSecret
		}
		snap.Users = append(snap.Users, user)
	}
	return nil
}

func (r *reader) accounts(snap *store.Snapshot) error {
	var accounts map[string]struct {
		Platform          string          `json:"platform"`
		Cookie            string          `json:"cookie"`
		IsActive          bool            `json:"isActive"`
		IsValid           *bool           `json:"isValid"`
		ValidatedAt       json.RawMessage `json:"validatedAt"`
		ValidationError   *string         `json:"validationError"`
		Note              string          `json:"note"`
		Source            string          `json:"source"`
		ContributionKey   string          `json:"contributionKey"`
		ProviderName      string          `json:"providerName"`
		ContributionToken string          `json:"contributionToken"`
		CreatedAt         json.RawMessage `json:"createdAt"`
		CreatedBy         string          `json:"createdBy"`
		UpdatedAt         json.RawMessage `json:"updatedAt"`
		UserInfo          *struct {
			UserID      json.RawMessage `json:"userId"`
			Nickname    string          `json:"nickname"`
			IsVIP       bool            `json:"isVip"`
			IsSVIP      bool            `json:"isSvip"`
			CanPlayVIP  bool            `json:"canPlayVip"`
			CanPlaySVIP bool            `json:"canPlaySvip"`
			SVIPType    json.Number     `json:"svipType"`
		} `json:"userInfo"`
	}
	if err := r.load("cookies.json", &accounts); err != nil {
		return err
	}
	seenKeys := map[string]bool{}
	for _, id := range sortedKeys(accounts) {
		a := accounts[id]
		if !music.KnownPlatform(a.Platform) {
			r.warn("account %s has unknown platform %q and was skipped", id, a.Platform)
			continue
		}
		cookie, err := r.open(id, a.Platform, a.Cookie)
		if err != nil {
			return fmt.Errorf("account %s: %w", id, err)
		}
		cookie = strings.TrimSpace(cookie)
		if cookie == "" || strings.ContainsAny(cookie, "\r\n") {
			r.warn("account %s has an empty or malformed cookie and was skipped", id)
			continue
		}
		created := millis(a.CreatedAt)
		updated := optionalMillis(a.UpdatedAt)
		if updated == nil {
			updated = &created
		}
		item := store.ImportedAccount{Cookie: cookie, Account: store.Account{
			ID: id, Platform: a.Platform, Note: a.Note, Active: a.IsActive, Valid: a.IsValid,
			ValidatedAt: optionalMillis(a.ValidatedAt), Membership: music.Free, Source: "admin",
			CreatedBy: a.CreatedBy, CreatedAt: created, UpdatedAt: *updated,
		}}
		if a.ValidationError != nil {
			item.ValidationError = *a.ValidationError
		}
		if info := a.UserInfo; info != nil {
			item.UpstreamUserID, item.Nickname = jsonScalar(info.UserID), info.Nickname
			svipType, _ := strconv.Atoi(string(info.SVIPType))
			switch {
			case info.IsSVIP || info.CanPlaySVIP || svipType > 0:
				item.Membership = music.SVIP
			case info.IsVIP || info.CanPlayVIP:
				item.Membership = music.VIP
			}
		}
		if a.Source == "contribution" || a.ContributionKey != "" || strings.HasPrefix(a.Note, "contribution:") {
			item.Source, item.Contributor = "contribution", a.ProviderName
			if item.Contributor == "" {
				item.Contributor = a.CreatedBy
			}
			key := a.ContributionKey
			if key == "" {
				key = strings.TrimPrefix(a.Note, "contribution:")
			}
			if key != "" && !seenKeys[key] {
				item.ContributionKey = key
				seenKeys[key] = true
			}
			if a.ContributionToken != "" {
				item.RevokeTokenHash = store.HashToken(a.ContributionToken)
			}
		}
		item.FMPriority = r.fm[a.Platform] == id && a.IsActive && (a.IsValid == nil || *a.IsValid)
		snap.Accounts = append(snap.Accounts, item)
	}
	snap.Accounts = r.dedupeAccounts(snap.Accounts)
	return nil
}

// dedupeAccounts keeps one account per upstream user, as the database
// requires, in the same order as migration 0002: a usable account (active and
// not known to be invalid), then the operator's, then a verified one, then the
// most recently updated. A dropped duplicate's FM priority moves to the kept
// account when that account is eligible.
func (r *reader) dedupeAccounts(accounts []store.ImportedAccount) []store.ImportedAccount {
	usable := func(a store.ImportedAccount) bool { return a.Active && (a.Valid == nil || *a.Valid) }
	better := func(a, b store.ImportedAccount) bool {
		switch {
		case usable(a) != usable(b):
			return usable(a)
		case (a.Source == "admin") != (b.Source == "admin"):
			return a.Source == "admin"
		case isValid(a.Valid) != isValid(b.Valid):
			return isValid(a.Valid)
		case a.UpdatedAt != b.UpdatedAt:
			return a.UpdatedAt > b.UpdatedAt
		default:
			return a.ID < b.ID
		}
	}
	kept := map[string]int{}
	out := make([]store.ImportedAccount, 0, len(accounts))
	for _, a := range accounts {
		if a.UpstreamUserID == "" {
			out = append(out, a)
			continue
		}
		key := a.Platform + "\x00" + a.UpstreamUserID
		i, seen := kept[key]
		if !seen {
			kept[key] = len(out)
			out = append(out, a)
			continue
		}
		winner, loser := out[i], a
		if better(a, out[i]) {
			winner, loser = a, out[i]
		}
		if loser.FMPriority && winner.Active && (winner.Valid == nil || *winner.Valid) {
			winner.FMPriority = true
		}
		out[i] = winner
		r.warn("account %s duplicates account %s (%s user %s) and was skipped", loser.ID, winner.ID, a.Platform, a.UpstreamUserID)
	}
	return out
}

func isValid(v *bool) bool { return v != nil && *v }

func (r *reader) open(id, platform, value string) (string, error) {
	if !strings.HasPrefix(value, "enc:v1:") {
		return value, nil
	}
	if r.key == nil {
		key, err := store.ReadKeyFile(filepath.Join(r.dir, "cookie-encryption.key"))
		if err != nil {
			return "", fmt.Errorf("encrypted cookies need the original key: %w", err)
		}
		r.key = key
	}
	return store.OpenCredential(r.key, id, platform, value)
}

func (r *reader) tokens(snap *store.Snapshot) error {
	var tokens map[string]struct {
		Name       string          `json:"name"`
		Token      string          `json:"token"`
		CreatedAt  json.RawMessage `json:"createdAt"`
		CreatedBy  string          `json:"createdBy"`
		LastUsedAt json.RawMessage `json:"lastUsedAt"`
		UsageCount int64           `json:"usageCount"`
	}
	if err := r.load("api_tokens.json", &tokens); err != nil {
		return err
	}
	seen := map[string]bool{}
	for _, id := range sortedKeys(tokens) {
		t := tokens[id]
		if t.Token == "" || seen[t.Token] {
			r.warn("token %s is empty or duplicated and was skipped", id)
			continue
		}
		seen[t.Token] = true
		name := strings.TrimSpace(t.Name)
		if name == "" {
			name = id
		}
		snap.Tokens = append(snap.Tokens, store.ImportedToken{Hash: store.HashToken(t.Token), Token: store.Token{
			ID: id, Name: name, CreatedBy: t.CreatedBy, CreatedAt: millis(t.CreatedAt),
			LastUsedAt: optionalMillis(t.LastUsedAt), UsageCount: t.UsageCount,
		}})
	}
	return nil
}

func (r *reader) monitorEvents(snap *store.Snapshot) error {
	var events []struct {
		Timestamp    json.RawMessage `json:"timestamp"`
		Type         string          `json:"type"`
		CookieID     string          `json:"cookieId"`
		Platform     string          `json:"platform"`
		Note         string          `json:"note"`
		Success      *bool           `json:"success"`
		TotalChecked *int            `json:"totalChecked"`
		Errors       *int            `json:"errors"`
	}
	if err := r.load("monitor_logs.json", &events); err != nil {
		return err
	}
	for _, e := range events[max(0, len(events)-store.MonitorEventLimit):] {
		if e.Type == "" {
			continue
		}
		snap.MonitorEvents = append(snap.MonitorEvents, store.MonitorEvent{At: millis(e.Timestamp), Type: e.Type,
			AccountID: e.CookieID, Platform: e.Platform, Note: e.Note, Success: e.Success, TotalChecked: e.TotalChecked, Errors: e.Errors})
	}
	return nil
}

// millis reads a Node timestamp: epoch milliseconds or an ISO 8601 string.
func millis(raw json.RawMessage) int64 {
	if value := optionalMillis(raw); value != nil {
		return *value
	}
	return time.Now().UnixMilli()
}

func optionalMillis(raw json.RawMessage) *int64 {
	var number json.Number
	if json.Unmarshal(raw, &number) == nil {
		if value, err := number.Int64(); err == nil && value > 0 {
			return &value
		}
		if value, err := number.Float64(); err == nil && value > 0 {
			ms := int64(value)
			return &ms
		}
	}
	var text string
	if json.Unmarshal(raw, &text) == nil {
		if t, err := time.Parse(time.RFC3339Nano, text); err == nil {
			ms := t.UnixMilli()
			return &ms
		}
	}
	return nil
}

// jsonScalar renders a JSON string or number without quotes.
func jsonScalar(raw json.RawMessage) string {
	var text string
	if json.Unmarshal(raw, &text) == nil {
		return text
	}
	var number json.Number
	if json.Unmarshal(raw, &number) == nil {
		return number.String()
	}
	return ""
}

func sortedKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for key := range m {
		keys = append(keys, key)
	}
	slices.Sort(keys)
	return keys
}

// KeyFromEnvironment resolves the Node key the same way the Node service did:
// an inline value wins over a key file. Both empty means "use the file in the directory".
func KeyFromEnvironment(value, file string) ([]byte, error) {
	switch {
	case value != "":
		return store.ParseKey(value)
	case file != "":
		return store.ReadKeyFile(file)
	default:
		return nil, nil
	}
}
