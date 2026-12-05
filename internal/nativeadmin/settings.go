package nativeadmin

import (
	"errors"
	"net/http"
	"net/netip"
	"net/url"
	"strings"

	"github.com/nova1751/openmusic-meting-api-go/internal/adminapi"
	"github.com/nova1751/openmusic-meting-api-go/internal/providerhttp"
	"github.com/nova1751/openmusic-meting-api-go/internal/store"
)

func (a *Admin) settingsDTO(v store.Settings) adminapi.Settings {
	overrides := []string{}
	if a.OpenMusicAuthFromEnv {
		overrides = append(overrides, "openmusicAuth")
	}
	return adminapi.Settings{AdminPath: v.AdminPath, OpenMusicAuth: v.OpenMusicAuth, BackupEnabled: v.BackupEnabled,
		QishuiSignerURL: v.QishuiSignerURL, LoudnessServiceURL: v.LoudnessServiceURL, EnvOverrides: overrides}
}

// serviceURL normalises an optional HTTP(S) address; empty clears the setting.
func serviceURL(raw string) (string, bool) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", true
	}
	u, err := url.Parse(raw)
	if err != nil || u.Hostname() == "" || u.User != nil || u.Fragment != "" || (u.Scheme != "http" && u.Scheme != "https") {
		return "", false
	}
	if ip, err := netip.ParseAddr(u.Hostname()); err == nil && !providerhttp.AllowedServiceIP(ip) {
		return "", false
	}
	return u.String(), true
}

func (a *Admin) getSettings(w http.ResponseWriter, _ *http.Request, _ *session) {
	writeJSON(w, http.StatusOK, a.settingsDTO(a.Store.Settings()))
}

var errBadSetting = errors.New("invalid setting")

func (a *Admin) updateSettings(w http.ResponseWriter, r *http.Request, _ *session) {
	var input adminapi.UpdateSettingsRequest
	if decodeJSON(r, &input) != nil {
		writeError(w, http.StatusBadRequest, "设置格式无效")
		return
	}
	message := ""
	updated, err := a.Store.UpdateSettings(r.Context(), func(v *store.Settings) error {
		if input.AdminPath != nil {
			path := strings.Trim(*input.AdminPath, "/")
			if !store.ValidAdminPath(path) {
				message = "后台路径需要 3 到 128 个字母、数字、下划线或连字符，且不能与接口路径冲突"
				return errBadSetting
			}
			v.AdminPath = path
		}
		if input.OpenMusicAuth != nil {
			v.OpenMusicAuth = *input.OpenMusicAuth
		}
		if input.BackupEnabled != nil {
			v.BackupEnabled = *input.BackupEnabled
		}
		for _, field := range []struct {
			input  *string
			target *string
			name   string
		}{{input.QishuiSignerURL, &v.QishuiSignerURL, "汽水签名服务"}, {input.LoudnessServiceURL, &v.LoudnessServiceURL, "响度服务"}} {
			if field.input == nil {
				continue
			}
			address, ok := serviceURL(*field.input)
			if !ok {
				message = field.name + "需要有效的 HTTP 或 HTTPS 地址"
				return errBadSetting
			}
			*field.target = address
		}
		return nil
	})
	if errors.Is(err, errBadSetting) {
		writeError(w, http.StatusBadRequest, message)
		return
	}
	if a.storeError(w, r, err, "") {
		return
	}
	writeJSON(w, http.StatusOK, a.settingsDTO(updated))
}
