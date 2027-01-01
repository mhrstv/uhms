package target

import (
	"testing"

	"github.com/stretchr/testify/require"
)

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
			require.Equal(t, tt.http, ValidHTTP(tt.target))
			require.Equal(t, tt.tcp, ValidTCP(tt.target))
		})
	}
}
