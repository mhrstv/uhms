package httpapi

import (
	"errors"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/go-chi/chi/v5/middleware"

	"github.com/mhrstv/uhms/internal/auth"
	"github.com/mhrstv/uhms/internal/monitor"
)

type monitorRequest struct {
	Name            *string `json:"name" validate:"omitnil,notblank,max=150"`
	Type            *string `json:"type" validate:"omitnil,oneof=http tcp"`
	Target          *string `json:"target" validate:"omitnil,notblank,max=512"`
	Method          *string `json:"method" validate:"omitnil,oneof=GET HEAD POST PUT PATCH DELETE OPTIONS"`
	ExpectedStatus  *int    `json:"expected_status" validate:"omitnil,min=100,max=599"`
	IntervalSeconds *int    `json:"interval_seconds" validate:"omitnil,min=1,max=86400"`
	TimeoutMS       *int    `json:"timeout_ms" validate:"omitnil,min=1,max=86400000"`
	Enabled         *bool   `json:"enabled"`
	IsPublic        *bool   `json:"is_public"`
}

func (req *monitorRequest) normalize() {
	if req.Name != nil {
		*req.Name = strings.TrimSpace(*req.Name)
	}
	if req.Type != nil {
		*req.Type = strings.ToLower(strings.TrimSpace(*req.Type))
	}
	if req.Target != nil {
		*req.Target = strings.TrimSpace(*req.Target)
	}
	if req.Method != nil {
		*req.Method = strings.ToUpper(strings.TrimSpace(*req.Method))
	}
}

type monitorResponse struct {
	ID                  int64      `json:"id"`
	OwnerID             int64      `json:"owner_id"`
	Name                string     `json:"name"`
	Type                string     `json:"type"`
	Target              string     `json:"target"`
	Method              *string    `json:"method,omitempty"`
	ExpectedStatus      *int       `json:"expected_status,omitempty"`
	IntervalSeconds     int        `json:"interval_seconds"`
	TimeoutMS           int        `json:"timeout_ms"`
	Enabled             bool       `json:"enabled"`
	IsPublic            bool       `json:"is_public"`
	CurrentStatus       string     `json:"current_status"`
	ConsecutiveFailures int        `json:"consecutive_failures"`
	NextCheckAt         *time.Time `json:"next_check_at"`
	LockedUntil         *time.Time `json:"-"`
	CreatedAt           time.Time  `json:"created_at"`
	UpdatedAt           time.Time  `json:"updated_at"`
}

type monitorListResponse struct {
	Monitors []monitorResponse `json:"monitors"`
	Page     int               `json:"page"`
	PageSize int               `json:"page_size"`
	Total    int64             `json:"total"`
}

func (deps Dependencies) createMonitor(w http.ResponseWriter, r *http.Request, input monitorRequest) {
	var missing []fieldError
	if input.Name == nil {
		missing = append(missing, fieldError{Field: "name", Rule: "required"})
	}
	if input.Type == nil {
		missing = append(missing, fieldError{Field: "type", Rule: "required"})
	}
	if input.Target == nil {
		missing = append(missing, fieldError{Field: "target", Rule: "required"})
	}
	if len(missing) != 0 {
		validationError(w, r, missing...)
		return
	}
	entry, err := deps.Monitors.Create(r.Context(), currentSession(r), monitor.Changes(input))
	if err != nil {
		monitorError(w, r, err)
		return
	}
	writeJSON(w, r, http.StatusCreated, monitorResponse(entry))
}

func (deps Dependencies) listMonitors(w http.ResponseWriter, r *http.Request) {
	page, filters, invalid := parseListQuery(r.URL.RawQuery)
	if invalid != nil {
		validationError(w, r, *invalid)
		return
	}
	if len(filters) != 0 {
		validationError(w, r, fieldError{Field: "query", Rule: "unknown_field"})
		return
	}
	entries, total, err := deps.Monitors.List(r.Context(), currentSession(r), page.Number, page.Size)
	if err != nil {
		monitorError(w, r, err)
		return
	}
	items := make([]monitorResponse, len(entries))
	for i, entry := range entries {
		items[i] = monitorResponse(entry)
	}
	writeJSON(w, r, http.StatusOK, monitorListResponse{Monitors: items, Page: page.Number, PageSize: page.Size, Total: total})
}

func (deps Dependencies) getMonitor(w http.ResponseWriter, r *http.Request) {
	id, ok := resourceID(w, r, "monitorId")
	if !ok {
		return
	}
	entry, err := deps.Monitors.Get(r.Context(), currentSession(r), id)
	if err != nil {
		monitorError(w, r, err)
		return
	}
	writeJSON(w, r, http.StatusOK, monitorResponse(entry))
}

func (deps Dependencies) updateMonitor(w http.ResponseWriter, r *http.Request, input monitorRequest) {
	id, ok := resourceID(w, r, "monitorId")
	if !ok {
		return
	}
	if input == (monitorRequest{}) {
		validationError(w, r, fieldError{Field: "body", Rule: "required"})
		return
	}
	entry, err := deps.Monitors.Update(r.Context(), currentSession(r), id, monitor.Changes(input))
	if err != nil {
		monitorError(w, r, err)
		return
	}
	writeJSON(w, r, http.StatusOK, monitorResponse(entry))
}

func (deps Dependencies) deleteMonitor(w http.ResponseWriter, r *http.Request) {
	id, ok := resourceID(w, r, "monitorId")
	if !ok {
		return
	}
	if err := deps.Monitors.Delete(r.Context(), currentSession(r), id); err != nil {
		monitorError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func monitorError(w http.ResponseWriter, r *http.Request, err error) {
	var invalid *monitor.InvalidField
	switch {
	case errors.As(err, &invalid):
		validationError(w, r, fieldError{Field: invalid.Field, Rule: invalid.Rule})
	case errors.Is(err, auth.ErrForbidden):
		forbidden(w, r)
	case errors.Is(err, monitor.ErrNotFound):
		writeError(w, r, http.StatusNotFound, "monitor_not_found", "The requested monitor does not exist.")
	default:
		slog.ErrorContext(r.Context(), "monitor operation failed", "request_id", middleware.GetReqID(r.Context()), "error", err)
		writeError(w, r, http.StatusInternalServerError, "internal_error", "An unexpected error occurred.")
	}
}
