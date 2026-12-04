package nativeadmin

import (
	"encoding/json"
	"errors"
	"net/http"
	"regexp"
	"strconv"
	"strings"

	"github.com/nova1751/openmusic-meting-api-go/internal/music"
	"github.com/nova1751/openmusic-meting-api-go/internal/store"
)

// The contribution endpoints are called by the OpenMusic site with a signed
// API request, not by the admin UI, so they keep the original response format.

var revokePattern = regexp.MustCompile(`^[a-zA-Z0-9_-]{16,64}$`)

type contributionSummary struct {
	ProviderName string `json:"providerName"`
	Platform     string `json:"platform"`
	Tier         string `json:"tier"`
	UpdatedAt    int64  `json:"updatedAt"`
	Source       string `json:"source"`
}

func reply(w http.ResponseWriter, status int, value map[string]any) {
	if _, ok := value["success"]; !ok {
		value["success"] = status < 400
	}
	writeJSON(w, status, value)
}

// Contributions is called after the programmatic bearer and assertion check.
func (a *Admin) Contributions(w http.ResponseWriter, r *http.Request, body []byte) {
	switch r.URL.Path {
	case "/admin/contributions":
		limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
		if limit == 0 {
			limit = 20
		}
		accounts, err := a.Store.Contributions(r.Context(), min(max(limit, 1), 100))
		if err != nil {
			a.Logger.Error("list contributions", "error", err)
			reply(w, http.StatusServiceUnavailable, map[string]any{"error": "暂时无法读取共享账号"})
			return
		}
		out := make([]contributionSummary, len(accounts))
		for i, account := range accounts {
			tier, name := "vip", account.Contributor
			if account.Membership == music.SVIP {
				tier = "svip"
			}
			if name == "" {
				name = "匿名用户"
			}
			out[i] = contributionSummary{ProviderName: name, Platform: account.Platform, Tier: tier, UpdatedAt: account.UpdatedAt, Source: "homepage"}
		}
		reply(w, http.StatusOK, map[string]any{"data": out})
	case "/admin/contributions/revoke":
		var input struct{ RevokeToken string }
		if json.Unmarshal(body, &input) != nil || !revokePattern.MatchString(input.RevokeToken) {
			reply(w, http.StatusBadRequest, map[string]any{"error": "撤销令牌无效"})
			return
		}
		err := a.Store.RevokeContribution(r.Context(), store.HashToken(input.RevokeToken))
		switch {
		case errors.Is(err, store.ErrNotFound):
			reply(w, http.StatusNotFound, map[string]any{"error": "共享账号不存在"})
		case err != nil:
			a.Logger.Error("revoke contribution", "error", err)
			reply(w, http.StatusServiceUnavailable, map[string]any{"error": "暂时无法撤销共享账号"})
		default:
			a.requestBackup()
			reply(w, http.StatusOK, map[string]any{})
		}
	case "/admin/contribute":
		a.contribute(w, r, body)
	}
}

func (a *Admin) contribute(w http.ResponseWriter, r *http.Request, body []byte) {
	var input struct{ Platform, Cookie, ProviderName, Provider, RevokeToken string }
	if json.Unmarshal(body, &input) != nil || !revokePattern.MatchString(input.RevokeToken) || !cookieFormat(input.Platform, input.Cookie) {
		reply(w, http.StatusBadRequest, map[string]any{"error": "平台、Cookie 或撤销令牌无效"})
		return
	}
	profile, err := a.checkAccount(r.Context(), input.Platform, input.Cookie)
	if err != nil || profile.UserID == "" || (!profile.IsVIP && !profile.CanPlayVIP) {
		reply(w, http.StatusBadRequest, map[string]any{"error": "账号验证失败或缺少会员播放权益"})
		return
	}
	name := strings.TrimSpace(input.ProviderName)
	if name == "" {
		name = strings.TrimSpace(input.Provider)
	}
	if name == "" {
		name = "匿名用户"
	}
	name = string([]rune(name)[:min(40, len([]rune(name)))])
	account, _, err := a.Store.SaveAccount(r.Context(), store.NewAccount{
		Platform: input.Platform, Cookie: input.Cookie, Note: "首页共享 · " + name, CreatedBy: name, Profile: storedProfile(profile),
		Contribution: &store.Contribution{Key: input.Platform + ":" + profile.UserID, Contributor: name, RevokeTokenHash: store.HashToken(input.RevokeToken)},
	})
	switch {
	case errors.Is(err, store.ErrConflict):
		reply(w, http.StatusConflict, map[string]any{"error": "撤销令牌已被使用"})
		return
	case errors.Is(err, store.ErrAdminOwned):
		reply(w, http.StatusConflict, map[string]any{"error": "这个账号已由管理员维护，无需共享"})
		return
	}
	if err != nil {
		a.Logger.Error("save contribution", "error", err)
		reply(w, http.StatusServiceUnavailable, map[string]any{"error": "暂时无法保存共享账号"})
		return
	}
	a.requestBackup()
	reply(w, http.StatusOK, map[string]any{"data": map[string]any{"id": account.ID, "platform": input.Platform,
		"providerName": name, "userInfo": profile}, "updated": true, "revokeToken": input.RevokeToken})
}
