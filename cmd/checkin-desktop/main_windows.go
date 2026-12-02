// Command checkin-desktop assembles the Wails desktop application.
package main

import (
	"context"
	"embed"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"time"

	"checkin-diagnostics/config"
	application "checkin-diagnostics/internal/application/desktop"
	"checkin-diagnostics/internal/application/diagnostics"
	"checkin-diagnostics/internal/infrastructure/capture"
	"checkin-diagnostics/internal/infrastructure/certificate"
	"checkin-diagnostics/internal/infrastructure/platform"
	"checkin-diagnostics/internal/interfaces/desktop"
	"github.com/wailsapp/wails/v2"
	"github.com/wailsapp/wails/v2/pkg/options"
	"github.com/wailsapp/wails/v2/pkg/options/assetserver"
	"github.com/wailsapp/wails/v2/pkg/options/windows"
)

//go:embed all:frontend/dist
var assets embed.FS

func main() {
	if err := run(); err != nil {
		slog.Error("桌面程序启动失败", "error", err)
		os.Exit(1)
	}
}

func run() error {
	cfg := config.Default()
	directory, err := os.UserCacheDir()
	if err != nil {
		return err
	}
	cfg.DataDir = filepath.Join(directory, "CheckinCapture")
	logger := slog.New(slog.NewTextHandler(os.Stderr, nil))
	manager, err := platform.NewManager(cfg, logger)
	if err != nil {
		return err
	}
	defer manager.Close()
	if err := manager.Restore(context.Background()); err != nil {
		return err
	}
	defer func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if err := manager.Restore(ctx); err != nil {
			logger.Error("退出恢复失败", "error", err)
		}
	}()
	certificates, err := certificate.NewService(certificate.NewStore(cfg.DataDir), platform.UserTrust{})
	if err != nil {
		return err
	}
	backend, err := capture.NewBackend(cfg, manager, logger)
	if err != nil {
		return err
	}
	runner, err := diagnostics.NewService(backend, cfg.Timeout)
	if err != nil {
		return err
	}
	controller, err := application.NewService(runner, certificates)
	if err != nil {
		return err
	}
	backend.OnReady = controller.Ready
	app, err := desktop.NewApp(controller)
	if err != nil {
		return err
	}
	if err := wails.Run(&options.App{
		Title: "SignGetToken",
		Width: 520, Height: 520, MinWidth: 480, MinHeight: 480,
		BackgroundColour: &options.RGBA{R: 246, G: 247, B: 249, A: 255},
		AssetServer:      &assetserver.Options{Assets: assets},
		OnStartup:        app.Startup, OnBeforeClose: app.BeforeClose,
		Windows: &windows.Options{Theme: windows.Light, WebviewUserDataPath: filepath.Join(cfg.DataDir, "webview")},
		Bind:    []interface{}{app},
	}); err != nil {
		return fmt.Errorf("启动 Wails 窗口: %w", err)
	}
	return nil
}
