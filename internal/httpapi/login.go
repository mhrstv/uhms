package httpapi

import (
	"errors"
	"log/slog"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5/middleware"

	"github.com/mhrstv/uhms/internal/auth"
)

type loginRequest struct {
	Email    string `json:"email" validate:"required,max=255,email"`
	Password string `json:"password" validate:"required,maxbytes=72"`
}

func (req *loginRequest) normalize() {
	req.Email = normalizeEmail(req.Email)
}

type loginResponse struct {
	Token     string    `json:"token"`
	ExpiresAt time.Time `json:"expires_at"`
}

func (deps Dependencies) login(w http.ResponseWriter, r *http.Request, input loginRequest) {
	token, err := deps.Login(r.Context(), input.Email, input.Password)
	if errors.Is(err, auth.ErrInvalidCredentials) {
		writeError(w, r, http.StatusUnauthorized, "invalid_credentials", "The email or password is incorrect.")
		return
	}
	if err != nil {
		slog.ErrorContext(r.Context(), "login failed", "request_id", middleware.GetReqID(r.Context()), "error", err)
		writeError(w, r, http.StatusInternalServerError, "internal_error", "An unexpected error occurred.")
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, r, http.StatusOK, loginResponse{Token: token.Value, ExpiresAt: token.ExpiresAt})
}
