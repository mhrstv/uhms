package httpapi

import (
	"net/http"
	"time"
)

type checkResponse struct {
	ID             int64     `json:"id"`
	MonitorID      int64     `json:"monitor_id"`
	Status         string    `json:"status"`
	StatusCode     *int      `json:"status_code"`
	ResponseTimeMS int64     `json:"response_time_ms"`
	Error          *string   `json:"error"`
	CheckedAt      time.Time `json:"checked_at"`
}

type checkListResponse struct {
	Checks   []checkResponse `json:"checks"`
	Page     int             `json:"page"`
	PageSize int             `json:"page_size"`
	Total    int64           `json:"total"`
}

type statsResponse struct {
	MonitorID             int64    `json:"monitor_id"`
	Range                 string   `json:"range"`
	TotalChecks           int64    `json:"total_checks"`
	SuccessfulChecks      int64    `json:"successful_checks"`
	FailedChecks          int64    `json:"failed_checks"`
	UptimePercentage      *float64 `json:"uptime_percentage"`
	AverageResponseTimeMS *float64 `json:"average_response_time_ms"`
}

func (deps Dependencies) listChecks(w http.ResponseWriter, r *http.Request) {
	id, ok := resourceID(w, r, "monitorId")
	if !ok {
		return
	}
	page, invalid := parsePagination(r.URL.RawQuery)
	if invalid != nil {
		validationError(w, r, *invalid)
		return
	}
	entries, total, err := deps.Monitors.ListChecks(r.Context(), currentSession(r), id, page.Number, page.Size)
	if err != nil {
		monitorError(w, r, err)
		return
	}
	items := make([]checkResponse, len(entries))
	for i, entry := range entries {
		items[i] = checkResponse(entry)
	}
	writeJSON(w, r, http.StatusOK, checkListResponse{Checks: items, Page: page.Number, PageSize: page.Size, Total: total})
}

func parseStatsRange(raw string) (string, time.Duration, *fieldError) {
	values, invalid := parseQuery(raw)
	if invalid != nil {
		return "", 0, invalid
	}
	if len(values) == 0 {
		return "24h", 24 * time.Hour, nil
	}
	if len(values) != 1 || !values.Has("range") {
		return "", 0, &fieldError{Field: "query", Rule: "unknown_field"}
	}
	name := values.Get("range")
	switch name {
	case "24h":
		return name, 24 * time.Hour, nil
	case "7d":
		return name, 7 * 24 * time.Hour, nil
	case "30d":
		return name, 30 * 24 * time.Hour, nil
	default:
		return "", 0, &fieldError{Field: "range", Rule: "oneof", Parameter: "24h 7d 30d"}
	}
}

func (deps Dependencies) monitorStats(w http.ResponseWriter, r *http.Request) {
	id, ok := resourceID(w, r, "monitorId")
	if !ok {
		return
	}
	name, window, invalid := parseStatsRange(r.URL.RawQuery)
	if invalid != nil {
		validationError(w, r, *invalid)
		return
	}
	stats, err := deps.Monitors.Stats(r.Context(), currentSession(r), id, window)
	if err != nil {
		monitorError(w, r, err)
		return
	}
	writeJSON(w, r, http.StatusOK, statsResponse{
		MonitorID: id, Range: name, TotalChecks: stats.TotalChecks,
		SuccessfulChecks: stats.SuccessfulChecks, FailedChecks: stats.TotalChecks - stats.SuccessfulChecks,
		UptimePercentage: stats.UptimePercentage(), AverageResponseTimeMS: stats.AverageResponseTimeMS,
	})
}
