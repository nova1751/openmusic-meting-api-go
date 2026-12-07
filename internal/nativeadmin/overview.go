package nativeadmin

import (
	"net/http"

	"github.com/nova1751/openmusic-meting-api-go/internal/adminapi"
)

const overviewEventLimit = 20

// overview returns all dashboard bootstrap data in a single HTTP round-trip so
// opening the admin UI avoids firing a burst of parallel GET requests.
func (a *Admin) overview(w http.ResponseWriter, r *http.Request, s *session) {
	ctx := r.Context()
	accounts, err := a.Store.Accounts(ctx)
	if a.storeError(w, r, err, "") {
		return
	}
	tokens, err := a.Store.Tokens(ctx)
	if a.storeError(w, r, err, "") {
		return
	}
	users, err := a.Store.Users(ctx)
	if a.storeError(w, r, err, "") {
		return
	}
	events, err := a.Store.MonitorEvents(ctx, overviewEventLimit, 0)
	if a.storeError(w, r, err, "") {
		return
	}

	accountDTOs := make([]adminapi.Account, len(accounts))
	for i, acc := range accounts {
		accountDTOs[i] = accountDTO(acc)
	}
	tokenDTOs := make([]adminapi.Token, len(tokens))
	for i, tok := range tokens {
		tokenDTOs[i] = tokenDTO(tok)
	}
	userDTOs := make([]adminapi.User, len(users))
	twoFactorEnabled := false
	for i, u := range users {
		userDTOs[i] = userDTO(u)
		if u.Username == s.username {
			twoFactorEnabled = u.TOTPSecret != ""
		}
	}
	eventDTOs := make([]adminapi.MonitorEvent, len(events))
	for i, e := range events {
		eventDTOs[i] = monitorEventDTO(e)
	}
	siteGateway, err := a.resolveSiteGatewayState(ctx)
	if a.storeError(w, r, err, "") {
		return
	}
	settings := a.Store.Settings()
	writeJSON(w, http.StatusOK, adminapi.OverviewResponse{
		Accounts:      accountDTOs,
		Challenges:    a.challengesFor(ctx, accounts),
		Monitor:       adminapi.Monitor{Enabled: settings.MonitorEnabled, Interval: settings.MonitorInterval},
		MonitorStatus: a.currentMonitorStatus(),
		MonitorEvents: eventDTOs,
		Tokens:        tokenDTOs,
		Users:         userDTOs,
		TwoFactor:     adminapi.TwoFactorStatus{Enabled: twoFactorEnabled},
		SiteGateway:   siteGateway,
	})
}
