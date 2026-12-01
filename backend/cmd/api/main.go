// Command api is the backend's entry point: it loads the configuration, starts the application
// and serves HTTP until it receives SIGINT or SIGTERM.
package main

import (
	"context"
	"fmt"
	"log/slog"
	"net"
	"os"
	"os/signal"
	"syscall"

	"backend/internal/app"
	"backend/internal/config"
	"backend/internal/httpserver"
	"backend/internal/logging"
)

const (
	eventStartupFailed = "app.startup_failed"
	eventListening     = "app.listening"
	eventStopped       = "app.stopped"
	exitCodeFailure    = 1
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	err := run(ctx)
	stop()
	if err != nil {
		// The logger may not exist yet when the configuration is invalid, so a fresh one is used.
		logging.New(os.Stdout, slog.LevelInfo).Error(context.Background(), eventStartupFailed,
			"backend stopped with an error", slog.String("error", err.Error()))
		os.Exit(exitCodeFailure)
	}
}

// run starts the backend and blocks until ctx is cancelled or serving fails.
func run(ctx context.Context) error {
	cfg, err := config.Load(os.Getenv)
	if err != nil {
		return err
	}
	logger := logging.New(os.Stdout, cfg.LogLevel)

	application, err := app.New(ctx, cfg, logger)
	if err != nil {
		return err
	}
	defer application.Close()

	server := httpserver.New(cfg.HTTP, application.Handler())
	listener, err := net.Listen("tcp", server.Addr)
	if err != nil {
		return fmt.Errorf("listen on %s: %w", server.Addr, err)
	}
	logger.Info(ctx, eventListening, "backend is listening", slog.Int("port", cfg.HTTP.Port))

	if err := httpserver.Serve(ctx, server, listener, cfg.HTTP.ShutdownTimeout); err != nil {
		return err
	}
	logger.Info(context.Background(), eventStopped, "backend stopped cleanly")
	return nil
}
