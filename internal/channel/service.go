package channel

import (
	"context"
	"database/sql"
	"errors"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/mhrstv/uhms/internal/auth"
)

var ErrNotFound = errors.New("alert channel not found")

type Service struct {
	db *gorm.DB
}

func NewService(db *gorm.DB) *Service {
	return &Service{db: db}
}

func (s *Service) Create(ctx context.Context, actor auth.Session, input Changes) (AlertChannel, error) {
	if !actor.CanManage(actor.UserID) {
		return AlertChannel{}, auth.ErrForbidden
	}
	initial := AlertChannel{OwnerID: actor.UserID, Type: "webhook", Enabled: true}
	entry, err := initial.withChanges(input)
	if err != nil {
		return AlertChannel{}, err
	}
	if err := s.db.WithContext(ctx).Create(&entry).Error; err != nil {
		return AlertChannel{}, err
	}
	return entry, nil
}

func (s *Service) List(ctx context.Context, actor auth.Session, page, pageSize int) ([]AlertChannel, int64, error) {
	if !actor.CanManage(actor.UserID) {
		return nil, 0, auth.ErrForbidden
	}
	var entries []AlertChannel
	var total int64
	err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		query := tx.Model(&AlertChannel{}).Where("owner_id = ?", actor.UserID)
		if err := query.Count(&total).Error; err != nil {
			return err
		}
		return query.Order("id ASC").Offset((page - 1) * pageSize).Limit(pageSize).Find(&entries).Error
	}, &sql.TxOptions{ReadOnly: true, Isolation: sql.LevelRepeatableRead})
	return entries, total, err
}

func find(db *gorm.DB, actor auth.Session, id int64) (AlertChannel, error) {
	var entry AlertChannel
	err := db.Take(&entry, id).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return AlertChannel{}, ErrNotFound
	}
	if err != nil {
		return AlertChannel{}, err
	}
	if entry.OwnerID != actor.UserID || !actor.CanManage(entry.OwnerID) {
		return AlertChannel{}, auth.ErrForbidden
	}
	return entry, nil
}

func (s *Service) Get(ctx context.Context, actor auth.Session, id int64) (AlertChannel, error) {
	return find(s.db.WithContext(ctx), actor, id)
}

func (s *Service) Update(ctx context.Context, actor auth.Session, id int64, input Changes) (AlertChannel, error) {
	var result AlertChannel
	err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		current, err := find(tx.Clauses(clause.Locking{Strength: "UPDATE"}), actor, id)
		if err != nil {
			return err
		}
		result, err = current.withChanges(input)
		if err != nil {
			return err
		}
		return tx.Model(&result).Select("url", "enabled", "updated_at").Updates(&result).Error
	})
	if err != nil {
		return AlertChannel{}, err
	}
	return result, nil
}

func (s *Service) Delete(ctx context.Context, actor auth.Session, id int64) error {
	return s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		entry, err := find(tx.Clauses(clause.Locking{Strength: "UPDATE"}), actor, id)
		if err != nil {
			return err
		}
		return tx.Delete(&entry).Error
	})
}
