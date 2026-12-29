package checker

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"time"

	"github.com/mhrstv/uhms/internal/monitor"
)

type Result struct {
	Status     string
	StatusCode *int
	Duration   time.Duration
	Error      *string
}

type prober struct {
	client *http.Client
	dial   func(context.Context, string, string) (net.Conn, error)
}

func newProber(privateTargets []string) (*prober, error) {
	dial, err := targetDialer(privateTargets)
	if err != nil {
		return nil, err
	}
	client := &http.Client{
		Transport: &http.Transport{
			DialContext:            dial,
			ForceAttemptHTTP2:      true,
			MaxIdleConns:           100,
			MaxIdleConnsPerHost:    8,
			IdleConnTimeout:        60 * time.Second,
			TLSHandshakeTimeout:    30 * time.Second,
			MaxResponseHeaderBytes: 64 << 10,
			DisableCompression:     true,
		},
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	return &prober{client: client, dial: dial}, nil
}

func (p *prober) probe(ctx context.Context, m monitor.Monitor) Result {
	start := time.Now()
	ctx, cancel := context.WithTimeout(ctx, time.Duration(m.TimeoutMS)*time.Millisecond)
	defer cancel()
	var code *int
	var err error
	switch m.Type {
	case "http":
		code, err = p.http(ctx, m)
	case "tcp":
		var conn net.Conn
		conn, err = p.dial(ctx, "tcp", m.Target)
		if err == nil {
			_ = conn.Close()
		}
	default:
		err = errors.New("unknown monitor type")
	}
	result := Result{Status: "up", StatusCode: code, Duration: time.Since(start)}
	if err != nil {
		result.Status = "down"
		result.Error = new(probeError(err))
	} else if code != nil && *code != *m.ExpectedStatus {
		result.Status = "down"
		result.Error = new(fmt.Sprintf("expected HTTP %d, received %d", *m.ExpectedStatus, *code))
	}
	return result
}

func (p *prober) http(ctx context.Context, m monitor.Monitor) (*int, error) {
	if m.Method == nil || m.ExpectedStatus == nil {
		return nil, errors.New("missing HTTP settings")
	}
	req, err := http.NewRequestWithContext(ctx, *m.Method, m.Target, nil)
	if err != nil || req.URL.User != nil {
		return nil, errors.New("invalid URL")
	}
	resp, err := p.client.Do(req)
	if err != nil {
		return nil, err
	}
	if resp.ContentLength > 0 && resp.ContentLength <= 32<<10 {
		_, err = io.Copy(io.Discard, resp.Body)
	}
	return &resp.StatusCode, errors.Join(err, resp.Body.Close())
}

func probeError(err error) string {
	var netErr net.Error
	switch {
	case errors.Is(err, context.DeadlineExceeded), errors.As(err, &netErr) && netErr.Timeout():
		return "check timed out"
	case errors.Is(err, errBlocked):
		return "target address is not allowed"
	}
	if _, ok := errors.AsType[*net.DNSError](err); ok {
		return "DNS lookup failed"
	}
	if _, ok := errors.AsType[*net.OpError](err); ok {
		return "connection failed"
	}
	if _, ok := errors.AsType[*tls.CertificateVerificationError](err); ok {
		return "TLS certificate verification failed"
	}
	return "request failed"
}
