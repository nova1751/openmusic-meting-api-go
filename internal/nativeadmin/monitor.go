package nativeadmin

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"sync"
	"time"

	"github.com/nova1751/openmusic-meting-api-go/internal/adminapi"
	"github.com/nova1751/openmusic-meting-api-go/internal/music"
	"github.com/nova1751/openmusic-meting-api-go/internal/store"
)

var errCheckRunning = errors.New("an account check is already running")

// monitorState is in-memory progress of the periodic account check.
type monitorState struct {
	mu       sync.Mutex
	checking bool
	last     *int64
	checks   int
	errors   int
}

// RunMonitor checks accounts on the configured interval until ctx ends.
func (a *Admin) RunMonitor(ctx context.Context) {
	ticker := time.NewTicker(time.Minute)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
		settings := a.Store.Settings()
		a.monitor.mu.Lock()
		last := a.monitor.last
		a.monitor.mu.Unlock()
		due := last == nil || time.Since(time.UnixMilli(*last)) >= time.Duration(settings.MonitorInterval)*time.Minute
		if settings.MonitorEnabled && due {
			if err := a.runCheck(ctx); err != nil && !errors.Is(err, context.Canceled) && !errors.Is(err, errCheckRunning) {
				a.Logger.Warn("account check did not complete", "error", err)
			}
		}
	}
}

func (a *Admin) runCheck(ctx context.Context) error {
	a.monitor.mu.Lock()
	if a.monitor.checking {
		a.monitor.mu.Unlock()
		return errCheckRunning
	}
	now := time.Now().UnixMilli()
	a.monitor.checking, a.monitor.last = true, &now
	a.monitor.checks++
	a.monitor.mu.Unlock()
	defer func() {
		a.monitor.mu.Lock()
		a.monitor.checking = false
		a.monitor.mu.Unlock()
	}()

	accounts, err := a.Store.Accounts(ctx)
	if err != nil {
		return err
	}
	checked, failures := 0, 0
	for _, account := range accounts {
		if err := ctx.Err(); err != nil {
			return err
		}
		if !account.Active {
			continue
		}
		checked++
		event, err := a.checkStored(ctx, account)
		if err != nil {
			failures++
			continue
		}
		if event == "" {
			continue
		}
		a.recordEvent(ctx, store.MonitorEvent{Type: event, AccountID: account.ID, Platform: account.Platform, Note: account.Note})
		if settings := a.Store.Settings(); settings.WebhookEnabled && settings.WebhookURL != "" {
			err := sendWebhook(ctx, webhookFrom(settings), notification{Title: "音源账号检查",
				Message: "平台 " + account.Platform + "，状态 " + event, Event: event, Priority: 4})
			success := err == nil
			a.recordEvent(ctx, store.MonitorEvent{Type: "webhook_sent", Success: &success})
		}
	}
	a.monitor.mu.Lock()
	a.monitor.errors += failures
	a.monitor.mu.Unlock()
	a.recordEvent(ctx, store.MonitorEvent{Type: "check_complete", TotalChecked: &checked, Errors: &failures})
	return nil
}

// checkStored re-validates one account, renewing a QQ Music login that
// expired or lost its membership. It returns the event worth reporting.
func (a *Admin) checkStored(ctx context.Context, account store.Account) (string, error) {
	_, original, err := a.Store.Credential(ctx, account.ID)
	if err != nil {
		return "", err
	}
	cookie := original
	profile, err := a.checkAccount(ctx, account.Platform, cookie)
	lostVIP := err == nil && account.Membership != music.Free && !profile.CanPlayVIP
	if account.Platform == "tencent" && a.Tencent != nil && (errors.Is(err, music.ErrAccountInvalid) || lostVIP) {
		refreshCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
		refreshed, refreshErr := a.Tencent.Refresh(refreshCtx, cookie)
		cancel()
		if refreshErr == nil {
			cookie = refreshed
			profile, err = a.checkAccount(ctx, account.Platform, cookie)
			lostVIP = err == nil && account.Membership != music.Free && !profile.CanPlayVIP
		}
	}
	check, err := checkResult(profile, err)
	if err != nil && cookie == original {
		return "", err
	}
	patch := store.AccountPatch{Check: check, IfCookie: &original}
	event := ""
	switch {
	case cookie != original:
		patch.Cookie, event = &cookie, "cookie_refreshed"
	case check.Profile == nil && (account.Valid == nil || *account.Valid):
		event = "cookie_invalid"
	case lostVIP:
		event = "vip_lost"
	}
	if _, err := a.Store.UpdateAccount(ctx, account.ID, patch); err != nil {
		return "", err
	}
	if account.FMPriority {
		// Same as the Node service: changes to the FM priority account are not reported.
		return "", nil
	}
	return event, nil
}

