package checker

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestTransition(t *testing.T) {
	for _, tc := range []struct {
		name, status string
		failures     int
		result, want string
		wantFailures int
	}{
		{"first success", "unknown", 0, "up", "up", 0},
		{"first failure", "unknown", 0, "down", "unknown", 1},
		{"transient failure", "up", 1, "down", "up", 2},
		{"success breaks streak", "up", 2, "up", "up", 0},
		{"threshold reached", "up", 2, "down", "down", 3},
		{"initial outage", "unknown", 2, "down", "down", 3},
		{"ongoing outage", "down", 3, "down", "down", 4},
		{"recovery", "down", 4, "up", "up", 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			status, failures := transition(tc.status, tc.failures, tc.result, 3)
			require.Equal(t, tc.want, status)
			require.Equal(t, tc.wantFailures, failures)
		})
	}
}
