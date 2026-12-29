package checker

import (
	"context"
	"database/sql"
	"encoding/json/v2"
	"errors"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/mhrstv/uhms/internal/monitor"
)

type job struct {
	monitor.Monitor
	ClaimedAt time.Time
}

type store struct {
	db        *gorm.DB
	threshold int
}

func (s store) claim(ctx context.Context) (*job, error) {
	var claimed *job
	err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var entry job
		query := tx.Raw(`
			SELECT monitors.*, UTC_TIMESTAMP(6) AS claimed_at
			FROM monitors
			WHERE enabled = 1 AND next_check_at <= UTC_TIMESTAMP(6)
			AND (locked_until IS NULL OR locked_until <= UTC_TIMESTAMP(6))
			ORDER BY next_check_at, id
			LIMIT 1 FOR UPDATE SKIP LOCKED`).Scan(&entry)
		if query.Error != nil || query.RowsAffected == 0 {
			return query.Error
		}
		until := entry.ClaimedAt.Add(time.Duration(entry.TimeoutMS)*time.Millisecond + 10*time.Second)
		entry.LockedUntil = &until
		claimed = &entry
		return tx.Exec("UPDATE monitors SET locked_until = ?, updated_at = updated_at WHERE id = ?", until, entry.ID).Error
	}, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
	if err != nil {
		return nil, err
	}
	return claimed, nil
}

func (s store) release(ctx context.Context, entry job) error {
	return s.db.WithContext(ctx).Exec(`
		UPDATE monitors SET locked_until = NULL, updated_at = updated_at
		WHERE id = ? AND locked_until = ?`, entry.ID, entry.LockedUntil).Error
}

type check struct {
	ID             int64
	MonitorID      int64
	Status         string
	StatusCode     *int
	ResponseTimeMS int64
	Error          *string
	CheckedAt      time.Time
}

type event struct {
	Type      string
	MonitorID int64
	OwnerID   int64
	IsPublic  bool
	Payload   string
}

type eventPayload struct {
	CheckID        int64     `json:"check_id"`
	Status         string    `json:"status"`
	CurrentStatus  string    `json:"current_status"`
	StatusCode     *int      `json:"status_code,omitempty"`
	ResponseTimeMS int64     `json:"response_time_ms"`
	Error          *string   `json:"error,omitempty"`
	CheckedAt      time.Time `json:"checked_at"`
	IncidentID     int64     `json:"incident_id,omitzero"`
}

func (s store) complete(ctx context.Context, entry job, result Result) (bool, error) {
	saved := false
	err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var current monitor.Monitor
		err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
			Where("id = ? AND enabled = 1 AND locked_until = ? AND locked_until > UTC_TIMESTAMP(6)", entry.ID, entry.LockedUntil).
			Take(&current).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil
		}
		if err != nil {
			return err
		}
		row := check{
			MonitorID: current.ID, Status: result.Status, StatusCode: result.StatusCode,
			ResponseTimeMS: result.Duration.Milliseconds(), Error: result.Error, CheckedAt: entry.ClaimedAt,
		}
		if err := tx.Create(&row).Error; err != nil {
			return err
		}
		status, failures := transition(current.CurrentStatus, current.ConsecutiveFailures, result.Status, s.threshold)
		err = tx.Exec(`
			UPDATE monitors SET current_status = ?, consecutive_failures = ?, locked_until = NULL,
				next_check_at = GREATEST(TIMESTAMPADD(SECOND, interval_seconds, ?), UTC_TIMESTAMP(6))
			WHERE id = ?`, status, failures, entry.ClaimedAt, current.ID).Error
		if err != nil {
			return err
		}
		types := []string{"check_completed"}
		payload := eventPayload{
			CheckID: row.ID, Status: row.Status, CurrentStatus: status, StatusCode: row.StatusCode,
			ResponseTimeMS: row.ResponseTimeMS, Error: row.Error, CheckedAt: row.CheckedAt,
		}
		if status != current.CurrentStatus {
			types = append(types, "monitor_"+status)
			id, change, err := updateIncident(tx, row, status)
			if err != nil {
				return err
			}
			if change != "" {
				types = append(types, change)
				payload.IncidentID = id
			}
		}
		data, err := json.Marshal(payload)
		if err != nil {
			return err
		}
		events := make([]event, 0, len(types))
		for _, kind := range types {
			events = append(events, event{Type: kind, MonitorID: current.ID, OwnerID: current.OwnerID,
				IsPublic: current.IsPublic, Payload: string(data)})
		}
		if err := tx.Create(&events).Error; err != nil {
			return err
		}
		saved = true
		return nil
	})
	return saved && err == nil, err
}
