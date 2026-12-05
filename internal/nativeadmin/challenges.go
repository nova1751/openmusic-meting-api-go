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
			out = append(out, adminapi.TencentChallenge{AccountID: account.ID, Nickname: account.Nickname, Note: account.Note,
				SongMID: pending.SongMID, ExpiresAt: pending.Expires.UnixMilli()})
		}
	}
	return out
}

// listChallenges reports QQ Music accounts whose playback is blocked until
// the official verification page is completed.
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
	if a.QQBrowser == nil || a.Tencent == nil {
		writeError(w, http.StatusNotImplemented, "QQ 音乐验证服务未配置")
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

func (a *Admin) openChallenge(w http.ResponseWriter, r *http.Request, s *session) {
	cookie, pending, ok := a.pendingChallenge(w, r)
	if !ok {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 25*time.Second)
	defer cancel()
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.qqWindow != nil {
		s.qqWindow.Close()
		s.qqWindow = nil
	}
	window, err := a.QQBrowser.Open(ctx, cookie, pending)
	if err != nil {
		writeError(w, http.StatusBadGateway, "无法打开 QQ 音乐验证窗口，请确认 Chromium 可用")
		return
	}
	s.qqWindow, s.qqWindowID = window, r.PathValue("id")
	w.WriteHeader(http.StatusNoContent)
}

func (a *Admin) retryChallenge(w http.ResponseWriter, r *http.Request, s *session) {
	cookie, pending, ok := a.pendingChallenge(w, r)
	if !ok {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 25*time.Second)
	defer cancel()
	result, err := a.Tencent.Lookup(ctx, music.Request{Platform: "tencent", Type: "url", ID: pending.SongMID, Cookie: cookie, Quality: "standard"})
	passed := err == nil && result.Link.URL != ""
	if passed {
		s.mu.Lock()
		if s.qqWindow != nil {
			s.qqWindow.Close()
			s.qqWindow = nil
		}
		s.mu.Unlock()
	}
	writeJSON(w, http.StatusOK, adminapi.RetryPlayResponse{Passed: passed})
}

// window returns the session's open verification window for the account in the path.
func (s *session) window(id string) *tencent.VerificationWindow {
	if s.qqWindow == nil || s.qqWindowID != id || !s.qqWindow.Active() {
		return nil
	}
	return s.qqWindow
}

func (a *Admin) challengeFrame(w http.ResponseWriter, r *http.Request, s *session) {
	s.mu.Lock()
	defer s.mu.Unlock()
	window := s.window(r.PathValue("id"))
	if window == nil {
		writeError(w, http.StatusNotFound, "验证窗口已关闭")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()
	image, err := window.Frame(ctx)
	if err != nil {
		writeError(w, http.StatusNotFound, "验证窗口已关闭")
		return
	}
	writePNG(w, image)
}

func (a *Admin) challengePointer(w http.ResponseWriter, r *http.Request, s *session) {
	var event adminapi.PointerEvent
	if decodeJSON(r, &event) != nil {
		writeError(w, http.StatusBadRequest, "鼠标事件无效")
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	window := s.window(r.PathValue("id"))
	if window == nil {
		writeError(w, http.StatusNotFound, "验证窗口已关闭")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 3*time.Second)
	defer cancel()
	if err := window.Pointer(ctx, event.Type, event.X, event.Y); err != nil {
		writeError(w, http.StatusBadRequest, "鼠标事件无效")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (a *Admin) closeChallenge(w http.ResponseWriter, r *http.Request, s *session) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.qqWindow != nil && s.qqWindowID == r.PathValue("id") {
		s.qqWindow.Close()
		s.qqWindow = nil
	}
	w.WriteHeader(http.StatusNoContent)
}
