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
	"github.com/mhrstv/uhms/internal/user"
)

type Dependencies struct {
	PingDB       func(context.Context) error
	RegisterUser func(context.Context, user.Registration) (user.User, error)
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
