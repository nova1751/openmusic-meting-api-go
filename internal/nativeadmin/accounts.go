package nativeadmin

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/nova1751/openmusic-meting-api-go/internal/adminapi"
	"github.com/nova1751/openmusic-meting-api-go/internal/music"
	"github.com/nova1751/openmusic-meting-api-go/internal/providerhttp"
	"github.com/nova1751/openmusic-meting-api-go/internal/store"
	"github.com/nova1751/openmusic-meting-api-go/internal/tencent"
)

const invalidCredential = "登录凭证已失效"

// cookieFormat rejects cookies that lack the platform's login fields before
// any upstream request is made.
func cookieFormat(platform, cookie string) bool {
	if len(cookie) < 10 || len(cookie) > 7500 || strings.ContainsAny(cookie, "\r\n") {
		return false
	}
	switch platform {
	case "netease":
		return providerhttp.CookieValue(cookie, "MUSIC_U", "MUSIC_A") != ""
	case "tencent":
		return providerhttp.CookieValue(cookie, "uin", "wxuin") != "" && providerhttp.CookieValue(cookie, "qqmusic_key", "qm_keyst") != ""
	case "kugou":
		return providerhttp.CookieValue(cookie, "token") != "" && providerhttp.CookieValue(cookie, "userid") != ""
	case "qishui":
		return providerhttp.CookieValue(cookie, "sessionid", "sessionid_ss", "sid_guard", "sid_tt") != ""
	default:
		return false
	}
}

func membership(p music.AccountProfile) music.Membership {
	switch {
	case p.IsSVIP || p.CanPlaySVIP:
		return music.SVIP
	case p.IsVIP || p.CanPlayVIP:
		return music.VIP
	default:
		return music.Free
	}
}

func storedProfile(p music.AccountProfile) *store.Profile {
	return &store.Profile{UserID: p.UserID, Nickname: p.Nickname, Membership: membership(p)}
}

// checkAccount asks the platform who the cookie belongs to. It returns
// music.ErrAccountInvalid when the platform rejects the cookie.
func (a *Admin) checkAccount(ctx context.Context, platform, cookie string) (music.AccountProfile, error) {
	if !cookieFormat(platform, cookie) {
		return music.AccountProfile{}, music.ErrAccountInvalid
	}
	ctx, cancel := context.WithTimeout(ctx, 25*time.Second)
	defer cancel()
	if platform == "netease" {
		p, err := a.Netease.ValidateAccount(ctx, cookie)
		return music.AccountProfile{UserID: p.UserID.String(), Nickname: p.Nickname, IsVIP: p.IsVIP, IsSVIP: p.IsSVIP,
			CanPlayVIP: p.CanPlayVIP, CanPlaySVIP: p.CanPlaySVIP}, err
	}
	if validate := a.Validators[platform]; validate != nil {
		return validate(ctx, cookie)
	}
	return music.AccountProfile{}, errors.New("no account validator for " + platform)
}

// checkResult converts an upstream check into a stored result. Errors other
// than a rejected cookie say nothing about the account and are returned.
func checkResult(profile music.AccountProfile, err error) (*store.CheckResult, error) {
	switch {
	case err == nil:
		return &store.CheckResult{Profile: storedProfile(profile)}, nil
	case errors.Is(err, music.ErrAccountInvalid):
		return &store.CheckResult{Error: invalidCredential}, nil
	default:
		return nil, err
	}
}

func accountDTO(a store.Account) adminapi.Account {
	return adminapi.Account{ID: a.ID, Platform: adminapi.Platform(a.Platform), Nickname: a.Nickname, Note: a.Note,
		Active: a.Active, Valid: a.Valid, ValidationError: a.ValidationError, ValidatedAt: a.ValidatedAt,
		Membership: adminapi.Membership(a.Membership), FMPriority: a.FMPriority, Source: a.Source,
		Contributor: a.Contributor, CreatedAt: a.CreatedAt, UpdatedAt: a.UpdatedAt}
}

// maxNote bounds an account note in characters, as the UI counts them.
const maxNote = 400

func validNote(note string) bool { return utf8.RuneCountInString(note) <= maxNote }

func (a *Admin) accountError(w http.ResponseWriter, r *http.Request, err error) bool {
	switch {
	case errors.Is(err, store.ErrNotEligible):
		writeError(w, http.StatusBadRequest, "只有已启用且有效的账号可以设为漫游优先")
	case errors.Is(err, store.ErrDuplicateAccount):
		writeError(w, http.StatusConflict, "这个 Cookie 属于另一个已保存的账号，请直接更新那个账号")
	default:
		return a.storeError(w, r, err, "账号不存在")
	}
	return true
}

func (a *Admin) listAccounts(w http.ResponseWriter, r *http.Request, _ *session) {
	accounts, err := a.Store.Accounts(r.Context())
	if a.storeError(w, r, err, "") {
		return
	}
	out := make([]adminapi.Account, len(accounts))
	for i, account := range accounts {
		out[i] = accountDTO(account)
	}
	writeJSON(w, http.StatusOK, out)
}

