package monitor

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestUptimePercentage(t *testing.T) {
	for _, tc := range []struct {
		total, successful int64
		want              *float64
	}{
		{0, 0, nil},
		{5, 0, new(0.0)},
		{3, 1, new(33.33)},
		{3, 2, new(66.67)},
		{32, 1, new(3.13)},
		{5, 5, new(100.0)},
	} {
		stats := Stats{TotalChecks: tc.total, SuccessfulChecks: tc.successful}
		require.Equal(t, tc.want, stats.UptimePercentage(), "%d of %d", tc.successful, tc.total)
	}
}

func TestTargets(t *testing.T) {
	for _, tt := range []struct {
		target    string
		http, tcp bool
	}{
		{"https://example.org/health?probe=1", true, false},
		{"http://flaky-target:8080", true, false},
		{"https://[2001:db8::1]:443/status", true, false},
		{"db.example.org:3306", false, true},
		{"127.0.0.1:8080", false, true},
		{"[::1]:65535", false, true},
		{"ftp://example.org", false, false},
		{"https:///missing-host", false, false},
		{"https://user:pass@example.org", false, false},
		{"http://example.org/path#fragment", false, false},
		{"http://example.org/not valid", false, false},
		{"http://example.org:", false, false},
		{"https://example.org:65536", false, false},
		{"https://[missing]", false, false},
		{"example.org", false, false},
		{"example.org:0", false, false},
		{"example.org:abc", false, false},
		{"example.org:65536", false, false},
		{"example.org:80/path", false, false},
		{"broken..host:8080", false, false},
		{"300.2.3.4:80", false, false},
		{"::1:443", false, false},
		{":443", false, false},
	} {
		t.Run(tt.target, func(t *testing.T) {
			require.Equal(t, tt.http, validHTTP(tt.target))
			require.Equal(t, tt.tcp, validTCP(tt.target))
		})
	}
}

func TestMonitorChanges(t *testing.T) {
	now := time.Now().UTC()
	later := now.Add(time.Minute)
	current := Monitor{
		ID: 3, OwnerID: 1, Name: "Site", Type: "http", Target: "https://example.org",
		Method: new("HEAD"), ExpectedStatus: new(204), IntervalSeconds: 30, TimeoutMS: 2000,
		Enabled: true, CurrentStatus: "down", ConsecutiveFailures: 4, NextCheckAt: &later, LockedUntil: &later,
	}
	renamed, err := current.withChanges(Changes{Name: new("Web"), IsPublic: new(true)}, now)
	require.NoError(t, err)
	require.Equal(t, "Web", renamed.Name)
	require.True(t, renamed.IsPublic)
	require.Equal(t, &later, renamed.NextCheckAt)
	require.Equal(t, &later, renamed.LockedUntil)
	require.Equal(t, "down", renamed.CurrentStatus)
	require.Equal(t, 4, renamed.ConsecutiveFailures)

	paused, err := current.withChanges(Changes{Enabled: new(false)}, now)
	require.NoError(t, err)
	require.Nil(t, paused.NextCheckAt)
	require.Nil(t, paused.LockedUntil)
	resumed, err := paused.withChanges(Changes{Enabled: new(true)}, now)
	require.NoError(t, err)
	require.Equal(t, &now, resumed.NextCheckAt)
	require.Equal(t, "down", resumed.CurrentStatus)

	tcp, err := current.withChanges(Changes{Type: new("tcp"), Target: new("db.example.org:5432")}, now)
	require.NoError(t, err)
	require.Nil(t, tcp.Method)
	require.Nil(t, tcp.ExpectedStatus)
	require.Nil(t, tcp.LockedUntil)
	require.Equal(t, "unknown", tcp.CurrentStatus)
	require.Zero(t, tcp.ConsecutiveFailures)
	require.Equal(t, &now, tcp.NextCheckAt)
	http, err := tcp.withChanges(Changes{Type: new("http"), Target: new("https://example.org")}, now)
	require.NoError(t, err)
	require.Equal(t, "GET", *http.Method)
	require.Equal(t, 200, *http.ExpectedStatus)

	_, err = current.withChanges(Changes{IntervalSeconds: new(1)}, now)
	require.Equal(t, &InvalidField{"timeout_ms", "within_interval"}, err)
	_, err = current.withChanges(Changes{Type: new("tcp")}, now)
	require.Equal(t, &InvalidField{"target", "host_port"}, err)
	_, err = tcp.withChanges(Changes{ExpectedStatus: new(200)}, now)
	require.Equal(t, &InvalidField{"expected_status", "http_only"}, err)
}
