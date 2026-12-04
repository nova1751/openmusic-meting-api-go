package nativeadmin

import (
	"net/http"
	"strings"
	"unicode/utf8"

	"github.com/nova1751/openmusic-meting-api-go/internal/adminapi"
	"github.com/nova1751/openmusic-meting-api-go/internal/store"
)

func tokenDTO(t store.Token) adminapi.Token {
	return adminapi.Token{ID: t.ID, Name: t.Name, CreatedAt: t.CreatedAt, CreatedBy: t.CreatedBy, LastUsedAt: t.LastUsedAt, UsageCount: t.UsageCount}
}

// maxTokenName bounds a token name in characters, as the UI counts them.
const maxTokenName = 128

func tokenName(raw string) (string, bool) {
	name := strings.TrimSpace(raw)
	return name, name != "" && utf8.RuneCountInString(name) <= maxTokenName
}

func (a *Admin) listTokens(w http.ResponseWriter, r *http.Request, _ *session) {
	tokens, err := a.Store.Tokens(r.Context())
	if a.storeError(w, r, err, "") {
		return
	}
	out := make([]adminapi.Token, len(tokens))
	for i, t := range tokens {
		out[i] = tokenDTO(t)
	}
	writeJSON(w, http.StatusOK, out)
}

func (a *Admin) createToken(w http.ResponseWriter, r *http.Request, s *session) {
	var input adminapi.CreateTokenRequest
	err := decodeJSON(r, &input)
	name, ok := tokenName(input.Name)
	if err != nil || !ok {
		writeError(w, http.StatusBadRequest, "Token 名称需要 1 到 128 个字符")
		return
	}
	token, secret, err := a.Store.CreateToken(r.Context(), name, s.username)
	if a.storeError(w, r, err, "") {
		return
	}
	a.requestBackup()
	writeJSON(w, http.StatusCreated, adminapi.CreateTokenResponse{Token: tokenDTO(token), Secret: secret})
}

func (a *Admin) renameToken(w http.ResponseWriter, r *http.Request, _ *session) {
	var input adminapi.UpdateTokenRequest
	if decodeJSON(r, &input) != nil {
		writeError(w, http.StatusBadRequest, "Token 名称需要 1 到 128 个字符")
		return
	}
	name, ok := tokenName(input.Name)
	if !ok {
		writeError(w, http.StatusBadRequest, "Token 名称需要 1 到 128 个字符")
		return
	}
	token, err := a.Store.RenameToken(r.Context(), r.PathValue("id"), name)
	if a.storeError(w, r, err, "Token 不存在") {
		return
	}
	writeJSON(w, http.StatusOK, tokenDTO(token))
}

func (a *Admin) deleteToken(w http.ResponseWriter, r *http.Request, _ *session) {
	if a.storeError(w, r, a.Store.DeleteToken(r.Context(), r.PathValue("id")), "Token 不存在") {
		return
	}
	a.requestBackup()
	w.WriteHeader(http.StatusNoContent)
}
