package monitor

import (
	"context"
	"database/sql"
	"math"
	"time"

	"gorm.io/gorm"

	"github.com/mhrstv/uhms/internal/auth"
)

type Check struct {
	ID             int64
	MonitorID      int64
	Status         string
	StatusCode     *int
	ResponseTimeMS int64
	Error          *string
	CheckedAt      time.Time
}

type Stats struct {
	TotalChecks           int64
	SuccessfulChecks      int64
	AverageResponseTimeMS *float64
}

func (s Stats) UptimePercentage() *float64 {
	if s.TotalChecks == 0 {
		return nil
	}
	return new(math.Round(10000*float64(s.SuccessfulChecks)/float64(s.TotalChecks)) / 100)
}

func (s *Service) readChecks(ctx context.Context, actor auth.Session, id int64, read func(*gorm.DB) error) error {
	return s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if _, err := find(tx.Select("id", "owner_id"), actor, id); err != nil {
			return err
		}
		return read(tx.Model(&Check{}).Where("monitor_id = ?", id))
	}, &sql.TxOptions{ReadOnly: true, Isolation: sql.LevelRepeatableRead})
}

func (s *Service) ListChecks(ctx context.Context, actor auth.Session, id int64, page, pageSize int) ([]Check, int64, error) {
	var entries []Check
	var total int64
	err := s.readChecks(ctx, actor, id, func(query *gorm.DB) error {
		if err := query.Count(&total).Error; err != nil {
			return err
		}
		return query.Order("checked_at DESC, id DESC").Offset((page - 1) * pageSize).Limit(pageSize).Find(&entries).Error
	})
	return entries, total, err
}

func (s *Service) Stats(ctx context.Context, actor auth.Session, id int64, window time.Duration) (Stats, error) {
	var stats Stats
	err := s.readChecks(ctx, actor, id, func(query *gorm.DB) error {
		now := query.NowFunc()
		return query.Where("checked_at BETWEEN ? AND ?", now.Add(-window), now).
			Select(`COUNT(*) AS total_checks,
				COUNT(CASE WHEN status = 'up' THEN 1 END) AS successful_checks,
				ROUND(AVG(response_time_ms), 2) AS average_response_time_ms`).
			Scan(&stats).Error
	})
	return stats, err
}
