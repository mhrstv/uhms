package checker

import (
	"errors"
	"time"

	"gorm.io/gorm"

	"github.com/mhrstv/uhms/internal/monitor"
)

func transition(status string, failures int, result string, threshold int) (string, int) {
	if result == "up" {
		return "up", 0
	}
	failures++
	if failures >= threshold {
		status = "down"
	}
	return status, failures
}

type incident struct {
	ID        int64
	MonitorID int64
	StartedAt time.Time
	Cause     string
}

func updateIncident(tx *gorm.DB, row monitor.Check, status string) (int64, string, error) {
	var open incident
	err := tx.Where("monitor_id = ? AND resolved_at IS NULL", row.MonitorID).Take(&open).Error
	if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
		return 0, "", err
	}
	if status == "down" && open.ID == 0 {
		open = incident{MonitorID: row.MonitorID, StartedAt: row.CheckedAt, Cause: "check failed"}
		if row.Error != nil {
			open.Cause = *row.Error
		}
		if err := tx.Create(&open).Error; err != nil {
			return 0, "", err
		}
		return open.ID, "incident_opened", nil
	}
	if status == "up" && open.ID != 0 {
		err := tx.Exec("UPDATE incidents SET resolved_at = ? WHERE id = ?", row.CheckedAt, open.ID).Error
		return open.ID, "incident_resolved", err
	}
	return 0, "", nil
}
