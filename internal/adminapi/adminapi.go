// Package adminapi defines the JSON contract between the native admin API and
// its web UI. The TypeScript types in web/admin/src/lib/api-types.ts are
// generated from this file; run `go generate ./internal/adminapi` after a change.
//
// Timestamps are Unix milliseconds. Successful requests return the resource
// itself; failures return Error with a 4xx or 5xx status.
package adminapi

//go:generate go tool tygo generate --config tygo.yaml

// ErrorResponse is the body of every non-2xx response.
type ErrorResponse struct {
	Error string `json:"error"`
}

type Role string

const (
	RoleAdmin Role = "admin"
	RoleUser  Role = "user"
)

type Platform string

const (
	PlatformNetease Platform = "netease"
	PlatformTencent Platform = "tencent"
	PlatformKugou   Platform = "kugou"
	PlatformQishui  Platform = "qishui"
)

type Membership string

const (
	MembershipFree Membership = "free"
	MembershipVIP  Membership = "vip"
	MembershipSVIP Membership = "svip"
)

// Session

type LoginRequest struct {
	Username string `json:"username"`
	Password string `json:"password"`
	Code     string `json:"code,omitempty"`
}

type Session struct {
	Username string `json:"username"`
	Role     Role   `json:"role"`
	CSRF     string `json:"csrf"`
}

// LoginResponse carries either a session or a request for a TOTP code.
type LoginResponse struct {
	Require2FA bool     `json:"require2FA"`
	Session    *Session `json:"session" tstype:"Session | null,required"`
}

// Profile

type ChangeUsernameRequest struct {
	NewUsername     string `json:"newUsername"`
	CurrentPassword string `json:"currentPassword"`
	Code            string `json:"code,omitempty"`
}

type ChangePasswordRequest struct {
	CurrentPassword string `json:"currentPassword"`
	NewPassword     string `json:"newPassword"`
	Code            string `json:"code,omitempty"`
}

type TwoFactorStatus struct {
	Enabled bool `json:"enabled"`
}

type TwoFactorSetup struct {
	Secret string `json:"secret"`
}

type EnableTwoFactorRequest struct {
	Password string `json:"password"`
	Code     string `json:"code"`
}

type DisableTwoFactorRequest struct {
	Password string `json:"password"`
	Code     string `json:"code"`
}

// Users

type User struct {
	Username         string `json:"username"`
	Role             Role   `json:"role"`
	TwoFactorEnabled bool   `json:"twoFactorEnabled"`
	CreatedAt        int64  `json:"createdAt"`
	CreatedBy        string `json:"createdBy"`
	LastLoginAt      *int64 `json:"lastLoginAt" tstype:"number | null,required"`
}

type CreateUserRequest struct {
	Username string `json:"username"`
	Password string `json:"password"`
	Role     Role   `json:"role"`
}

type UpdateUserRequest struct {
	Username *string `json:"username,omitempty"`
	Role     *Role   `json:"role,omitempty"`
	Password *string `json:"password,omitempty"`
}

// Music accounts

type Account struct {
	ID       string   `json:"id"`
	Platform Platform `json:"platform"`
	Nickname string   `json:"nickname"`
	Note     string   `json:"note"`
	Active   bool     `json:"active"`
	// Valid is null until the account has been checked upstream.
	Valid           *bool      `json:"valid" tstype:"boolean | null,required"`
	ValidationError string     `json:"validationError,omitempty"`
	ValidatedAt     *int64     `json:"validatedAt" tstype:"number | null,required"`
	Membership      Membership `json:"membership"`
	FMPriority      bool       `json:"fmPriority"`
	Source          string     `json:"source" tstype:"'admin' | 'contribution'"`
	Contributor     string     `json:"contributor,omitempty"`
	CreatedAt       int64      `json:"createdAt"`
	UpdatedAt       int64      `json:"updatedAt"`
}

type CreateAccountRequest struct {
	Platform       Platform `json:"platform"`
	Cookie         string   `json:"cookie"`
	Note           string   `json:"note,omitempty"`
	SkipValidation bool     `json:"skipValidation,omitempty"`
}

// UpdateAccountRequest changes only the fields that are present.
type UpdateAccountRequest struct {
	Note           *string `json:"note,omitempty"`
	Active         *bool   `json:"active,omitempty"`
	Cookie         *string `json:"cookie,omitempty"`
	FMPriority     *bool   `json:"fmPriority,omitempty"`
	SkipValidation bool    `json:"skipValidation,omitempty"`
}

