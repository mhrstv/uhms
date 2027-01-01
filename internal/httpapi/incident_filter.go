package httpapi

import (
	"time"

	"github.com/mhrstv/uhms/internal/incident"
)

func parseIncidentFilter(raw string) (incident.Filter, *fieldError) {
	page, values, invalid := parseListQuery(raw)
	if invalid != nil {
		return incident.Filter{}, invalid
	}
	filter := incident.Filter{Page: page.Number, PageSize: page.Size}
	if values.Has("date") && (values.Has("from") || values.Has("to")) {
		return incident.Filter{}, &fieldError{Field: "date", Rule: "excludes", Parameter: "from to"}
	}
	for key, entries := range values {
		value := entries[0]
		switch key {
		case "status":
			if value != "open" && value != "resolved" {
				return incident.Filter{}, &fieldError{Field: key, Rule: "oneof", Parameter: "open resolved"}
			}
			filter.Status = value
		case "monitor_id":
			id, ok := positiveID(value)
			if !ok {
				return incident.Filter{}, &fieldError{Field: key, Rule: "positive_integer"}
			}
			filter.MonitorID = id
		case "acknowledged":
			if value != "true" && value != "false" {
				return incident.Filter{}, &fieldError{Field: key, Rule: "boolean"}
			}
			filter.Acknowledged = new(value == "true")
		case "date":
			day, err := time.Parse(time.DateOnly, value)
			if err != nil || day.Year() < 1000 {
				return incident.Filter{}, &fieldError{Field: key, Rule: "date"}
			}
			filter.From = &day
			filter.To = new(day.Add(24*time.Hour - time.Microsecond))
		case "from", "to":
			bound, ok := incidentTime(value, key == "to")
			if !ok {
				return incident.Filter{}, &fieldError{Field: key, Rule: "date_or_datetime"}
			}
			if key == "from" {
				filter.From = &bound
			} else {
				filter.To = &bound
			}
		default:
			return incident.Filter{}, &fieldError{Field: "query", Rule: "unknown_field"}
		}
	}
	if filter.From != nil && filter.To != nil && filter.From.After(*filter.To) {
		return incident.Filter{}, &fieldError{Field: "to", Rule: "gtefield", Parameter: "from"}
	}
	return filter, nil
}

func incidentTime(value string, end bool) (time.Time, bool) {
	bound, err := time.Parse(time.DateOnly, value)
	if err != nil {
		bound, err = time.Parse(time.RFC3339, value)
		if err != nil {
			return time.Time{}, false
		}
		bound = bound.UTC()
		if !end && bound.Nanosecond()%1000 != 0 {
			bound = bound.Add(time.Microsecond)
		}
		bound = bound.Truncate(time.Microsecond)
	} else if end {
		bound = bound.Add(24*time.Hour - time.Microsecond)
	}
	return bound, bound.Year() >= 1000 && bound.Year() <= 9999
}
