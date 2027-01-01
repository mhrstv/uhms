package httpapi

import (
	"context"
	"log/slog"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
	"github.com/prometheus/client_golang/prometheus/promhttp"

	"github.com/mhrstv/uhms/internal/auth"
	"github.com/mhrstv/uhms/internal/channel"
	"github.com/mhrstv/uhms/internal/incident"
	"github.com/mhrstv/uhms/internal/monitor"
	"github.com/mhrstv/uhms/internal/user"
)

type UserService interface {
	Register(context.Context, user.Registration) (user.User, error)
	Create(context.Context, auth.Session, user.Registration, string) (user.User, error)
	List(context.Context, auth.Session, user.Filter) ([]user.User, int64, error)
	Get(context.Context, auth.Session, int64) (user.User, error)
	Update(context.Context, auth.Session, int64, user.Update) (user.User, error)
	Delete(context.Context, auth.Session, int64) error
}

type MonitorService interface {
	Create(context.Context, auth.Session, monitor.Changes) (monitor.Monitor, error)
	List(context.Context, auth.Session, int, int) ([]monitor.Monitor, int64, error)
	Get(context.Context, auth.Session, int64) (monitor.Monitor, error)
	ListChecks(context.Context, auth.Session, int64, int, int) ([]monitor.Check, int64, error)
	Stats(context.Context, auth.Session, int64, time.Duration) (monitor.Stats, error)
	Update(context.Context, auth.Session, int64, monitor.Changes) (monitor.Monitor, error)
	Delete(context.Context, auth.Session, int64) error
}

type IncidentService interface {
	List(context.Context, auth.Session, incident.Filter) ([]incident.Incident, int64, error)
	Get(context.Context, auth.Session, int64) (incident.Incident, error)
	Acknowledge(context.Context, auth.Session, int64) (incident.Incident, error)
}

type ChannelService interface {
	Create(context.Context, auth.Session, channel.Changes) (channel.AlertChannel, error)
	List(context.Context, auth.Session, int, int) ([]channel.AlertChannel, int64, error)
	Get(context.Context, auth.Session, int64) (channel.AlertChannel, error)
	Update(context.Context, auth.Session, int64, channel.Changes) (channel.AlertChannel, error)
	Delete(context.Context, auth.Session, int64) error
}

type Dependencies struct {
	PingDB       func(context.Context) error
	Users        UserService
	Monitors     MonitorService
	Incidents    IncidentService
	Channels     ChannelService
	Login        func(context.Context, string, string) (auth.Token, error)
	Authenticate func(context.Context, string) (auth.Session, error)
	Logout       func(context.Context, auth.Session) error
}

func NewRouter(deps Dependencies) *chi.Mux {
	r := chi.NewRouter()
	r.Use(middleware.RequestID, handleErrors)
	r.NotFound(func(w http.ResponseWriter, r *http.Request) {
		writeError(w, r, http.StatusNotFound, "not_found", "The requested endpoint does not exist.")
	})
	r.MethodNotAllowed(methodNotAllowed(r))
	registerOpenAPI(r)
	r.Post("/api/register", JSONHandler(deps.register))
	r.With(limitLogins).Post("/api/login", JSONHandler(deps.login))
	r.Group(func(r chi.Router) {
		r.Use(deps.requireAuth)
		r.Post("/api/logout", deps.logout)
		r.With(requireAdmin).Get("/api/users", deps.listUsers)
		r.With(requireAdmin).Post("/api/users", JSONHandler(deps.createUser))
		r.Get("/api/users/{userId}", deps.getUser)
		r.Put("/api/users/{userId}", JSONHandler(deps.updateUser))
		r.Delete("/api/users/{userId}", deps.deleteUser)
		r.Get("/api/monitors", deps.listMonitors)
		r.Post("/api/monitors", JSONHandler(deps.createMonitor))
		r.Get("/api/monitors/{monitorId}", deps.getMonitor)
		r.Get("/api/monitors/{monitorId}/checks", deps.listChecks)
		r.Get("/api/monitors/{monitorId}/stats", deps.monitorStats)
		r.Put("/api/monitors/{monitorId}", JSONHandler(deps.updateMonitor))
		r.Delete("/api/monitors/{monitorId}", deps.deleteMonitor)
		r.Get("/api/incidents", deps.listIncidents)
		r.Get("/api/incidents/{incidentId}", deps.getIncident)
		r.Put("/api/incidents/{incidentId}", JSONHandler(deps.acknowledgeIncident))
		r.Get("/api/channels", deps.listChannels)
		r.Post("/api/channels", JSONHandler(deps.createChannel))
		r.Get("/api/channels/{channelId}", deps.getChannel)
		r.Put("/api/channels/{channelId}", JSONHandler(deps.updateChannel))
		r.Delete("/api/channels/{channelId}", deps.deleteChannel)
	})
	r.Get("/healthz", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	})
	r.Get("/readyz", func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
		defer cancel()
		if err := deps.PingDB(ctx); err != nil {
			slog.WarnContext(ctx, "database probe failed", "request_id", middleware.GetReqID(ctx), "error", err)
			writeError(w, r, http.StatusServiceUnavailable, "database_unavailable", "The database is temporarily unavailable.")
			return
		}
		w.WriteHeader(http.StatusOK)
	})
	r.Method(http.MethodGet, "/metrics", promhttp.Handler())
	return r
}
