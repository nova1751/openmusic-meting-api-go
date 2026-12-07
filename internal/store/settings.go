package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"maps"
)

// Settings are operator-editable options. They are cached in memory because
// several are read on every API request.
type Settings struct {
	AdminPath          string
	OpenMusicAuth      bool
	BackupEnabled      bool
	QishuiSignerURL    string
	LoudnessServiceURL string

	MonitorEnabled  bool
	MonitorInterval int

	WebhookEnabled      bool
	WebhookURL          string
	WebhookContentType  string
	WebhookHeaders      map[string]string
	WebhookBodyTemplate string
}

const (
	settingsColumns = `admin_path, openmusic_auth, backup_enabled, qishui_signer_url, loudness_service_url,
	monitor_enabled, monitor_interval, webhook_enabled, webhook_url, webhook_content_type, webhook_headers, webhook_body_template`
	webhookURLAAD     = "store:webhook_url:v1"
	webhookHeadersAAD = "store:webhook_headers:v1"
	sealedHeadersKey  = "__sealed"
)

func scanSettings(row scanner, key []byte) (Settings, error) {
	var v Settings
	var headers string
	err := row.Scan(&v.AdminPath, &v.OpenMusicAuth, &v.BackupEnabled, &v.QishuiSignerURL, &v.LoudnessServiceURL,
		&v.MonitorEnabled, &v.MonitorInterval, &v.WebhookEnabled, &v.WebhookURL, &v.WebhookContentType, &headers, &v.WebhookBodyTemplate)
	if err != nil {
		return v, err
	}
	if v.WebhookURL != "" {
		v.WebhookURL, err = OpenSecret(key, webhookURLAAD, v.WebhookURL)
		if err != nil {
			return v, err
		}
	}
	var rawHeaders map[string]string
	if err = json.Unmarshal([]byte(headers), &rawHeaders); err != nil {
		return v, err
	}
	if len(rawHeaders) == 1 {
		if sealed, ok := rawHeaders[sealedHeadersKey]; ok && len(sealed) > len(sealedPrefix) && sealed[:len(sealedPrefix)] == sealedPrefix {
			plain, err := OpenSecret(key, webhookHeadersAAD, sealed)
			if err != nil {
				return v, err
			}
			rawHeaders = nil
			if err = json.Unmarshal([]byte(plain), &rawHeaders); err != nil {
				return v, err
			}
		}
	}
	if rawHeaders == nil {
		rawHeaders = map[string]string{}
	}
	v.WebhookHeaders = rawHeaders
	return v, nil
}

func (s *Store) reloadSettings(ctx context.Context) error {
	s.settingsMu.Lock()
	defer s.settingsMu.Unlock()
	v, err := scanSettings(s.db.QueryRowContext(ctx, "SELECT "+settingsColumns+" FROM settings WHERE id = 1"), s.key)
	if err != nil {
		return err
	}
	s.settings.Store(&v)
	return nil
}

// Settings returns a copy of the current settings.
func (s *Store) Settings() Settings {
	v := *s.settings.Load()
	v.WebhookHeaders = maps.Clone(v.WebhookHeaders)
	return v
}

// UpdateSettings applies change and stores the result. The database CHECK
// constraints reject out-of-range values.
func (s *Store) UpdateSettings(ctx context.Context, change func(*Settings) error) (Settings, error) {
	s.settingsMu.Lock()
	defer s.settingsMu.Unlock()
	var updated Settings
	err := s.tx(ctx, func(tx *sql.Tx) error {
		var err error
		updated, err = scanSettings(tx.QueryRowContext(ctx, "SELECT "+settingsColumns+" FROM settings WHERE id = 1"), s.key)
		if err != nil {
			return err
		}
		if err := change(&updated); err != nil {
			return err
		}
		return writeSettings(ctx, tx, s.key, updated)
	})
	if err != nil {
		return Settings{}, err
	}
	stored := updated
	stored.WebhookHeaders = maps.Clone(updated.WebhookHeaders)
	s.settings.Store(&stored)
	return updated, nil
}

func writeSettings(ctx context.Context, tx *sql.Tx, key []byte, v Settings) error {
	if v.WebhookHeaders == nil {
		v.WebhookHeaders = map[string]string{}
	}
	headers, err := json.Marshal(v.WebhookHeaders)
	if err != nil {
		return err
	}
	storedHeaders := string(headers)
	if len(v.WebhookHeaders) > 0 {
		sealed, err := SealSecret(key, webhookHeadersAAD, storedHeaders)
		if err != nil {
			return err
		}
		envelope, err := json.Marshal(map[string]string{sealedHeadersKey: sealed})
		if err != nil {
			return err
		}
		storedHeaders = string(envelope)
	}
	storedURL, err := sealOptional(key, webhookURLAAD, v.WebhookURL)
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `UPDATE settings SET admin_path = ?, openmusic_auth = ?, backup_enabled = ?, qishui_signer_url = ?,
		loudness_service_url = ?, monitor_enabled = ?, monitor_interval = ?, webhook_enabled = ?, webhook_url = ?,
		webhook_content_type = ?, webhook_headers = ?, webhook_body_template = ? WHERE id = 1`,
		v.AdminPath, boolInt(v.OpenMusicAuth), boolInt(v.BackupEnabled), v.QishuiSignerURL, v.LoudnessServiceURL,
		boolInt(v.MonitorEnabled), v.MonitorInterval, boolInt(v.WebhookEnabled), storedURL, v.WebhookContentType,
		storedHeaders, v.WebhookBodyTemplate)
	return err
}

// SiteGatewayConfig returns the admin-managed site gateway JSON, or empty when
// the gateway falls back to METING_SITE_GATEWAY_CONFIG.
func (s *Store) SiteGatewayConfig(ctx context.Context) (string, error) {
	var raw string
	err := s.db.QueryRowContext(ctx, "SELECT config FROM site_gateway WHERE id = 1").Scan(&raw)
	if err == sql.ErrNoRows {
		return "", nil
	}
	return raw, err
}

// SetSiteGatewayConfig persists the canonical site gateway JSON (or empty to
// clear the database override).
func (s *Store) SetSiteGatewayConfig(ctx context.Context, raw string) error {
	_, err := s.db.ExecContext(ctx,
		"INSERT INTO site_gateway (id, config) VALUES (1, ?) ON CONFLICT (id) DO UPDATE SET config = excluded.config",
		raw,
	)
	return err
}
