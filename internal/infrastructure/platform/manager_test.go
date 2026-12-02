package platform

import (
	"context"
	"io"
	"log/slog"
	"os"
	"testing"

	"checkin-diagnostics/config"
)

func TestStateLockAndCorruptRecovery(t *testing.T) {
	cfg := config.Default()
	cfg.DataDir = t.TempDir()
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	first, err := NewManager(cfg, logger)
	if err != nil {
		t.Fatal(err)
	}
	defer first.Close()
	if second, err := NewManager(cfg, logger); err == nil {
		second.Close()
		t.Fatal("concurrent session accepted")
	}
	if err := os.WriteFile(first.backupPath(), []byte("broken-json"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := first.Restore(context.Background()); err == nil {
		t.Fatal("corrupt backup accepted")
	}
	if _, err := os.Stat(first.backupPath()); err != nil {
		t.Fatal("corrupt backup was removed")
	}
}