type ValidateAccountRequest struct {
	Platform Platform `json:"platform"`
	Cookie   string   `json:"cookie"`
}

type AccountProfile struct {
	UserID     string     `json:"userId"`
	Nickname   string     `json:"nickname"`
	Membership Membership `json:"membership"`
}

type ValidateAccountResponse struct {
	Valid   bool            `json:"valid"`
	Profile *AccountProfile `json:"profile" tstype:"AccountProfile | null,required"`
}

// TencentChallenge is a QQ Music account waiting for verification or fresh login.
type TencentChallenge struct {
	AccountID string `json:"accountId"`
	Nickname  string `json:"nickname"`
	Note      string `json:"note"`
	SongMID   string `json:"songmid"`
	URL       string `json:"url"`
	ExpiresAt int64  `json:"expiresAt"`
}

type RetryPlayResponse struct {
	Passed bool `json:"passed"`
}

// QR login

type CreateQRRequest struct {
	Platform Platform `json:"platform"`
}

type QRStatus string

const (
	QRStatusWaiting   QRStatus = "waiting"
	QRStatusScanned   QRStatus = "scanned"
	QRStatusConfirmed QRStatus = "confirmed"
	QRStatusExpired   QRStatus = "expired"
	QRStatusError     QRStatus = "error"
)

type QRPollResponse struct {
	Status QRStatus `json:"status"`
}

// API tokens

type Token struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	CreatedAt  int64  `json:"createdAt"`
	CreatedBy  string `json:"createdBy"`
	LastUsedAt *int64 `json:"lastUsedAt" tstype:"number | null,required"`
	UsageCount int64  `json:"usageCount"`
}

type CreateTokenRequest struct {
	Name string `json:"name"`
}

// CreateTokenResponse is the only response that contains the secret.
type CreateTokenResponse struct {
	Token  Token  `json:"token"`
	Secret string `json:"secret"`
}

type UpdateTokenRequest struct {
	Name string `json:"name"`
}

// Settings

type Settings struct {
	// AdminPath is the page path without slashes; the API stays under /admin/api.
	AdminPath          string `json:"adminPath"`
	OpenMusicAuth      bool   `json:"openmusicAuth"`
	BackupEnabled      bool   `json:"backupEnabled"`
	QishuiSignerURL    string `json:"qishuiSignerUrl"`
	LoudnessServiceURL string `json:"loudnessServiceUrl"`
	// EnvOverrides lists the settings fixed by environment variables.
	EnvOverrides []string `json:"envOverrides"`
}

type UpdateSettingsRequest struct {
	AdminPath          *string `json:"adminPath,omitempty"`
	OpenMusicAuth      *bool   `json:"openmusicAuth,omitempty"`
	BackupEnabled      *bool   `json:"backupEnabled,omitempty"`
	QishuiSignerURL    *string `json:"qishuiSignerUrl,omitempty"`
	LoudnessServiceURL *string `json:"loudnessServiceUrl,omitempty"`
}

// Monitoring

type Monitor struct {
	Enabled bool `json:"enabled"`
	// Interval is in minutes, from 5 to 1440.
	Interval int `json:"interval"`
}

type UpdateMonitorRequest struct {
	Enabled  *bool `json:"enabled,omitempty"`
	Interval *int  `json:"interval,omitempty"`
}

type MonitorStatus struct {
	Checking    bool   `json:"checking"`
	LastCheckAt *int64 `json:"lastCheckAt" tstype:"number | null,required"`
	CheckCount  int    `json:"checkCount"`
	ErrorCount  int    `json:"errorCount"`
}

type MonitorEvent struct {
	ID           int64    `json:"id"`
	At           int64    `json:"at"`
	Type         string   `json:"type" tstype:"'cookie_refreshed' | 'cookie_invalid' | 'vip_lost' | 'webhook_sent' | 'check_complete'"`
	AccountID    string   `json:"accountId,omitempty"`
	Platform     Platform `json:"platform,omitempty"`
	Note         string   `json:"note,omitempty"`
	Success      *bool    `json:"success,omitempty"`
	TotalChecked *int     `json:"totalChecked,omitempty"`
	Errors       *int     `json:"errors,omitempty"`
}

type Webhook struct {
	Enabled      bool              `json:"enabled"`
	URL          string            `json:"url"`
	ContentType  string            `json:"contentType"`
	Headers      map[string]string `json:"headers"`
	BodyTemplate string            `json:"bodyTemplate"`
}

