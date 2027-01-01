package monitor

import (
	"cmp"
	"time"

	"github.com/mhrstv/uhms/internal/target"
)

type Monitor struct {
	ID                  int64
	OwnerID             int64
	Name                string
	Type                string
	Target              string
	Method              *string
	ExpectedStatus      *int
	IntervalSeconds     int
	TimeoutMS           int
	Enabled             bool
	IsPublic            bool
	CurrentStatus       string
	ConsecutiveFailures int
	NextCheckAt         *time.Time
	LockedUntil         *time.Time
	CreatedAt           time.Time
	UpdatedAt           time.Time
}

type Changes struct {
	Name            *string
	Type            *string
	Target          *string
	Method          *string
	ExpectedStatus  *int
	IntervalSeconds *int
	TimeoutMS       *int
	Enabled         *bool
	IsPublic        *bool
}

type InvalidField struct {
	Field string
	Rule  string
}

func (e *InvalidField) Error() string {
	return e.Field + " failed " + e.Rule
}

func valueOr[T any](value *T, fallback T) T {
	if value == nil {
		return fallback
	}
	return *value
}

func (m Monitor) withChanges(input Changes, now time.Time) (Monitor, error) {
	next := m
	next.Name = valueOr(input.Name, m.Name)
	next.Type = valueOr(input.Type, m.Type)
	next.Target = valueOr(input.Target, m.Target)
	next.Enabled = valueOr(input.Enabled, m.Enabled)
	next.IsPublic = valueOr(input.IsPublic, m.IsPublic)
	next.IntervalSeconds = valueOr(input.IntervalSeconds, m.IntervalSeconds)
	next.TimeoutMS = valueOr(input.TimeoutMS, m.TimeoutMS)
	if m.ID == 0 && input.TimeoutMS == nil {
		next.TimeoutMS = min(5000, next.IntervalSeconds*1000)
	}
	if next.TimeoutMS > next.IntervalSeconds*1000 {
		return Monitor{}, &InvalidField{"timeout_ms", "within_interval"}
	}
	switch next.Type {
	case "http":
		if !target.ValidHTTP(next.Target) {
			return Monitor{}, &InvalidField{"target", "http_url"}
		}
		next.Method = cmp.Or(input.Method, m.Method, new("GET"))
		next.ExpectedStatus = cmp.Or(input.ExpectedStatus, m.ExpectedStatus, new(200))
	case "tcp":
		if !target.ValidTCP(next.Target) {
			return Monitor{}, &InvalidField{"target", "host_port"}
		}
		if input.Method != nil {
			return Monitor{}, &InvalidField{"method", "http_only"}
		}
		if input.ExpectedStatus != nil {
			return Monitor{}, &InvalidField{"expected_status", "http_only"}
		}
		next.Method, next.ExpectedStatus = nil, nil
	default:
		return Monitor{}, &InvalidField{"type", "oneof"}
	}
	probeChanged := next.Type != m.Type || next.Target != m.Target || next.TimeoutMS != m.TimeoutMS ||
		valueOr(next.Method, "") != valueOr(m.Method, "") || valueOr(next.ExpectedStatus, 0) != valueOr(m.ExpectedStatus, 0)
	if probeChanged {
		next.CurrentStatus = "unknown"
		next.ConsecutiveFailures = 0
	}
	if probeChanged || next.Enabled != m.Enabled || next.IntervalSeconds != m.IntervalSeconds {
		next.LockedUntil = nil
		next.NextCheckAt = nil
		if next.Enabled {
			next.NextCheckAt = &now
		}
	}
	return next, nil
}
