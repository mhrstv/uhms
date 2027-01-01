package incident

import (
	"context"
	"database/sql"
	"errors"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/mhrstv/uhms/internal/auth"
)

var ErrNotFound = errors.New("incident not found")

type Service struct {
	db *gorm.DB
}

func NewService(db *gorm.DB) *Service {
	return &Service{db: db}
}

func (s *Service) List(ctx context.Context, actor auth.Session, filter Filter) ([]Incident, int64, error) {
	if !actor.CanManage(actor.UserID) {
		return nil, 0, auth.ErrForbidden
	}
	var entries []Incident
	var total int64
	err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		query := tx.Model(&Incident{})
		if !actor.IsAdmin() {
			query = query.Joins("JOIN monitors ON monitors.id = incidents.monitor_id").
				Where("monitors.owner_id = ?", actor.UserID)
		}
		if filter.MonitorID != 0 {
			query = query.Where("incidents.monitor_id = ?", filter.MonitorID)
		}
		switch filter.Status {
		case "open":
			query = query.Where("incidents.resolved_at IS NULL")
		case "resolved":
			query = query.Where("incidents.resolved_at IS NOT NULL")
		}
		if filter.Acknowledged != nil {
			if *filter.Acknowledged {
				query = query.Where("incidents.acknowledged_by IS NOT NULL")
			} else {
				query = query.Where("incidents.acknowledged_by IS NULL")
			}
		}
		if filter.From != nil {
			query = query.Where("incidents.started_at >= ?", *filter.From)
		}
		if filter.To != nil {
			query = query.Where("incidents.started_at <= ?", *filter.To)
		}
		if err := query.Count(&total).Error; err != nil {
			return err
		}
		return query.Select("incidents.*").Order("incidents.started_at DESC, incidents.id DESC").
			Offset((filter.Page - 1) * filter.PageSize).Limit(filter.PageSize).Find(&entries).Error
	}, &sql.TxOptions{ReadOnly: true, Isolation: sql.LevelRepeatableRead})
	return entries, total, err
}

func find(db *gorm.DB, actor auth.Session, id int64) (Incident, error) {
	var row struct {
		Incident
		OwnerID int64
	}
	err := db.Model(&Incident{}).Select("incidents.*, monitors.owner_id").
		Joins("JOIN monitors ON monitors.id = incidents.monitor_id").
		Where("incidents.id = ?", id).Take(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return Incident{}, ErrNotFound
	}
	if err != nil {
		return Incident{}, err
	}
	if !actor.CanManage(row.OwnerID) {
		return Incident{}, auth.ErrForbidden
	}
	return row.Incident, nil
}

func (s *Service) Get(ctx context.Context, actor auth.Session, id int64) (Incident, error) {
	return find(s.db.WithContext(ctx), actor, id)
}

func (s *Service) Acknowledge(ctx context.Context, actor auth.Session, id int64) (Incident, error) {
	var entry Incident
	err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		lock := clause.Locking{Strength: "UPDATE", Table: clause.Table{Name: "incidents"}}
		var err error
		entry, err = find(tx.Clauses(lock), actor, id)
		if err != nil || entry.AcknowledgedBy != nil {
			return err
		}
		entry.AcknowledgedBy = &actor.UserID
		return tx.Model(&entry).UpdateColumn("acknowledged_by", actor.UserID).Error
	})
	if err != nil {
		return Incident{}, err
	}
	return entry, nil
}
