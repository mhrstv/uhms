package incident

import "time"

type Incident struct {
	ID             int64
	MonitorID      int64
	StartedAt      time.Time
	ResolvedAt     *time.Time
	Cause          string
	AcknowledgedBy *int64
}

func (i Incident) Status() string {
	if i.ResolvedAt == nil {
		return "open"
	}
	return "resolved"
}

type Filter struct {
	Status       string
	MonitorID    int64
	Acknowledged *bool
	From         *time.Time
	To           *time.Time
	Page         int
	PageSize     int
}
