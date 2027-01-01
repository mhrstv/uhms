package channel

import (
	"errors"
	"time"
	"unicode/utf8"

	"github.com/mhrstv/uhms/internal/target"
)

var ErrInvalidURL = errors.New("invalid webhook URL")

type AlertChannel struct {
	ID        int64
	OwnerID   int64
	Type      string
	URL       string
	Enabled   bool
	CreatedAt time.Time
	UpdatedAt time.Time
}

type Changes struct {
	URL     *string
	Enabled *bool
}

func (entry AlertChannel) withChanges(input Changes) (AlertChannel, error) {
	if input.URL != nil {
		entry.URL = *input.URL
	}
	if utf8.RuneCountInString(entry.URL) > 512 || !target.ValidHTTP(entry.URL) {
		return AlertChannel{}, ErrInvalidURL
	}
	if input.Enabled != nil {
		entry.Enabled = *input.Enabled
	}
	return entry, nil
}
