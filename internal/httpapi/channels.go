package httpapi

import (
	"errors"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/go-chi/chi/v5/middleware"

	"github.com/mhrstv/uhms/internal/auth"
	"github.com/mhrstv/uhms/internal/channel"
)

type channelRequest struct {
	Type    *string `json:"type" validate:"omitnil,oneof=webhook"`
	URL     *string `json:"url" validate:"omitnil,notblank,max=512"`
	Enabled *bool   `json:"enabled"`
}

func (req *channelRequest) normalize() {
	if req.Type != nil {
		*req.Type = strings.ToLower(strings.TrimSpace(*req.Type))
	}
	if req.URL != nil {
		*req.URL = strings.TrimSpace(*req.URL)
	}
}

type channelResponse struct {
	ID        int64     `json:"id"`
	OwnerID   int64     `json:"owner_id"`
	Type      string    `json:"type"`
	URL       string    `json:"url"`
	Enabled   bool      `json:"enabled"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

type channelListResponse struct {
	Channels []channelResponse `json:"channels"`
	Page     int               `json:"page"`
	PageSize int               `json:"page_size"`
	Total    int64             `json:"total"`
}

func writeChannelJSON(w http.ResponseWriter, r *http.Request, status int, body any) {
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, r, status, body)
}

func (deps Dependencies) createChannel(w http.ResponseWriter, r *http.Request, input channelRequest) {
	if input.URL == nil {
		validationError(w, r, fieldError{Field: "url", Rule: "required"})
		return
	}
	entry, err := deps.Channels.Create(r.Context(), currentSession(r), channel.Changes{URL: input.URL, Enabled: input.Enabled})
	if err != nil {
		channelError(w, r, err)
		return
	}
	writeChannelJSON(w, r, http.StatusCreated, channelResponse(entry))
}

func (deps Dependencies) listChannels(w http.ResponseWriter, r *http.Request) {
	page, invalid := parsePagination(r.URL.RawQuery)
	if invalid != nil {
		validationError(w, r, *invalid)
		return
	}
	entries, total, err := deps.Channels.List(r.Context(), currentSession(r), page.Number, page.Size)
	if err != nil {
		channelError(w, r, err)
		return
	}
	items := make([]channelResponse, len(entries))
	for i, entry := range entries {
		items[i] = channelResponse(entry)
	}
	writeChannelJSON(w, r, http.StatusOK, channelListResponse{Channels: items, Page: page.Number, PageSize: page.Size, Total: total})
}

func (deps Dependencies) getChannel(w http.ResponseWriter, r *http.Request) {
	id, ok := resourceID(w, r, "channelId")
	if !ok {
		return
	}
	entry, err := deps.Channels.Get(r.Context(), currentSession(r), id)
	if err != nil {
		channelError(w, r, err)
		return
	}
	writeChannelJSON(w, r, http.StatusOK, channelResponse(entry))
}

func (deps Dependencies) updateChannel(w http.ResponseWriter, r *http.Request, input channelRequest) {
	id, ok := resourceID(w, r, "channelId")
	if !ok {
		return
	}
	if input.URL == nil && input.Enabled == nil {
		validationError(w, r, fieldError{Field: "body", Rule: "required"})
		return
	}
	entry, err := deps.Channels.Update(r.Context(), currentSession(r), id, channel.Changes{URL: input.URL, Enabled: input.Enabled})
	if err != nil {
		channelError(w, r, err)
		return
	}
	writeChannelJSON(w, r, http.StatusOK, channelResponse(entry))
}

func (deps Dependencies) deleteChannel(w http.ResponseWriter, r *http.Request) {
	id, ok := resourceID(w, r, "channelId")
	if !ok {
		return
	}
	if err := deps.Channels.Delete(r.Context(), currentSession(r), id); err != nil {
		channelError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func channelError(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, channel.ErrInvalidURL):
		validationError(w, r, fieldError{Field: "url", Rule: "http_url"})
	case errors.Is(err, auth.ErrForbidden):
		forbidden(w, r)
	case errors.Is(err, channel.ErrNotFound):
		writeError(w, r, http.StatusNotFound, "channel_not_found", "The requested alert channel does not exist.")
	default:
		slog.ErrorContext(r.Context(), "alert channel operation failed", "request_id", middleware.GetReqID(r.Context()))
		writeError(w, r, http.StatusInternalServerError, "internal_error", "An unexpected error occurred.")
	}
}
