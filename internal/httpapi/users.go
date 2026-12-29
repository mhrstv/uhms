package httpapi

import (
	"errors"
	"log/slog"
	"net/http"
	"strconv"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"

	"github.com/mhrstv/uhms/internal/auth"
	"github.com/mhrstv/uhms/internal/user"
)

type createUserRequest struct {
	Email     string `json:"email" validate:"required,max=255,email"`
	FirstName string `json:"first_name" validate:"required,max=100"`
	LastName  string `json:"last_name" validate:"required,max=100"`
	Password  string `json:"password" validate:"required,notblank,min=8,maxbytes=72"`
	Role      string `json:"role" validate:"required,oneof=user admin"`
}

func (req *createUserRequest) normalize() {
	req.Email = normalizeEmail(req.Email)
	req.FirstName = strings.TrimSpace(req.FirstName)
	req.LastName = strings.TrimSpace(req.LastName)
}

type updateUserRequest struct {
	Email           *string `json:"email" validate:"omitnil,required,max=255,email"`
	FirstName       *string `json:"first_name" validate:"omitnil,notblank,max=100"`
	LastName        *string `json:"last_name" validate:"omitnil,notblank,max=100"`
	Password        *string `json:"password" validate:"omitnil,notblank,min=8,maxbytes=72"`
	CurrentPassword string  `json:"current_password" validate:"maxbytes=72"`
	Role            *string `json:"role" validate:"omitnil,oneof=user admin"`
}

func (req *updateUserRequest) normalize() {
	if req.Email != nil {
		*req.Email = normalizeEmail(*req.Email)
	}
	if req.FirstName != nil {
		*req.FirstName = strings.TrimSpace(*req.FirstName)
	}
	if req.LastName != nil {
		*req.LastName = strings.TrimSpace(*req.LastName)
	}
}

func (deps Dependencies) createUser(w http.ResponseWriter, r *http.Request, input createUserRequest) {
	registration := user.Registration{
		Email: input.Email, FirstName: input.FirstName, LastName: input.LastName, Password: input.Password,
	}
	created, err := deps.Users.Create(r.Context(), currentSession(r), registration, input.Role)
	if err != nil {
		userError(w, r, err)
		return
	}
	writeJSON(w, r, http.StatusCreated, userResponse(created))
}

func profileID(w http.ResponseWriter, r *http.Request) (int64, bool) {
	raw := chi.URLParam(r, "userId")
	id, err := strconv.ParseInt(raw, 10, 64)
	if err != nil || id <= 0 || strconv.FormatInt(id, 10) != raw {
		validationError(w, r, fieldError{Field: "userId", Rule: "positive_integer"})
		return 0, false
	}
	return id, true
}

func (deps Dependencies) getUser(w http.ResponseWriter, r *http.Request) {
	id, ok := profileID(w, r)
	if !ok {
		return
	}
	profile, err := deps.Users.Get(r.Context(), currentSession(r), id)
	if err != nil {
		userError(w, r, err)
		return
	}
	writeJSON(w, r, http.StatusOK, userResponse(profile))
}

func (deps Dependencies) updateUser(w http.ResponseWriter, r *http.Request, input updateUserRequest) {
	id, ok := profileID(w, r)
	if !ok {
		return
	}
	if input.Email == nil && input.FirstName == nil && input.LastName == nil && input.Password == nil && input.Role == nil {
		validationError(w, r, fieldError{Field: "body", Rule: "required"})
		return
	}
	updated, err := deps.Users.Update(r.Context(), currentSession(r), id, user.Update(input))
	if err != nil {
		userError(w, r, err)
		return
	}
	writeJSON(w, r, http.StatusOK, userResponse(updated))
}

func (deps Dependencies) deleteUser(w http.ResponseWriter, r *http.Request) {
	id, ok := profileID(w, r)
	if !ok {
		return
	}
	if err := deps.Users.Delete(r.Context(), currentSession(r), id); err != nil {
		userError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func userError(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, auth.ErrForbidden):
		forbidden(w, r)
	case errors.Is(err, user.ErrCurrentPassword):
		writeError(w, r, http.StatusForbidden, "invalid_current_password", "Provide your current password to confirm this change.")
	case errors.Is(err, user.ErrNotFound):
		writeError(w, r, http.StatusNotFound, "user_not_found", "The requested user does not exist.")
	case errors.Is(err, user.ErrEmailTaken):
		writeError(w, r, http.StatusConflict, "email_taken", "This email address is already registered.")
	default:
		slog.ErrorContext(r.Context(), "user operation failed", "request_id", middleware.GetReqID(r.Context()), "error", err)
		writeError(w, r, http.StatusInternalServerError, "internal_error", "An unexpected error occurred.")
	}
}
