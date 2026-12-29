package user

import (
	"context"

	"github.com/mhrstv/uhms/internal/auth"
)

type Filter struct {
	Name     string
	Email    string
	Role     string
	Page     int
	PageSize int
}

func (s *Service) List(ctx context.Context, actor auth.Session, filter Filter) ([]User, int64, error) {
	if !actor.IsAdmin() {
		return nil, 0, auth.ErrForbidden
	}
	query := s.db.WithContext(ctx).Model(&User{})
	if filter.Name != "" {
		query = query.Where("LOCATE(?, CONCAT(first_name, ' ', last_name)) > 0", filter.Name)
	}
	if filter.Email != "" {
		query = query.Where("LOCATE(?, email) > 0", filter.Email)
	}
	if filter.Role != "" {
		query = query.Where("role = ?", filter.Role)
	}
	var total int64
	if err := query.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	var users []User
	err := query.Select(profileColumns).Order("id ASC").
		Limit(filter.PageSize).Offset((filter.Page - 1) * filter.PageSize).Find(&users).Error
	return users, total, err
}
