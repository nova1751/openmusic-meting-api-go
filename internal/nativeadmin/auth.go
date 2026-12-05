package nativeadmin

import (
	"errors"
	"net/http"
	"net/url"
	"time"
	"unicode/utf8"

	"github.com/nova1751/openmusic-meting-api-go/internal/adminapi"
	"github.com/nova1751/openmusic-meting-api-go/internal/store"
	qrcode "github.com/skip2/go-qrcode"
)

const totpAttempts = 5

func sessionDTO(s *session) adminapi.Session {
	return adminapi.Session{Username: s.username, Role: adminapi.Role(s.role), CSRF: s.csrf}
}

// checkCredentials verifies a password and, when enabled, a TOTP code. A
// valid password without a required code returns needCode. Legacy hashes are
// upgraded after a successful check.
func (a *Admin) checkCredentials(r *http.Request, username, password, code string) (u store.User, ok, needCode bool, err error) {
	client := clientAddress(r, a.ClientIPHeader)
	if a.logins.locked(username, client) {
		return u, false, false, nil
	}
	select {
	case a.passwordSlots <- struct{}{}:
		defer func() { <-a.passwordSlots }()
	case <-r.Context().Done():
		return u, false, false, r.Context().Err()
	}
	// Requests queued behind the slots may have been locked out meanwhile.
	if a.logins.locked(username, client) {
		return u, false, false, nil
	}
	u, err = a.Store.User(r.Context(), username)
	if errors.Is(err, store.ErrNotFound) {
		burnPasswordCheck(password)
		a.logins.failed(username, client)
		return u, false, false, nil
	}
	if err != nil {
		return u, false, false, err
	}
	ok, rehash := verifyPassword(password, u.PasswordHash)
	if ok && u.TOTPSecret != "" {
		if code == "" {
			return u, false, true, nil
		}
		if a.logins.lockedTOTP(username) {
			return u, false, false, nil
		}
		step, valid := totpStep(u.TOTPSecret, code, time.Now())
		ok = valid && a.Store.UseTOTPStep(r.Context(), username, step) == nil
		if !ok {
			a.logins.failedTOTP(username)
		}
	}
	if !ok {
		a.logins.failed(username, client)
		return u, false, false, nil
	}
	a.logins.succeeded(username, client)
	if rehash {
		if hash, err := hashPassword(password); err == nil {
			_, err = a.Store.UpdateUser(r.Context(), username, func(u *store.User) error { u.PasswordHash = hash; return nil })
			if err != nil {
				a.Logger.Warn("could not upgrade password hash", "error", err)
			}
		}
	}
	return u, true, false, nil
}

func (a *Admin) login(w http.ResponseWriter, r *http.Request, _ *session) {
	var input adminapi.LoginRequest
	if decodeJSON(r, &input) != nil || input.Username == "" || utf8.RuneCountInString(input.Username) > maxUsername ||
		input.Password == "" || len(input.Password) > 1024 || len(input.Code) > 10 {
		writeError(w, http.StatusBadRequest, "请输入有效的登录信息")
		return
	}
	u, ok, needCode, err := a.checkCredentials(r, input.Username, input.Password, input.Code)
	switch {
	case err != nil:
		a.internalError(w, r, err)
		return
	case needCode:
		writeJSON(w, http.StatusOK, adminapi.LoginResponse{Require2FA: true})
		return
	case !ok:
		writeError(w, http.StatusUnauthorized, "用户名、密码或验证码错误，多次失败后会暂时锁定")
		return
	}
	s, err := a.sessions.create(w, u.Username, u.Role)
	if errors.Is(err, errTooManySessions) {
		writeError(w, http.StatusServiceUnavailable, "登录会话过多，请稍后重试")
		return
	}
	if err != nil {
		a.internalError(w, r, err)
		return
	}
	if err := a.Store.RecordLogin(r.Context(), u.Username); err != nil {
		a.Logger.Warn("could not record login time", "error", err)
	}
	dto := sessionDTO(s)
	writeJSON(w, http.StatusOK, adminapi.LoginResponse{Session: &dto})
}

func (a *Admin) currentSession(w http.ResponseWriter, _ *http.Request, s *session) {
	writeJSON(w, http.StatusOK, sessionDTO(s))
}

func (a *Admin) logout(w http.ResponseWriter, _ *http.Request, s *session) {
	a.sessions.end(w, s)
	w.WriteHeader(http.StatusNoContent)
}

func (a *Admin) changeUsername(w http.ResponseWriter, r *http.Request, s *session) {
	var input adminapi.ChangeUsernameRequest
	if decodeJSON(r, &input) != nil || input.CurrentPassword == "" || len(input.CurrentPassword) > 1024 {
		writeError(w, http.StatusBadRequest, "请输入新用户名和当前密码")
		return
	}
	if !validUsername(input.NewUsername) {
		writeError(w, http.StatusBadRequest, "用户名格式无效")
		return
	}
	if input.NewUsername == s.username {
		writeError(w, http.StatusBadRequest, "新用户名不能与当前用户名相同")
		return
	}
	if !a.reauthenticate(w, r, s, input.CurrentPassword, input.Code) {
		return
	}
	oldUsername := s.username
	u, err := a.Store.UpdateUser(r.Context(), oldUsername, func(u *store.User) error {
		u.Username = input.NewUsername
		return nil
	})
	if a.userError(w, r, err) {
		return
	}
	next, err := a.sessions.replace(w, oldUsername, u.Username, u.Role)
	if err != nil {
		a.internalError(w, r, err)
		return
	}
	a.requestBackup()
	writeJSON(w, http.StatusOK, sessionDTO(next))
}

