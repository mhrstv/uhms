package checker

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"sync"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promhttp"
	"gorm.io/gorm"
)

type Config struct {
	Workers          int           `env:"UHMS_CHECKER_WORKERS" envDefault:"4"`
	PollInterval     time.Duration `env:"UHMS_CHECKER_POLL_INTERVAL" envDefault:"1s"`
	FailureThreshold int           `env:"UHMS_CHECKER_FAILURE_THRESHOLD" envDefault:"3"`
	PrivateTargets   []string      `env:"UHMS_CHECKER_PRIVATE_TARGETS"`
}

type Service struct {
	cfg      Config
	store    store
	prober   *prober
	registry *prometheus.Registry
	checks   *prometheus.CounterVec
	duration prometheus.Histogram
}

func New(db *gorm.DB, cfg Config) (*Service, error) {
	if cfg.Workers < 1 || cfg.Workers > 128 {
		return nil, errors.New("UHMS_CHECKER_WORKERS must be between 1 and 128")
	}
	if cfg.PollInterval <= 0 || cfg.FailureThreshold < 1 {
		return nil, errors.New("checker poll interval and failure threshold must be positive")
	}
	p, err := newProber(cfg.PrivateTargets)
	if err != nil {
		return nil, err
	}
	s := &Service{
		cfg:      cfg,
		store:    store{db: db, threshold: cfg.FailureThreshold},
		prober:   p,
		registry: prometheus.NewRegistry(),
		checks: prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "checks_total", Help: "Persisted monitor checks by probe result.",
		}, []string{"status"}),
		duration: prometheus.NewHistogram(prometheus.HistogramOpts{
			Name: "check_duration_seconds", Help: "Duration of completed monitor probes.",
		}),
	}
	s.checks.WithLabelValues("up")
	s.checks.WithLabelValues("down")
	s.registry.MustRegister(s.checks, s.duration)
	return s, nil
}

func (s *Service) ready(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	return s.store.db.WithContext(ctx).Exec("SELECT 1 FROM monitors, checks, incidents, events LIMIT 0").Error
}

func (s *Service) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	})
	mux.HandleFunc("GET /readyz", func(w http.ResponseWriter, r *http.Request) {
		if err := s.ready(r.Context()); err != nil {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		w.WriteHeader(http.StatusOK)
	})
	mux.Handle("GET /metrics", promhttp.HandlerFor(s.registry, promhttp.HandlerOpts{}))
	return mux
}

func (s *Service) Run(ctx context.Context) {
	defer s.prober.client.CloseIdleConnections()
	var nextLog time.Time
	for err := s.ready(ctx); err != nil; err = s.ready(ctx) {
		if time.Now().After(nextLog) {
			slog.InfoContext(ctx, "waiting for checker database tables", "error", err)
			nextLog = time.Now().Add(time.Minute)
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(time.Second):
		}
	}
	slog.InfoContext(ctx, "starting checker workers", "workers", s.cfg.Workers)
	var wg sync.WaitGroup
	for range s.cfg.Workers {
		wg.Go(func() { s.worker(ctx) })
	}
	wg.Wait()
}

func (s *Service) worker(ctx context.Context) {
	for ctx.Err() == nil {
		claimCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
		entry, err := s.store.claim(claimCtx)
		cancel()
		if err == nil && entry != nil {
			s.execute(ctx, *entry)
			continue
		}
		if err != nil && ctx.Err() == nil {
			slog.ErrorContext(ctx, "claiming a monitor", "error", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(s.cfg.PollInterval):
		}
	}
}

func (s *Service) execute(ctx context.Context, entry job) {
	result := s.prober.probe(ctx, entry.Monitor)
	writeCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	if ctx.Err() != nil {
		if err := s.store.release(writeCtx, entry); err != nil {
			slog.WarnContext(writeCtx, "releasing monitor", "monitor_id", entry.ID, "error", err)
		}
		return
	}
	saved, err := s.store.complete(writeCtx, entry, result)
	if err != nil {
		slog.ErrorContext(writeCtx, "saving check", "monitor_id", entry.ID, "error", err)
		return
	}
	if saved {
		s.checks.WithLabelValues(result.Status).Inc()
		s.duration.Observe(result.Duration.Seconds())
	}
}
