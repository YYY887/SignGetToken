// Command checkin-diagnostics captures a real HTTPS request once.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"syscall"

	"checkin-diagnostics/config"
	"checkin-diagnostics/internal/application/diagnostics"
	"checkin-diagnostics/internal/infrastructure/capture"
	"checkin-diagnostics/internal/infrastructure/platform"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	err := run(ctx, os.Args[1:])
	stop()

	if err != nil && !errors.Is(err, flag.ErrHelp) {
		slog.Error("抓包结束", "error", err)
		os.Exit(1)
	}
}

func run(ctx context.Context, args []string) error {
	cfg, err := config.Parse(args, os.Stderr)
	if err != nil {
		return err
	}
	logger := slog.New(slog.NewTextHandler(os.Stderr, nil))
	manager, err := platform.NewManager(cfg, logger)
	if err != nil {
		return err
	}
	defer manager.Close()
	if cfg.Recover {
		return manager.Restore(ctx)
	}
	backend, err := capture.NewBackend(cfg, manager, logger)
	if err != nil {
		return err
	}
	service, err := diagnostics.NewService(backend, cfg.Timeout)
	if err != nil {
		return err
	}
	report, captureErr := service.Capture(ctx)
	if report.Authorization == "" {
		return captureErr
	}
	var outputErr error
	if cfg.JSON {
		outputErr = json.NewEncoder(os.Stdout).Encode(report)
	} else {
		_, outputErr = fmt.Fprintln(os.Stdout, report.Token)
	}
	return errors.Join(captureErr, outputErr)
}
