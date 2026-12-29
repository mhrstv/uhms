package checker

import (
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/mhrstv/uhms/internal/monitor"
)

func TestHTTPProbe(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/method":
			if r.Method == http.MethodHead {
				w.WriteHeader(http.StatusNoContent)
				return
			}
			w.WriteHeader(http.StatusMethodNotAllowed)
		case "/redirect":
			http.Redirect(w, r, "/", http.StatusFound)
		case "/slow":
			<-r.Context().Done()
		default:
			w.WriteHeader(http.StatusOK)
		}
	}))
	defer server.Close()
	p, err := newProber([]string{server.Listener.Addr().String()})
	require.NoError(t, err)
	defer p.client.CloseIdleConnections()

	for _, tc := range []struct {
		path, method       string
		expected, received int
		failure            string
	}{
		{"/", "GET", 200, 200, ""},
		{"/method", "HEAD", 204, 204, ""},
		{"/redirect", "GET", 302, 302, ""},
		{"/method", "GET", 200, 405, "expected HTTP 200, received 405"},
		{"/slow", "GET", 200, 0, "check timed out"},
	} {
		t.Run(tc.method+tc.path, func(t *testing.T) {
			m := monitor.Monitor{
				Type: "http", Target: server.URL + tc.path, TimeoutMS: 1000,
				Method: &tc.method, ExpectedStatus: &tc.expected,
			}
			if tc.received == 0 {
				m.TimeoutMS = 50
			}
			result := p.probe(t.Context(), m)
			require.Positive(t, result.Duration)
			if tc.received == 0 {
				require.Nil(t, result.StatusCode)
			} else {
				require.Equal(t, &tc.received, result.StatusCode)
			}
			if tc.failure == "" {
				require.Equal(t, "up", result.Status)
				require.Nil(t, result.Error)
			} else {
				require.Equal(t, "down", result.Status)
				require.Equal(t, &tc.failure, result.Error)
			}
		})
	}
}

func TestHTTPSCertificate(t *testing.T) {
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()
	targets := []string{server.Listener.Addr().String()}
	m := monitor.Monitor{
		Type: "http", Target: server.URL, Method: new("GET"), ExpectedStatus: new(200), TimeoutMS: 2000,
	}
	p, err := newProber(targets)
	require.NoError(t, err)
	defer p.client.CloseIdleConnections()
	result := p.probe(t.Context(), m)
	require.Equal(t, "down", result.Status)
	require.Equal(t, new("TLS certificate verification failed"), result.Error)

	trusted, err := newProber(targets)
	require.NoError(t, err)
	defer trusted.client.CloseIdleConnections()
	trusted.client.Transport.(*http.Transport).TLSClientConfig = server.Client().Transport.(*http.Transport).TLSClientConfig.Clone()
	result = trusted.probe(t.Context(), m)
	require.Equal(t, "up", result.Status)
	require.Equal(t, new(http.StatusOK), result.StatusCode)
}

func TestTCPProbe(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	t.Cleanup(func() { _ = listener.Close() })
	m := monitor.Monitor{Type: "tcp", Target: listener.Addr().String(), TimeoutMS: 1000}
	p, err := newProber([]string{m.Target})
	require.NoError(t, err)
	result := p.probe(t.Context(), m)
	require.Equal(t, "up", result.Status)
	require.Nil(t, result.Error)
	require.Nil(t, result.StatusCode)
	require.NoError(t, listener.Close())
	result = p.probe(t.Context(), m)
	require.Equal(t, "down", result.Status)
	require.Equal(t, new("connection failed"), result.Error)
}

func TestPrivateTargets(t *testing.T) {
	for _, targets := range [][]string{nil, {""}, {"127.0.0.1:8080"}} {
		p, err := newProber(targets)
		require.NoError(t, err)
		for _, m := range []monitor.Monitor{
			{Type: "http", Target: "http://127.0.0.1:8081/?secret=value", Method: new("GET"), ExpectedStatus: new(200), TimeoutMS: 1000},
			{Type: "tcp", Target: "127.0.0.1:8081", TimeoutMS: 1000},
		} {
			result := p.probe(t.Context(), m)
			require.Equal(t, "down", result.Status)
			require.Equal(t, new("target address is not allowed"), result.Error)
		}
	}
	for _, addr := range []string{"127.0.0.1", "::1", "10.1.1.1", "::ffff:192.168.0.1", "fd00::1"} {
		ip := netip.MustParseAddr(addr)
		require.False(t, allowedAddress(ip, false))
		require.True(t, allowedAddress(ip, true))
	}
	for _, addr := range []string{"0.0.0.0", "169.254.169.254", "100.64.1.2", "::", "fe80::1", "ff02::1"} {
		require.False(t, allowedAddress(netip.MustParseAddr(addr), true))
	}
	require.True(t, allowedAddress(netip.MustParseAddr("1.1.1.1"), false))
}

func TestCheckerConfig(t *testing.T) {
	cfg := Config{Workers: 2, PollInterval: time.Second, FailureThreshold: 3}
	for _, change := range []func(*Config){
		func(c *Config) { c.Workers = 0 },
		func(c *Config) { c.Workers = 129 },
		func(c *Config) { c.PollInterval = 0 },
		func(c *Config) { c.FailureThreshold = 0 },
		func(c *Config) { c.PrivateTargets = []string{"localhost"} },
		func(c *Config) { c.PrivateTargets = []string{"localhost:0"} },
	} {
		invalid := cfg
		change(&invalid)
		_, err := New(nil, invalid)
		require.Error(t, err)
	}
}