type UpdateWebhookRequest struct {
	Enabled      *bool              `json:"enabled,omitempty"`
	URL          *string            `json:"url,omitempty"`
	ContentType  *string            `json:"contentType,omitempty"`
	Headers      *map[string]string `json:"headers,omitempty"`
	BodyTemplate *string            `json:"bodyTemplate,omitempty"`
}

// Backups

type BackupStatus struct {
	Count    int    `json:"count"`
	MaxKept  int    `json:"maxKept"`
	LatestAt *int64 `json:"latestAt" tstype:"number | null,required"`
	KeyInDir bool   `json:"keyInDir"`
}

// Site gateway

type SiteGatewayCollection struct {
	Server  string `json:"server" tstype:"Platform"`
	Type    string `json:"type" tstype:"'playlist' | 'album' | 'song'"`
	ID      string `json:"id"`
	Quality string `json:"quality,omitempty"`
}

type SiteGatewayRateLimit struct {
	RequestsPerMinute int  `json:"requestsPerMinute"`
	Burst             int  `json:"burst"`
	Disabled          bool `json:"disabled"`
}

type SiteGatewayFM struct {
	Enabled        bool     `json:"enabled"`
	Servers        []string `json:"servers" tstype:"Platform[]"`
	RefreshMinutes int      `json:"refreshMinutes"`
	Quality        string   `json:"quality"`
}

type SiteGatewayConfig struct {
	PublicBase      string                  `json:"publicBase"`
	Origins         []string                `json:"origins"`
	Collections     []SiteGatewayCollection `json:"collections"`
	DefaultQuality  string                  `json:"defaultQuality"`
	MaxQuality      string                  `json:"maxQuality"`
	AllowJSONLyrics bool                    `json:"allowJSONLyrics"`
	ClientIPHeader  string                  `json:"clientIPHeader"`
	RateLimit       SiteGatewayRateLimit    `json:"rateLimit"`
	FM              SiteGatewayFM           `json:"fm"`
}

type SiteGatewayState struct {
	Listening             bool               `json:"listening"`
	ListenAddr            string             `json:"listenAddr"`
	RequireSecret         bool               `json:"requireSecret"`
	Source                string             `json:"source" tstype:"'database' | 'file' | 'none'"`
	FileConfigured        bool               `json:"fileConfigured"`
	PublicBase            string             `json:"publicBase"`
	ClientIPHeaderFromEnv bool               `json:"clientIPHeaderFromEnv"`
	DefaultClientIPHeader string             `json:"defaultClientIPHeader"`
	Config                *SiteGatewayConfig `json:"config" tstype:"SiteGatewayConfig | null,required"`
}

type UpdateSiteGatewayRequest struct {
	Origins         []string                `json:"origins"`
	Collections     []SiteGatewayCollection `json:"collections"`
	DefaultQuality  string                  `json:"defaultQuality"`
	MaxQuality      string                  `json:"maxQuality"`
	AllowJSONLyrics bool                    `json:"allowJSONLyrics"`
	ClientIPHeader  string                  `json:"clientIPHeader"`
	RateLimit       SiteGatewayRateLimit    `json:"rateLimit"`
	FM              SiteGatewayFM           `json:"fm"`
}

type TestSiteGatewayTargetRequest struct {
	Server string `json:"server" tstype:"Platform"`
	Type   string `json:"type" tstype:"'playlist' | 'album' | 'song' | 'fm'"`
	ID     string `json:"id,omitempty"`
}

type TestSiteGatewayTargetResponse struct {
	OK          bool   `json:"ok"`
	TrackCount  int    `json:"trackCount"`
	SampleTitle string `json:"sampleTitle,omitempty"`
	LatencyMs   int64  `json:"latencyMs"`
	Error       string `json:"error,omitempty"`
}

// Overview aggregates the admin dashboard bootstrap payload into one round-trip.
type OverviewResponse struct {
	Accounts      []Account          `json:"accounts"`
	Challenges    []TencentChallenge `json:"challenges"`
	Monitor       Monitor            `json:"monitor"`
	MonitorStatus MonitorStatus      `json:"monitorStatus"`
	MonitorEvents []MonitorEvent     `json:"monitorEvents"`
	Tokens        []Token            `json:"tokens"`
	Users         []User             `json:"users"`
	TwoFactor     TwoFactorStatus    `json:"twoFactor"`
	SiteGateway   SiteGatewayState   `json:"siteGateway"`
}
