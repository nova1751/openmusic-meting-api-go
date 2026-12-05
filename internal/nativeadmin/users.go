package nativeadmin

import (
	"errors"
	"net/http"
	"strings"
	"unicode/utf8"

	"github.com/nova1751/openmusic-meting-api-go/internal/adminapi"
	"github.com/nova1751/openmusic-meting-api-go/internal/store"
)

// maxUsername bounds a username in characters, as the UI counts them.
const maxUsername = 128

func validUsername(name string) bool {
	n := utf8.RuneCountInString(name)
	return n > 0 && n <= maxUsername && utf8.ValidString(name) && name == strings.TrimSpace(name) &&
		!strings.ContainsAny(name, "/\\\r\n\t\x00")
}

func validRole(role adminapi.Role) bool {
	return role == adminapi.RoleAdmin || role == adminapi.RoleUser
}

func userDTO(u store.User) adminapi.User {
	return adminapi.User{Username: u.Username, Role: adminapi.Role(u.Role), TwoFactorEnabled: u.TOTPSecret != "",
		CreatedAt: u.CreatedAt, CreatedBy: u.CreatedBy, LastLoginAt: u.LastLoginAt}
}

func (a *Admin) userError(w http.ResponseWriter, r *http.Request, err error) bool {
	switch {
	case errors.Is(err, store.ErrConflict):
		writeError(w, http.StatusConflict, "用户名已存在")
	case errors.Is(err, store.ErrLastAdmin):
		writeError(w, http.StatusBadRequest, "至少需要保留一个管理员")
	default:
		return a.storeError(w, r, err, "用户不存在")
	}
	return true
}

func (a *Admin) listUsers(w http.ResponseWriter, r *http.Request, _ *session) {
	users, err := a.Store.Users(r.Context())
	if a.storeError(w, r, err, "") {
		return
	}
	out := make([]adminapi.User, len(users))
	for i, u := range users {
		out[i] = userDTO(u)
	}
	writeJSON(w, http.StatusOK, out)
}

func (a *Admin) createUser(w http.ResponseWriter, r *http.Request, s *session) {
	var input adminapi.CreateUserRequest
	if decodeJSON(r, &input) != nil || !validUsername(input.Username) || !validRole(input.Role) {
		writeError(w, http.StatusBadRequest, "用户名或角色无效")
		return
	}
	if !validPassword(input.Password) {
		writeError(w, http.StatusBadRequest, "密码需要 8 到 1024 个字符")
		return
	}
	hash, err := a.hashPassword(r.Context(), input.Password)
	if err != nil {
		a.internalError(w, r, err)
		return
	}
	u, err := a.Store.CreateUser(r.Context(), store.User{Username: input.Username, Role: string(input.Role), PasswordHash: hash, CreatedBy: s.username})
	if a.userError(w, r, err) {
		return
	}
	a.requestBackup()
	writeJSON(w, http.StatusCreated, userDTO(u))
}

// updateUser renames a user, changes a role or resets a password. Every
// session of that user ends so the change applies immediately.
func (a *Admin) updateUser(w http.ResponseWriter, r *http.Request, s *session) {
	var input adminapi.UpdateUserRequest
	if decodeJSON(r, &input) != nil || input.Username == nil && input.Role == nil && input.Password == nil ||
		input.Role != nil && !validRole(*input.Role) {
		writeError(w, http.StatusBadRequest, "请提供有效的用户名、角色或密码")
		return
	}
	username := r.PathValue("username")
	if input.Username != nil {
		if !validUsername(*input.Username) {
			writeError(w, http.StatusBadRequest, "用户名格式无效")
			return
		}
		if username == s.username && *input.Username != username {
			writeError(w, http.StatusBadRequest, "请前往「个人与安全」修改当前账号的用户名")
			return
		}
	}
	var hash string
	if input.Password != nil {
		if username == s.username {
			writeError(w, http.StatusBadRequest, "请前往「个人与安全」修改当前账号的密码")
			return
		}
		if !validPassword(*input.Password) {
			writeError(w, http.StatusBadRequest, "密码需要 8 到 1024 个字符")
			return
		}
		var err error
		if hash, err = a.hashPassword(r.Context(), *input.Password); err != nil {
			a.internalError(w, r, err)
			return
		}
	}
	u, err := a.Store.UpdateUser(r.Context(), username, func(u *store.User) error {
		if input.Username != nil {
			u.Username = *input.Username
		}
		if input.Role != nil {
			u.Role = string(*input.Role)
		}
		if hash != "" {
			u.PasswordHash = hash
		}
		return nil
	})
	if a.userError(w, r, err) {
		return
	}
	// Resetting your own password keeps this session; a role or username change
	// ends it because the session carries those fields.
	var keep *session
	if username == s.username && input.Role == nil && input.Username == nil {
		keep = s
	}
	a.sessions.revoke(username, keep)
	a.requestBackup()
	writeJSON(w, http.StatusOK, userDTO(u))
}

func (a *Admin) deleteUser(w http.ResponseWriter, r *http.Request, s *session) {
	username := r.PathValue("username")
	if username == s.username {
		writeError(w, http.StatusBadRequest, "不能删除当前登录的账号")
		return
	}
	if a.userError(w, r, a.Store.DeleteUser(r.Context(), username)) {
		return
	}
	a.sessions.revoke(username, nil)
	a.requestBackup()
	w.WriteHeader(http.StatusNoContent)
}
