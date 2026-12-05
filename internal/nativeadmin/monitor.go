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

var (
	errCheckRunning   = errors.New("an account check is already running")
	errMonitorStopped = errors.New("the account monitor is not running")
)

// manualCheckTimeout bounds a check started from the admin; each account
// check has its own shorter timeout.
const (
	manualCheckTimeout = 15 * time.Minute
	monitorConcurrency = 4
)

// monitorState is in-memory progress of the periodic account check.
type monitorState struct {
	mu       sync.Mutex
	checking bool
	last     *int64
	checks   int
	errors   int
	// runCtx is RunMonitor's context while it runs; manual checks derive from
	// it so they stop at shutdown, and manual waits for them before RunMonitor returns.
	runCtx context.Context
	manual sync.WaitGroup
}

// RunMonitor checks accounts on the configured interval until ctx ends. It
// also hosts checks started with POST /admin/api/monitor/check.
func (a *Admin) RunMonitor(ctx context.Context) {
	a.monitor.mu.Lock()
	a.monitor.runCtx = ctx
	a.monitor.mu.Unlock()
	defer func() {
		a.monitor.mu.Lock()
		a.monitor.runCtx = nil
		a.monitor.mu.Unlock()
		a.monitor.manual.Wait()
	}()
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

// reserveCheck marks a check as running; the caller must then call check.
// Callers hold a.monitor.mu.
func (a *Admin) reserveCheck() error {
	if a.monitor.checking {
		return errCheckRunning
	}
	now := time.Now().UnixMilli()
	a.monitor.checking, a.monitor.last = true, &now
	a.monitor.checks++
	return nil
}

func (a *Admin) runCheck(ctx context.Context) error {
	a.monitor.mu.Lock()
	err := a.reserveCheck()
	a.monitor.mu.Unlock()
	if err != nil {
		return err
	}
	return a.check(ctx)
}

// startCheck reserves a check and runs it in the background, so status
// reports it as running before startCheck returns.
func (a *Admin) startCheck() error {
	a.monitor.mu.Lock()
	defer a.monitor.mu.Unlock()
	if a.monitor.runCtx == nil {
		return errMonitorStopped
	}
	if err := a.reserveCheck(); err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(a.monitor.runCtx, manualCheckTimeout)
	a.monitor.manual.Go(func() {
		defer cancel()
		if err := a.check(ctx); err != nil && !errors.Is(err, context.Canceled) {
			a.Logger.Warn("account check did not complete", "error", err)
		}
	})
	return nil
}

// check validates every active account; it ends the reservation made by reserveCheck.
func (a *Admin) check(ctx context.Context) error {
	defer func() {
		a.monitor.mu.Lock()
		a.monitor.checking = false
		a.monitor.mu.Unlock()
	}()

	accounts, err := a.Store.Accounts(ctx)
	if err != nil {
		return err
	}
	active := make([]store.Account, 0, len(accounts))
	for _, account := range accounts {
		if account.Active {
			active = append(active, account)
		}
	}
	type checkOutcome struct {
		event string
		err   error
	}
	outcomes := make([]checkOutcome, len(active))
	if len(active) > 0 {
		sem := make(chan struct{}, min(monitorConcurrency, len(active)))
		var wg sync.WaitGroup
		for i, account := range active {
			if err := ctx.Err(); err != nil {
				wg.Wait()
				return err
			}
			select {
			case sem <- struct{}{}:
			case <-ctx.Done():
				wg.Wait()
				return ctx.Err()
			}
			wg.Add(1)
			go func(idx int, acc store.Account) {
				defer wg.Done()
				defer func() { <-sem }()
				if ctx.Err() != nil {
					outcomes[idx] = checkOutcome{err: ctx.Err()}
					return
				}
				event, checkErr := a.checkStored(ctx, acc)
				outcomes[idx] = checkOutcome{event: event, err: checkErr}
			}(i, account)
		}
		wg.Wait()
		if err := ctx.Err(); err != nil {
			return err
		}
	}
	checked, failures := len(active), 0
	for i, outcome := range outcomes {
		if outcome.err != nil {
			failures++
			continue
		}
		if outcome.event == "" {
			continue
		}
		account := active[i]
		a.recordEvent(ctx, store.MonitorEvent{Type: outcome.event, AccountID: account.ID, Platform: account.Platform, Note: account.Note})
		if settings := a.Store.Settings(); settings.WebhookEnabled && settings.WebhookURL != "" {
			err := sendWebhook(ctx, webhookFrom(settings), notification{Title: "音源账号检查",
				Message: "平台 " + account.Platform + "，状态 " + outcome.event, Event: outcome.event, Priority: 4})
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
	// Nobody sees a background error, so a duplicate is recorded and logged instead.
	patch := store.AccountPatch{Check: check, IfCookie: &original, TolerateDuplicate: true}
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

func monitorEventDTO(e store.MonitorEvent) adminapi.MonitorEvent {
	return adminapi.MonitorEvent{ID: e.ID, At: e.At, Type: e.Type, AccountID: e.AccountID,
		Platform: adminapi.Platform(e.Platform), Note: e.Note, Success: e.Success, TotalChecked: e.TotalChecked, Errors: e.Errors}
}

func (a *Admin) currentMonitorStatus() adminapi.MonitorStatus {
	a.monitor.mu.Lock()
	defer a.monitor.mu.Unlock()
	return adminapi.MonitorStatus{Checking: a.monitor.checking, LastCheckAt: a.monitor.last,
		CheckCount: a.monitor.checks, ErrorCount: a.monitor.errors}
}

func (a *Admin) monitorStatus(w http.ResponseWriter, _ *http.Request, _ *session) {
	writeJSON(w, http.StatusOK, a.currentMonitorStatus())
}

// checkNow starts a check of every account and returns at once; the UI
// follows its progress through GET /admin/api/monitor/status.
func (a *Admin) checkNow(w http.ResponseWriter, r *http.Request, _ *session) {
	switch err := a.startCheck(); {
	case errors.Is(err, errCheckRunning):
		writeError(w, http.StatusConflict, "已有检查正在进行")
	case errors.Is(err, errMonitorStopped):
		writeError(w, http.StatusServiceUnavailable, "服务正在停止，请稍后重试")
	case err != nil:
		a.internalError(w, r, err)
	default:
		w.WriteHeader(http.StatusAccepted)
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
		out[i] = monitorEventDTO(e)
	}
	writeJSON(w, http.StatusOK, out)
}
