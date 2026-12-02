// Command api is the backend's entry point: it loads the configuration, starts the application
// and serves HTTP until it receives SIGINT or SIGTERM.
package main

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"net"
	"os"
	"os/signal"
	"syscall"

	"backend/internal/app"
	"backend/internal/config"
	"backend/internal/httpserver"
	"backend/internal/logging"
	"backend/internal/push"
)

const (
	eventStartupFailed = "app.startup_failed"
	eventListening     = "app.listening"
	eventStopped       = "app.stopped"
	exitCodeFailure    = 1

	// commandGeneratePushKey prints a new VAPID private key for PUSH_VAPID_PRIVATE_KEY.
	commandGeneratePushKey = "generate-push-key"
)

func main() {
	if len(os.Args) > 1 {
		if err := runCommand(os.Args[1:], os.Stdout); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(exitCodeFailure)
		}
		return
	}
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

// runCommand runs a maintenance command instead of the server. The generated key goes to stdout
// only, for the operator to put into the secret store; it is never logged.
func runCommand(args []string, stdout io.Writer) error {
	if len(args) != 1 || args[0] != commandGeneratePushKey {
		return fmt.Errorf("unknown command; the only command is %q (no arguments starts the server)", commandGeneratePushKey)
	}
	key, err := push.GenerateKey()
	if err != nil {
		return fmt.Errorf("generate push key: %w", err)
	}
	_, err = fmt.Fprintln(stdout, "PUSH_VAPID_PRIVATE_KEY="+key)
	return err
}
