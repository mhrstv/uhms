package httpapi

import (
	"errors"
	"log/slog"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5/middleware"

	"github.com/mhrstv/uhms/internal/auth"
	"github.com/mhrstv/uhms/internal/incident"
)

type acknowledgeRequest struct {
	Acknowledged *bool `json:"acknowledged" validate:"required,eq=true"`
}

type incidentResponse struct {
	ID             int64      `json:"id"`
	MonitorID      int64      `json:"monitor_id"`
	Status         string     `json:"status"`
	StartedAt      time.Time  `json:"started_at"`
	ResolvedAt     *time.Time `json:"resolved_at"`
	Cause          string     `json:"cause"`
	Acknowledged   bool       `json:"acknowledged"`
	AcknowledgedBy *int64     `json:"acknowledged_by"`
}

type incidentListResponse struct {
	Incidents []incidentResponse `json:"incidents"`
	Page      int                `json:"page"`
	PageSize  int                `json:"page_size"`
	Total     int64              `json:"total"`
}

func describeIncident(entry incident.Incident) incidentResponse {
	return incidentResponse{
		ID: entry.ID, MonitorID: entry.MonitorID, Status: entry.Status(),
		StartedAt: entry.StartedAt, ResolvedAt: entry.ResolvedAt, Cause: entry.Cause,
		Acknowledged: entry.AcknowledgedBy != nil, AcknowledgedBy: entry.AcknowledgedBy,
	}
}

func (deps Dependencies) listIncidents(w http.ResponseWriter, r *http.Request) {
	filter, invalid := parseIncidentFilter(r.URL.RawQuery)
	if invalid != nil {
		validationError(w, r, *invalid)
		return
	}
	entries, total, err := deps.Incidents.List(r.Context(), currentSession(r), filter)
	if err != nil {
		incidentError(w, r, err)
		return
	}
	items := make([]incidentResponse, len(entries))
	for i, entry := range entries {
		items[i] = describeIncident(entry)
	}
	writeJSON(w, r, http.StatusOK, incidentListResponse{
		Incidents: items, Page: filter.Page, PageSize: filter.PageSize, Total: total,
	})
}

func (deps Dependencies) getIncident(w http.ResponseWriter, r *http.Request) {
	id, ok := resourceID(w, r, "incidentId")
	if !ok {
		return
	}
	entry, err := deps.Incidents.Get(r.Context(), currentSession(r), id)
	if err != nil {
		incidentError(w, r, err)
		return
	}
	writeJSON(w, r, http.StatusOK, describeIncident(entry))
}

func (deps Dependencies) acknowledgeIncident(w http.ResponseWriter, r *http.Request, _ acknowledgeRequest) {
	id, ok := resourceID(w, r, "incidentId")
	if !ok {
		return
	}
	entry, err := deps.Incidents.Acknowledge(r.Context(), currentSession(r), id)
	if err != nil {
		incidentError(w, r, err)
		return
	}
	writeJSON(w, r, http.StatusOK, describeIncident(entry))
}

func incidentError(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, auth.ErrForbidden):
		forbidden(w, r)
	case errors.Is(err, incident.ErrNotFound):
		writeError(w, r, http.StatusNotFound, "incident_not_found", "The requested incident does not exist.")
	default:
		slog.ErrorContext(r.Context(), "incident operation failed", "request_id", middleware.GetReqID(r.Context()), "error", err)
		writeError(w, r, http.StatusInternalServerError, "internal_error", "An unexpected error occurred.")
	}
}