func (a *Admin) changePassword(w http.ResponseWriter, r *http.Request, s *session) {
	var input adminapi.ChangePasswordRequest
	if decodeJSON(r, &input) != nil || input.CurrentPassword == "" || len(input.CurrentPassword) > 1024 {
		writeError(w, http.StatusBadRequest, "请输入当前密码")
		return
	}
	if !validPassword(input.NewPassword) {
		writeError(w, http.StatusBadRequest, "新密码需要 8 到 1024 个字符")
		return
	}
	if !a.reauthenticate(w, r, s, input.CurrentPassword, input.Code) {
		return
	}
	hash, err := a.hashPassword(r.Context(), input.NewPassword)
	if err != nil {
		a.internalError(w, r, err)
		return
	}
	_, err = a.Store.UpdateUser(r.Context(), s.username, func(u *store.User) error { u.PasswordHash = hash; return nil })
	if a.storeError(w, r, err, "用户不存在") {
		return
	}
	a.sessions.revoke(s.username, s)
	a.requestBackup()
	w.WriteHeader(http.StatusNoContent)
}

// reauthenticate confirms the signed-in user's password (and TOTP code) before
// a sensitive change. It writes the error response itself.
func (a *Admin) reauthenticate(w http.ResponseWriter, r *http.Request, s *session, password, code string) bool {
	_, ok, needCode, err := a.checkCredentials(r, s.username, password, code)
	switch {
	case err != nil:
		a.internalError(w, r, err)
	case needCode:
		writeError(w, http.StatusForbidden, "请输入双重验证码")
	case !ok:
		writeError(w, http.StatusForbidden, "当前密码或验证码错误")
	case !a.sessions.valid(s):
		writeError(w, http.StatusUnauthorized, "会话已失效，请重新登录")
	default:
		return true
	}
	return false
}

func (a *Admin) twoFactorStatus(w http.ResponseWriter, r *http.Request, s *session) {
	u, err := a.Store.User(r.Context(), s.username)
	if a.storeError(w, r, err, "用户不存在") {
		return
	}
	writeJSON(w, http.StatusOK, adminapi.TwoFactorStatus{Enabled: u.TOTPSecret != ""})
}

func (a *Admin) setupTwoFactor(w http.ResponseWriter, r *http.Request, s *session) {
	u, err := a.Store.User(r.Context(), s.username)
	if a.storeError(w, r, err, "用户不存在") {
		return
	}
	if u.TOTPSecret != "" {
		writeError(w, http.StatusConflict, "双重验证已启用")
		return
	}
	secret, err := newTOTPSecret()
	if err != nil {
		a.internalError(w, r, err)
		return
	}
	s.mu.Lock()
	s.pendingTOTP, s.totpAttempts = secret, 0
	s.mu.Unlock()
	writeJSON(w, http.StatusOK, adminapi.TwoFactorSetup{Secret: secret})
}

func (a *Admin) twoFactorQR(w http.ResponseWriter, r *http.Request, s *session) {
	s.mu.Lock()
	secret := s.pendingTOTP
	s.mu.Unlock()
	if secret == "" {
		writeError(w, http.StatusNotFound, "请先生成双重验证密钥")
		return
	}
	uri := url.URL{Scheme: "otpauth", Host: "totp", Path: "/OpenMusic:" + s.username,
		RawQuery: url.Values{"secret": {secret}, "issuer": {"OpenMusic"}, "algorithm": {"SHA1"}, "digits": {"6"}, "period": {"30"}}.Encode()}
	png, err := qrcode.Encode(uri.String(), qrcode.Medium, 256)
	if err != nil {
		a.internalError(w, r, err)
		return
	}
	writePNG(w, png)
}

func (a *Admin) enableTwoFactor(w http.ResponseWriter, r *http.Request, s *session) {
	var input adminapi.EnableTwoFactorRequest
	if decodeJSON(r, &input) != nil || input.Password == "" || len(input.Password) > 1024 || input.Code == "" {
		writeError(w, http.StatusBadRequest, "请输入当前密码和验证码")
		return
	}
	if !a.reauthenticate(w, r, s, input.Password, "") {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.pendingTOTP == "" {
		writeError(w, http.StatusBadRequest, "请先生成双重验证密钥")
		return
	}
	step, ok := totpStep(s.pendingTOTP, input.Code, time.Now())
	if !ok {
		s.totpAttempts++
		if s.totpAttempts >= totpAttempts {
			s.pendingTOTP = ""
		}
		writeError(w, http.StatusBadRequest, "验证码错误，请重试")
		return
	}
	secret := s.pendingTOTP
	_, err := a.Store.UpdateUser(r.Context(), s.username, func(u *store.User) error {
		if u.TOTPSecret != "" {
			return store.ErrStale
		}
		u.TOTPSecret, u.TOTPStep = secret, step
		return nil
	})
	if a.storeError(w, r, err, "用户不存在") {
		return
	}
	s.pendingTOTP, s.totpAttempts = "", 0
	a.sessions.revoke(s.username, s)
	a.requestBackup()
	w.WriteHeader(http.StatusNoContent)
}

func (a *Admin) disableTwoFactor(w http.ResponseWriter, r *http.Request, s *session) {
	var input adminapi.DisableTwoFactorRequest
	if decodeJSON(r, &input) != nil || input.Password == "" || len(input.Password) > 1024 {
		writeError(w, http.StatusBadRequest, "请输入密码和验证码")
		return
	}
	if !a.reauthenticate(w, r, s, input.Password, input.Code) {
		return
	}
	_, err := a.Store.UpdateUser(r.Context(), s.username, func(u *store.User) error {
		u.TOTPSecret, u.TOTPStep = "", 0
		return nil
	})
	if a.storeError(w, r, err, "用户不存在") {
		return
	}
	a.sessions.revoke(s.username, s)
	a.requestBackup()
	w.WriteHeader(http.StatusNoContent)
}
