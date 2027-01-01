package httpapi

import (
	"encoding/json/v2"
	"errors"
	"io"
	"mime"
	"net/http"
	"reflect"
	"strconv"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/go-playground/validator/v10"
	"github.com/go-playground/validator/v10/non-standard/validators"
)

const maxJSONBytes = 1 << 20

var validate = newValidator()

func normalizeEmail(email string) string {
	return strings.ToLower(strings.TrimSpace(email))
}

func positiveID(raw string) (int64, bool) {
	id, err := strconv.ParseInt(raw, 10, 64)
	return id, err == nil && id > 0 && strconv.FormatInt(id, 10) == raw
}

func resourceID(w http.ResponseWriter, r *http.Request, name string) (int64, bool) {
	id, ok := positiveID(chi.URLParam(r, name))
	if !ok {
		validationError(w, r, fieldError{Field: name, Rule: "positive_integer"})
		return 0, false
	}
	return id, true
}

func newValidator() *validator.Validate {
	v := validator.New(validator.WithRequiredStructEnabled())
	v.RegisterTagNameFunc(func(field reflect.StructField) string {
		name, _, _ := strings.Cut(field.Tag.Get("json"), ",")
		return name
	})
	if err := v.RegisterValidation("notblank", validators.NotBlank); err != nil {
		panic(err)
	}
	if err := v.RegisterValidation("maxbytes", func(field validator.FieldLevel) bool {
		limit, err := strconv.Atoi(field.Param())
		return err == nil && field.Field().Len() <= limit
	}); err != nil {
		panic(err)
	}
	return v
}

func JSONHandler[T any](next func(http.ResponseWriter, *http.Request, T)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		mediaType, params, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
		charset := params["charset"]
		if err != nil || mediaType != "application/json" || (charset != "" && !strings.EqualFold(charset, "utf-8")) {
			writeError(w, r, http.StatusUnsupportedMediaType, "unsupported_media_type", "Send UTF-8 JSON with Content-Type application/json.")
			return
		}

		body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxJSONBytes))
		if _, tooLarge := errors.AsType[*http.MaxBytesError](err); tooLarge {
			writeError(w, r, http.StatusRequestEntityTooLarge, "payload_too_large", "The request body exceeds 1 MiB.")
			return
		}
		var input *T
		if err != nil || json.Unmarshal(body, &input, json.RejectUnknownMembers(true)) != nil || input == nil {
			writeError(w, r, http.StatusBadRequest, "invalid_json", "Send one valid JSON object with only the expected fields and types.")
			return
		}

		if v, ok := any(input).(interface{ normalize() }); ok {
			v.normalize()
		}
		if err := validate.StructCtx(r.Context(), input); err != nil {
			violations, ok := errors.AsType[validator.ValidationErrors](err)
			if !ok {
				panic(err)
			}
			fields := make([]fieldError, 0, len(violations))
			for _, violation := range violations {
				path := strings.TrimPrefix(violation.Namespace(), reflect.TypeFor[T]().Name()+".")
				fields = append(fields, fieldError{Field: path, Rule: violation.Tag(), Parameter: violation.Param()})
			}
			validationError(w, r, fields...)
			return
		}
		next(w, r, *input)
	}
}

func validationError(w http.ResponseWriter, r *http.Request, fields ...fieldError) {
	writeError(w, r, http.StatusUnprocessableEntity, "validation_failed", "One or more fields are invalid.", fields...)
}
