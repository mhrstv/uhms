package httpapi

import (
	"errors"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/go-chi/chi/v5/middleware"

	"github.com/mhrstv/uhms/internal/user"
)

type registerRequest struct {
	Email     string `json:"email" validate:"required,max=255,email"`
	FirstName string `json:"first_name" validate:"required,max=100"`
	LastName  string `json:"last_name" validate:"required,max=100"`
	Password  string `json:"password" validate:"required,notblank,min=8,maxbytes=72"`
}

func (req *registerRequest) normalize() {
	req.Email = strings.ToLower(strings.TrimSpace(req.Email))
	req.FirstName = strings.TrimSpace(req.FirstName)
	req.LastName = strings.TrimSpace(req.LastName)
}

type userResponse struct {
	ID        int64     `json:"id"`
	Email     string    `json:"email"`
	FirstName string    `json:"first_name"`
	LastName  string    `json:"last_name"`
	Role      string    `json:"role"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

func (deps Dependencies) register(w http.ResponseWriter, r *http.Request, input registerRequest) {
	created, err := deps.RegisterUser(r.Context(), user.Registration(input))
	if errors.Is(err, user.ErrEmailTaken) {
		writeError(w, r, http.StatusConflict, "email_taken", "This email address is already registered.")
		return
	}
	if err != nil {
		slog.ErrorContext(r.Context(), "registration failed", "request_id", middleware.GetReqID(r.Context()), "error", err)
		writeError(w, r, http.StatusInternalServerError, "internal_error", "An unexpected error occurred.")
		return
	}
	writeJSON(w, r, http.StatusCreated, userResponse(created))
}