func (a *Admin) createAccount(w http.ResponseWriter, r *http.Request, s *session) {
	var input adminapi.CreateAccountRequest
	if decodeJSON(r, &input) != nil || !validNote(input.Note) {
		writeError(w, http.StatusBadRequest, "账号数据无效")
		return
	}
	cookie := strings.TrimSpace(input.Cookie)
	platform := string(input.Platform)
	if !cookieFormat(platform, cookie) {
		writeError(w, http.StatusBadRequest, "平台或 Cookie 格式无效")
		return
	}
	account := store.NewAccount{Platform: platform, Cookie: cookie, Note: input.Note, CreatedBy: s.username}
	if !input.SkipValidation {
		profile, err := a.checkAccount(r.Context(), platform, cookie)
		if err != nil {
			writeError(w, http.StatusBadRequest, "平台未能验证这个 Cookie，账号没有保存")
			return
		}
		account.Profile = storedProfile(profile)
	}
	saved, created, err := a.Store.SaveAccount(r.Context(), account)
	if a.accountError(w, r, err) {
		return
	}
	a.requestBackup()
	status := http.StatusOK
	if created {
		status = http.StatusCreated
	}
	writeJSON(w, status, accountDTO(saved))
}

func (a *Admin) validateAccount(w http.ResponseWriter, r *http.Request, _ *session) {
	var input adminapi.ValidateAccountRequest
	if decodeJSON(r, &input) != nil || !cookieFormat(string(input.Platform), strings.TrimSpace(input.Cookie)) {
		writeError(w, http.StatusBadRequest, "平台或 Cookie 格式无效")
		return
	}
	profile, err := a.checkAccount(r.Context(), string(input.Platform), strings.TrimSpace(input.Cookie))
	if err != nil {
		writeJSON(w, http.StatusOK, adminapi.ValidateAccountResponse{})
		return
	}
	writeJSON(w, http.StatusOK, adminapi.ValidateAccountResponse{Valid: true, Profile: &adminapi.AccountProfile{
		UserID: profile.UserID, Nickname: profile.Nickname, Membership: adminapi.Membership(membership(profile))}})
}

func (a *Admin) updateAccount(w http.ResponseWriter, r *http.Request, _ *session) {
	var input adminapi.UpdateAccountRequest
	if decodeJSON(r, &input) != nil || input.Note != nil && !validNote(*input.Note) {
		writeError(w, http.StatusBadRequest, "账号数据无效")
		return
	}
	id := r.PathValue("id")
	patch := store.AccountPatch{Note: input.Note, Active: input.Active, FMPriority: input.FMPriority}
	if input.Cookie != nil {
		current, err := a.Store.Account(r.Context(), id)
		if a.accountError(w, r, err) {
			return
		}
		cookie := strings.TrimSpace(*input.Cookie)
		if !cookieFormat(current.Platform, cookie) {
			writeError(w, http.StatusBadRequest, "Cookie 格式无效")
			return
		}
		patch.Cookie = &cookie
		if !input.SkipValidation {
			profile, err := a.checkAccount(r.Context(), current.Platform, cookie)
			if err != nil {
				writeError(w, http.StatusBadRequest, "平台未能验证这个 Cookie，账号没有更新")
				return
			}
			patch.Check = &store.CheckResult{Profile: storedProfile(profile)}
		}
	}
	account, err := a.Store.UpdateAccount(r.Context(), id, patch)
	if a.accountError(w, r, err) {
		return
	}
	if input.Cookie != nil {
		a.requestBackup()
	}
	writeJSON(w, http.StatusOK, accountDTO(account))
}

func (a *Admin) deleteAccount(w http.ResponseWriter, r *http.Request, _ *session) {
	if a.accountError(w, r, a.Store.DeleteAccount(r.Context(), r.PathValue("id"))) {
		return
	}
	a.requestBackup()
	w.WriteHeader(http.StatusNoContent)
}

// verifyAccount re-checks the stored cookie. The result is only saved if the
// cookie did not change while the platform was being asked.
func (a *Admin) verifyAccount(w http.ResponseWriter, r *http.Request, _ *session) {
	id := r.PathValue("id")
	current, cookie, err := a.Store.Credential(r.Context(), id)
	if a.accountError(w, r, err) {
		return
	}
	check, err := checkResult(a.checkAccount(r.Context(), current.Platform, cookie))
	if err != nil {
		writeError(w, http.StatusBadGateway, "暂时无法连接音乐平台，请稍后重试")
		return
	}
	account, err := a.Store.UpdateAccount(r.Context(), id, store.AccountPatch{Check: check, IfCookie: &cookie})
	if a.accountError(w, r, err) {
		return
	}
	writeJSON(w, http.StatusOK, accountDTO(account))
}

func (a *Admin) refreshAccount(w http.ResponseWriter, r *http.Request, _ *session) {
	id := r.PathValue("id")
	current, cookie, err := a.Store.Credential(r.Context(), id)
	if a.accountError(w, r, err) {
		return
	}
	if current.Platform != "tencent" || a.Tencent == nil {
		writeError(w, http.StatusBadRequest, "只有 QQ 音乐账号支持续期")
		return
	}
	refreshed, err := a.Tencent.Refresh(r.Context(), cookie)
	switch {
	case errors.Is(err, tencent.ErrRefreshData):
		writeError(w, http.StatusBadRequest, "Cookie 缺少扫码设备信息或续期凭证，请重新扫码登录")
		return
	case err != nil:
		writeError(w, http.StatusBadGateway, "QQ 音乐续期失败，请稍后重试")
		return
	}
	// The exchange may already have revoked the old key, so keep the new
	// cookie even if the follow-up check cannot reach the platform or duplicates another account.
	patch := store.AccountPatch{Cookie: &refreshed, IfCookie: &cookie, TolerateDuplicate: true}
	if check, err := checkResult(a.checkAccount(r.Context(), current.Platform, refreshed)); err == nil {
		patch.Check = check
	}
	account, err := a.Store.UpdateAccount(r.Context(), id, patch)
	if a.accountError(w, r, err) {
		return
	}
	a.requestBackup()
	writeJSON(w, http.StatusOK, accountDTO(account))
}
