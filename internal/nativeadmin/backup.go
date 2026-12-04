package nativeadmin

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"time"

	"github.com/nova1751/openmusic-meting-api-go/internal/adminapi"
)

const (
	backupsKept  = 7
	backupLayout = "2006-01-02T15-04-05.000"
)

// requestBackup asks RunBackups for a snapshot soon; requests made while one
// is pending are merged.
func (a *Admin) requestBackup() {
	select {
	case a.backups <- struct{}{}:
	default:
	}
}

// RunBackups snapshots the database at startup, after credential changes and
// shortly after each local midnight, until ctx ends.
func (a *Admin) RunBackups(ctx context.Context) {
	a.requestBackup()
	for {
		now := time.Now()
		midnight := time.Date(now.Year(), now.Month(), now.Day()+1, 0, 0, 5, 0, now.Location())
		timer := time.NewTimer(time.Until(midnight))
		select {
		case <-ctx.Done():
			timer.Stop()
			return
		case <-timer.C:
		case <-a.backups:
			timer.Stop()
		}
		if !a.Store.Settings().BackupEnabled {
			continue
		}
		if err := a.backup(ctx); err != nil && !errors.Is(err, context.Canceled) {
			a.Logger.Warn("database backup failed", "error", err)
		}
	}
}

// backup writes backups/<time>/meting.db, plus a copy of the credential key
// when it lives in the data directory, and keeps the newest seven.
func (a *Admin) backup(ctx context.Context) error {
	a.backupMu.Lock()
	defer a.backupMu.Unlock()

	root := filepath.Join(a.DataDir, "backups")
	if err := os.MkdirAll(root, 0o700); err != nil {
		return err
	}
	stage, err := os.MkdirTemp(root, ".snapshot-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(stage)
	if err := a.Store.Backup(ctx, filepath.Join(stage, "meting.db")); err != nil {
		return fmt.Errorf("snapshot database: %w", err)
	}
	if a.backupKey != "" {
		if err := copyFile(a.backupKey, filepath.Join(stage, filepath.Base(a.backupKey))); err != nil {
			return fmt.Errorf("copy credential key: %w", err)
		}
	}
	ts := time.Now()
	dest := filepath.Join(root, ts.Format(backupLayout))
	for {
		if _, err := os.Stat(dest); errors.Is(err, os.ErrNotExist) {
			break
		}
		ts = ts.Add(time.Millisecond)
		dest = filepath.Join(root, ts.Format(backupLayout))
	}
	if err := os.Rename(stage, dest); err != nil {
		return err
	}
	return pruneBackups(root)
}

func (a *Admin) readBackupStatus() (adminapi.BackupStatus, error) {
	status := adminapi.BackupStatus{MaxKept: backupsKept, KeyInDir: a.backupKey != ""}
	entries, err := os.ReadDir(filepath.Join(a.DataDir, "backups"))
	if errors.Is(err, os.ErrNotExist) {
		return status, nil
	}
	if err != nil {
		return status, err
	}
	var latest time.Time
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		ts, err := time.ParseInLocation(backupLayout, entry.Name(), time.Local)
		if err != nil {
			continue
		}
		status.Count++
		if ts.After(latest) {
			latest = ts
		}
	}
	if !latest.IsZero() {
		ms := latest.UnixMilli()
		status.LatestAt = &ms
	}
	return status, nil
}

func (a *Admin) getBackupStatus(w http.ResponseWriter, r *http.Request, _ *session) {
	status, err := a.readBackupStatus()
	if err != nil {
		a.internalError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, status)
}

func (a *Admin) triggerBackup(w http.ResponseWriter, r *http.Request, _ *session) {
	if err := a.backup(r.Context()); err != nil {
		a.internalError(w, r, err)
		return
	}
	status, err := a.readBackupStatus()
	if err != nil {
		a.internalError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, status)
}

func pruneBackups(root string) error {
	entries, err := os.ReadDir(root)
	if err != nil {
		return err
	}
	var names []string
	for _, entry := range entries {
		if _, err := time.ParseInLocation(backupLayout, entry.Name(), time.Local); entry.IsDir() && err == nil {
			names = append(names, entry.Name())
		}
	}
	slices.Sort(names)
	for len(names) > backupsKept {
		if err := os.RemoveAll(filepath.Join(root, names[0])); err != nil {
			return err
		}
		names = names[1:]
	}
	return nil
}

func copyFile(source, destination string) error {
	in, err := os.Open(source)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(destination, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	_, err = io.Copy(out, io.LimitReader(in, 1<<20))
	if err == nil {
		err = out.Sync()
	}
	if closeErr := out.Close(); err == nil {
		err = closeErr
	}
	return err
}
