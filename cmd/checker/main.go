package main

import (
	"context"
	"errors"
	"flag"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/caarlos0/env/v11"

	"github.com/mhrstv/uhms/internal/checker"
	"github.com/mhrstv/uhms/internal/database"
	"github.com/mhrstv/uhms/internal/healthcheck"
)

type config struct {
	Addr     string `env:"UHMS_CHECKER_ADDR,notEmpty" envDefault:"127.0.0.1:8081"`
	Database database.Config
	Checker  checker.Config
}

func main() {
	slog.SetDefault(slog.New(slog.NewJSONHandler(os.Stdout, nil)))
	checkURL := flag.String("check-ready", "", "probe the checker health URL and exit")
	flag.Parse()
	if *checkURL != "" {
		if err := healthcheck.Check(*checkURL); err != nil {
			slog.Error("health check failed", "error", err)
			os.Exit(1)
		}
		return
	}
	if err := run(); err != nil {
		slog.Error("checker stopped", "error", err)
		os.Exit(1)
	}
}

func run() error {
	cfg, err := env.ParseAs[config]()
	if err != nil {
		return err
	}
	db, err := database.Open(cfg.Database)
	if err != nil {
		return err
	}
	pool, err := db.DB()
	if err != nil {
		return err
	}
	defer func() {
		if err := pool.Close(); err != nil {
			slog.Error("closing database pool", "error", err)
		}
	}()
	service, err := checker.New(db, cfg.Checker)
	if err != nil {
		return err
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	server := &http.Server{
		Addr: cfg.Addr, Handler: service.Handler(),
		ReadHeaderTimeout: 5 * time.Second, IdleTimeout: time.Minute,
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		service.Run(ctx)
	}()
	errs := make(chan error, 1)
	go func() { errs <- server.ListenAndServe() }()
	select {
	case err = <-errs:
		stop()
	case <-ctx.Done():
		shutdown, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		err = server.Shutdown(shutdown)
	}
	<-done
	if errors.Is(err, http.ErrServerClosed) {
		return nil
	}
	return err
}
