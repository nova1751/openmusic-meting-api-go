package nativeadmin

import (
	"context"
	"net/http"
	"time"

	"github.com/nova1751/openmusic-meting-api-go/internal/adminapi"
	"github.com/nova1751/openmusic-meting-api-go/internal/music"
	"github.com/nova1751/openmusic-meting-api-go/internal/store"
	"github.com/nova1751/openmusic-meting-api-go/internal/tencent"
)

func (a *Admin) challengesFor(ctx context.Context, accounts []store.Account) []adminapi.TencentChallenge {
	out := []adminapi.TencentChallenge{}
	if a.Tencent == nil {
		return out
	}
	for _, account := range accounts {
		if account.Platform != "tencent" {
			continue
		}
		_, cookie, err := a.Store.Credential(ctx, account.ID)
		if err != nil {
			continue
		}
		if pending, ok := a.Tencent.Challenge(cookie); ok {
			out = append(out, adminapi.TencentChallenge{
				AccountID: account.ID,
				Nickname:  account.Nickname,
				Note:      account.Note,
				SongMID:   pending.SongMID,
				URL:       pending.URL,
				ExpiresAt: pending.Expires.UnixMilli(),
			})
		}
	}
	return out
}

// listChallenges reports QQ Music accounts whose playback hit an upstream
// verification prompt and need user recovery (manual browser check or re-login).
func (a *Admin) listChallenges(w http.ResponseWriter, r *http.Request, _ *session) {
	if a.Tencent == nil {
		writeJSON(w, http.StatusOK, []adminapi.TencentChallenge{})
		return
	}
	accounts, err := a.Store.Accounts(r.Context())
	if a.storeError(w, r, err, "") {
		return
	}
	writeJSON(w, http.StatusOK, a.challengesFor(r.Context(), accounts))
}

// pendingChallenge loads a QQ account with an open challenge or writes an error.
func (a *Admin) pendingChallenge(w http.ResponseWriter, r *http.Request) (string, tencent.Challenge, bool) {
	if a.Tencent == nil {
		writeError(w, http.StatusNotImplemented, "QQ 音乐服务未配置")
		return "", tencent.Challenge{}, false
	}
	account, cookie, err := a.Store.Credential(r.Context(), r.PathValue("id"))
	if a.accountError(w, r, err) {
		return "", tencent.Challenge{}, false
	}
	pending, ok := a.Tencent.Challenge(cookie)
	if account.Platform != "tencent" || !ok {
		writeError(w, http.StatusBadRequest, "这个账号没有待完成的 QQ 音乐验证")
		return "", tencent.Challenge{}, false
	}
	return cookie, pending, true
}

func (a *Admin) retryChallenge(w http.ResponseWriter, r *http.Request, _ *session) {
	cookie, pending, ok := a.pendingChallenge(w, r)
	if !ok {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 25*time.Second)
	defer cancel()
	result, err := a.Tencent.Lookup(ctx, music.Request{Platform: "tencent", Type: "url", ID: pending.SongMID, Cookie: cookie, Quality: "standard"})
	passed := err == nil && result.Link.URL != ""
	writeJSON(w, http.StatusOK, adminapi.RetryPlayResponse{Passed: passed})
}
