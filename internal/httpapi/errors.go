package httpapi

import (
	"encoding/json/v2"
	"log/slog"
	"net/http"
	"runtime/debug"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
)

type fieldError struct {
	Field     string `json:"field"`
	Rule      string `json:"rule"`
	Parameter string `json:"parameter,omitempty"`
}

type apiError struct {
	Code      string       `json:"code"`
	Message   string       `json:"message"`
	RequestID string       `json:"request_id"`
	Fields    []fieldError `json:"fields,omitempty"`
}

func writeError(w http.ResponseWriter, r *http.Request, status int, code, message string, fields ...fieldError) {
	id := middleware.GetReqID(r.Context())
	body := apiError{Code: code, Message: message, RequestID: id, Fields: fields}
	writeJSON(w, r, status, map[string]apiError{"error": body})
}

func writeJSON(w http.ResponseWriter, r *http.Request, status int, body any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	if err := json.MarshalWrite(w, body); err != nil {
		slog.ErrorContext(r.Context(), "writing JSON response", "request_id", middleware.GetReqID(r.Context()), "error", err)
	}
}

func handleErrors(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		id := middleware.GetReqID(r.Context())
		w.Header().Set("X-Request-ID", id)
		ww := middleware.NewWrapResponseWriter(w, r.ProtoMajor)
		defer func() {
			if cause := recover(); cause != nil {
				if cause == http.ErrAbortHandler {
					panic(cause)
				}
				slog.ErrorContext(r.Context(), "request panicked", "request_id", id, "stack", string(debug.Stack()))
				if ww.Status() != 0 {
					panic(http.ErrAbortHandler)
				}
				writeError(ww, r, http.StatusInternalServerError, "internal_error", "An unexpected error occurred.")
			}
		}()
		next.ServeHTTP(ww, r)
	})
}

func methodNotAllowed(router chi.Routes) http.HandlerFunc {
	methods := []string{
		http.MethodGet, http.MethodHead, http.MethodPost, http.MethodPut, http.MethodPatch,
		http.MethodDelete, http.MethodOptions, http.MethodConnect, http.MethodTrace,
	}
	return func(w http.ResponseWriter, r *http.Request) {
		for _, method := range methods {
			if router.Match(chi.NewRouteContext(), method, r.URL.Path) {
				w.Header().Add("Allow", method)
			}
		}
		writeError(w, r, http.StatusMethodNotAllowed, "method_not_allowed", "This method is not allowed for this endpoint.")
	}
}
