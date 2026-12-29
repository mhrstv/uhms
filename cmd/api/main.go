package main

import (
	"context"
	"flag"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/caarlos0/env/v11"

	"github.com/mhrstv/uhms/internal/auth"
	"github.com/mhrstv/uhms/internal/database"
	"github.com/mhrstv/uhms/internal/httpapi"
	"github.com/mhrstv/uhms/internal/user"
)

type config struct {
	HTTPAddr string `env:"UHMS_HTTP_ADDR,notEmpty" envDefault:"127.0.0.1:8080"`
	Database database.Config
	Auth     auth.Config
}

func main() {
	slog.SetDefault(slog.New(slog.NewJSONHandler(os.Stdout, nil)))
	checkURL := flag.String("check-ready", "", "probe the API readiness URL and exit")
	flag.Parse()
	if *checkURL != "" {
		if err := checkReady(*checkURL); err != nil {
			slog.Error("readiness check failed", "error", err)
			os.Exit(1)
		}
		return
	}
	if err := run(); err != nil {
		slog.Error("api stopped", "error", err)
		os.Exit(1)
	}
}

func checkReady(url string) error {
	client := http.Client{Timeout: 3 * time.Second}
	resp, err := client.Get(url)
	if err != nil {
		return err
	}
	if err := resp.Body.Close(); err != nil {
		return err
	}
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("unexpected readiness status %d", resp.StatusCode)
	}
	return nil
}

func run() error {
	cfg, err := env.ParseAs[config]()
	if err != nil {
		return err
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	orm, err := database.Open(cfg.Database)
	if err != nil {
		return err
	}
	db, err := orm.DB()
	if err != nil {
		return err
	}
	defer func() {
		if err := db.Close(); err != nil {
			slog.Error("closing database pool", "error", err)
		}
	}()

	users := user.NewService(orm)
	sessions, err := auth.NewService(orm, cfg.Auth)
	if err != nil {
		return err
	}
	server := &http.Server{
		Addr: cfg.HTTPAddr,
		Handler: httpapi.NewRouter(httpapi.Dependencies{
			PingDB:       db.PingContext,
			RegisterUser: users.Register,
			Login:        sessions.Login,
			Authenticate: sessions.Authenticate,
			Logout:       sessions.Logout,
		}),
		ReadHeaderTimeout: 5 * time.Second,
		IdleTimeout:       time.Minute,
	}

	errs := make(chan error, 1)
	go func() {
		slog.Info("starting api", "addr", server.Addr)
		errs <- server.ListenAndServe()
	}()

	select {
	case err := <-errs:
		return err
	case <-ctx.Done():
		stop()
		shutdown, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		return server.Shutdown(shutdown)
	}
}
