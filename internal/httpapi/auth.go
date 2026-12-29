package httpapi

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"strings"

	"github.com/go-chi/chi/v5/middleware"

	"github.com/mhrstv/uhms/internal/auth"
)

type sessionKey struct{}

func currentSession(r *http.Request) auth.Session {
	session, _ := r.Context().Value(sessionKey{}).(auth.Session)
	return session
}

func requireAdmin(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !currentSession(r).IsAdmin() {
			forbidden(w, r)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func forbidden(w http.ResponseWriter, r *http.Request) {
	writeError(w, r, http.StatusForbidden, "forbidden", "You do not have permission to perform this action.")
}

func bearerToken(header http.Header) (string, bool) {
	values := header.Values("Authorization")
	if len(values) != 1 {
		return "", false
	}
	scheme, token, ok := strings.Cut(values[0], " ")
	token = strings.TrimLeft(token, " ")
	if !ok || !strings.EqualFold(scheme, "Bearer") || token == "" || strings.ContainsAny(token, " \t\r\n,") {
		return "", false
	}
	return token, true
}

func (deps Dependencies) requireAuth(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, ok := bearerToken(r.Header)
		if !ok {
			unauthorized(w, r, "Bearer")
			return
		}
		session, err := deps.Authenticate(r.Context(), raw)
		if err != nil {
			sessionError(w, r, err)
			return
		}
		ctx := context.WithValue(r.Context(), sessionKey{}, session)
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

func (deps Dependencies) logout(w http.ResponseWriter, r *http.Request) {
	session, ok := r.Context().Value(sessionKey{}).(auth.Session)
	if !ok {
		unauthorized(w, r, "Bearer")
		return
	}
	if err := deps.Logout(r.Context(), session); err != nil {
		sessionError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func unauthorized(w http.ResponseWriter, r *http.Request, challenge string) {
	w.Header().Set("WWW-Authenticate", challenge)
	writeError(w, r, http.StatusUnauthorized, "unauthorized", "A valid bearer token is required.")
}

func sessionError(w http.ResponseWriter, r *http.Request, err error) {
	if errors.Is(err, auth.ErrInvalidToken) {
		unauthorized(w, r, `Bearer error="invalid_token"`)
		return
	}
	slog.ErrorContext(r.Context(), "session operation failed", "request_id", middleware.GetReqID(r.Context()), "error", err)
	writeError(w, r, http.StatusInternalServerError, "internal_error", "An unexpected error occurred.")
}
