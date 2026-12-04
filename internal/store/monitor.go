package store

import (
	"context"
	"database/sql"
)

// MonitorEventLimit is how many monitoring events are kept.
const MonitorEventLimit = 500

type MonitorEvent struct {
	ID           int64
	At           int64
	Type         string
	AccountID    string
	Platform     string
	Note         string
	Success      *bool
	TotalChecked *int
	Errors       *int
}

// AddMonitorEvent appends an event and drops the oldest beyond MonitorEventLimit.
func (s *Store) AddMonitorEvent(ctx context.Context, e MonitorEvent) error {
	if e.At == 0 {
		e.At = s.millis()
	}
	var success *int
	if e.Success != nil {
		v := boolInt(*e.Success)
		success = &v
	}
	return s.tx(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, `INSERT INTO monitor_events (at, type, account_id, platform, note, success, total_checked, errors)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?)`, e.At, e.Type, e.AccountID, e.Platform, e.Note, success, e.TotalChecked, e.Errors); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, `DELETE FROM monitor_events WHERE id <= (SELECT id FROM monitor_events ORDER BY id DESC LIMIT 1 OFFSET ?)`, MonitorEventLimit)
		return err
	})
}

// MonitorEvents lists events newest first.
func (s *Store) MonitorEvents(ctx context.Context, limit, offset int) ([]MonitorEvent, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id, at, type, account_id, platform, note, success, total_checked, errors
		FROM monitor_events ORDER BY id DESC LIMIT ? OFFSET ?`, limit, offset)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	events := []MonitorEvent{}
	for rows.Next() {
		var e MonitorEvent
		var success, total, errs sql.NullInt64
		if err := rows.Scan(&e.ID, &e.At, &e.Type, &e.AccountID, &e.Platform, &e.Note, &success, &total, &errs); err != nil {
			return nil, err
		}
		if success.Valid {
			v := success.Int64 == 1
			e.Success = &v
		}
		if total.Valid {
			v := int(total.Int64)
			e.TotalChecked = &v
		}
		if errs.Valid {
			v := int(errs.Int64)
			e.Errors = &v
		}
		events = append(events, e)
	}
	return events, rows.Err()
}
