package httpapi

import (
	"net/http"
	"strings"
	"unicode/utf8"

	"github.com/mhrstv/uhms/internal/auth"
	"github.com/mhrstv/uhms/internal/user"
)

type userListResponse struct {
	Users    []userResponse `json:"users"`
	Page     int            `json:"page"`
	PageSize int            `json:"page_size"`
	Total    int64          `json:"total"`
}

func parseUserFilter(raw string) (user.Filter, *fieldError) {
	page, values, invalid := parseListQuery(raw)
	if invalid != nil {
		return user.Filter{}, invalid
	}
	filter := user.Filter{Page: page.Number, PageSize: page.Size}
	for key, entries := range values {
		value := strings.TrimSpace(entries[0])
		switch key {
		case "name", "email":
			if !utf8.ValidString(value) || utf8.RuneCountInString(value) > 255 {
				return user.Filter{}, &fieldError{Field: key, Rule: "max", Parameter: "255"}
			}
			if key == "email" {
				filter.Email = value
			} else {
				filter.Name = value
			}
		case "role":
			if value != auth.RoleUser && value != auth.RoleAdmin {
				return user.Filter{}, &fieldError{Field: key, Rule: "oneof", Parameter: "user admin"}
			}
			filter.Role = value
		default:
			return user.Filter{}, &fieldError{Field: "query", Rule: "unknown_field"}
		}
	}
	return filter, nil
}

func (deps Dependencies) listUsers(w http.ResponseWriter, r *http.Request) {
	filter, invalid := parseUserFilter(r.URL.RawQuery)
	if invalid != nil {
		validationError(w, r, *invalid)
		return
	}
	users, total, err := deps.Users.List(r.Context(), currentSession(r), filter)
	if err != nil {
		userError(w, r, err)
		return
	}
	items := make([]userResponse, len(users))
	for i, entry := range users {
		items[i] = userResponse(entry)
	}
	writeJSON(w, r, http.StatusOK, userListResponse{Users: items, Page: filter.Page, PageSize: filter.PageSize, Total: total})
}
