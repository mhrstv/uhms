package monitor

import (
	"context"
	"errors"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/mhrstv/uhms/internal/auth"
)

var ErrNotFound = errors.New("monitor not found")

type Service struct {
	db *gorm.DB
}

func NewService(db *gorm.DB) *Service {
	return &Service{db: db}
}

func (s *Service) Create(ctx context.Context, actor auth.Session, input Changes) (Monitor, error) {
	if !actor.CanManage(actor.UserID) {
		return Monitor{}, auth.ErrForbidden
	}
	initial := Monitor{OwnerID: actor.UserID, Enabled: true, IntervalSeconds: 60}
	entry, err := initial.withChanges(input, s.db.NowFunc())
	if err != nil {
		return Monitor{}, err
	}
	if err := s.db.WithContext(ctx).Create(&entry).Error; err != nil {
		return Monitor{}, err
	}
	return entry, nil
}

func (s *Service) List(ctx context.Context, actor auth.Session, page, pageSize int) ([]Monitor, int64, error) {
	if !actor.CanManage(actor.UserID) {
		return nil, 0, auth.ErrForbidden
	}
	query := s.db.WithContext(ctx).Model(&Monitor{})
	if !actor.IsAdmin() {
		query = query.Where("owner_id = ?", actor.UserID)
	}
	var total int64
	if err := query.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	var entries []Monitor
	err := query.Order("id ASC").Offset((page - 1) * pageSize).Limit(pageSize).Find(&entries).Error
	return entries, total, err
}

func find(db *gorm.DB, actor auth.Session, id int64) (Monitor, error) {
	var entry Monitor
	err := db.Take(&entry, id).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return Monitor{}, ErrNotFound
	}
	if err != nil {
		return Monitor{}, err
	}
	if !actor.CanManage(entry.OwnerID) {
		return Monitor{}, auth.ErrForbidden
	}
	return entry, nil
}

func (s *Service) Get(ctx context.Context, actor auth.Session, id int64) (Monitor, error) {
	return find(s.db.WithContext(ctx), actor, id)
}

func (s *Service) Update(ctx context.Context, actor auth.Session, id int64, input Changes) (Monitor, error) {
	var result Monitor
	err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		current, err := find(tx.Clauses(clause.Locking{Strength: "UPDATE"}), actor, id)
		if err != nil {
			return err
		}
		result, err = current.withChanges(input, tx.NowFunc())
		if err != nil {
			return err
		}
		return tx.Model(&result).Select("*").Omit("id", "owner_id", "created_at").Updates(&result).Error
	})
	if err != nil {
		return Monitor{}, err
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
