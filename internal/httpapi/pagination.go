package httpapi

import (
	"math"
	"net/url"
	"strconv"
	"strings"
)

type pagination struct {
	Number int
	Size   int
}

func parseQuery(raw string) (url.Values, *fieldError) {
	values, err := url.ParseQuery(raw)
	if err != nil {
		return nil, &fieldError{Field: "query", Rule: "invalid"}
	}
	for key, entries := range values {
		if len(entries) != 1 {
			return nil, &fieldError{Field: key, Rule: "duplicate"}
		}
	}
	return values, nil
}

func parseListQuery(raw string) (pagination, url.Values, *fieldError) {
	values, invalid := parseQuery(raw)
	if invalid != nil {
		return pagination{}, nil, invalid
	}
	page := pagination{Number: 1, Size: 20}
	for key, entries := range values {
		if key != "page" && key != "page_size" {
			continue
		}
		n, err := strconv.Atoi(strings.TrimSpace(entries[0]))
		if err != nil || n < 1 || n > math.MaxInt/100 {
			return pagination{}, nil, &fieldError{Field: key, Rule: "positive_integer"}
		}
		if key == "page" {
			page.Number = n
		} else if n > 100 {
			return pagination{}, nil, &fieldError{Field: key, Rule: "max", Parameter: "100"}
		} else {
			page.Size = n
		}
		values.Del(key)
	}
	return page, values, nil
}

func parsePagination(raw string) (pagination, *fieldError) {
	page, filters, invalid := parseListQuery(raw)
	if invalid != nil {
		return pagination{}, invalid
	}
	if len(filters) != 0 {
		return pagination{}, &fieldError{Field: "query", Rule: "unknown_field"}
	}
	return page, nil
}