func (a *Admin) recordEvent(ctx context.Context, event store.MonitorEvent) {
	if err := a.Store.AddMonitorEvent(ctx, event); err != nil {
		a.Logger.Warn("could not store monitoring event", "error", err)
	}
}

func (a *Admin) getMonitor(w http.ResponseWriter, _ *http.Request, _ *session) {
	v := a.Store.Settings()
	writeJSON(w, http.StatusOK, adminapi.Monitor{Enabled: v.MonitorEnabled, Interval: v.MonitorInterval})
}

func (a *Admin) updateMonitor(w http.ResponseWriter, r *http.Request, _ *session) {
	var input adminapi.UpdateMonitorRequest
	if decodeJSON(r, &input) != nil || input.Interval != nil && (*input.Interval < 5 || *input.Interval > 1440) {
		writeError(w, http.StatusBadRequest, "检查间隔需要在 5 到 1440 分钟之间")
		return
	}
	v, err := a.Store.UpdateSettings(r.Context(), func(v *store.Settings) error {
		if input.Enabled != nil {
			v.MonitorEnabled = *input.Enabled
		}
		if input.Interval != nil {
			v.MonitorInterval = *input.Interval
		}
		return nil
	})
	if a.storeError(w, r, err, "") {
		return
	}
	writeJSON(w, http.StatusOK, adminapi.Monitor{Enabled: v.MonitorEnabled, Interval: v.MonitorInterval})
}

func (a *Admin) monitorStatus(w http.ResponseWriter, _ *http.Request, _ *session) {
	a.monitor.mu.Lock()
	defer a.monitor.mu.Unlock()
	writeJSON(w, http.StatusOK, adminapi.MonitorStatus{Checking: a.monitor.checking, LastCheckAt: a.monitor.last,
		CheckCount: a.monitor.checks, ErrorCount: a.monitor.errors})
}

func (a *Admin) checkNow(w http.ResponseWriter, r *http.Request, _ *session) {
	ctx, cancel := context.WithTimeout(r.Context(), 100*time.Second)
	defer cancel()
	switch err := a.runCheck(ctx); {
	case errors.Is(err, errCheckRunning):
		writeError(w, http.StatusConflict, "已有检查正在进行")
	case err != nil:
		a.internalError(w, r, err)
	default:
		w.WriteHeader(http.StatusNoContent)
	}
}

func (a *Admin) monitorEvents(w http.ResponseWriter, r *http.Request, _ *session) {
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	offset, _ := strconv.Atoi(r.URL.Query().Get("offset"))
	if limit <= 0 || limit > store.MonitorEventLimit {
		limit = 100
	}
	events, err := a.Store.MonitorEvents(r.Context(), limit, max(offset, 0))
	if a.storeError(w, r, err, "") {
		return
	}
	out := make([]adminapi.MonitorEvent, len(events))
	for i, e := range events {
		out[i] = adminapi.MonitorEvent{ID: e.ID, At: e.At, Type: e.Type, AccountID: e.AccountID,
			Platform: adminapi.Platform(e.Platform), Note: e.Note, Success: e.Success, TotalChecked: e.TotalChecked, Errors: e.Errors}
	}
	writeJSON(w, http.StatusOK, out)
}
