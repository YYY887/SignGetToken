package diagnostics

import (
	"context"
	"errors"
	"testing"
	"time"
)

type waitingCapturer struct{ started chan struct{} }

func (c *waitingCapturer) Capture(ctx context.Context) (Report, error) {
	close(c.started)
	<-ctx.Done()
	return Report{}, ctx.Err()
}

func TestServiceRejectsConcurrentRunsAndPropagatesCancellation(t *testing.T) {
	capturer := &waitingCapturer{started: make(chan struct{})}
	service, err := NewService(capturer, time.Second)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, 1)
	go func() { _, err := service.Capture(ctx); done <- err }()
	<-capturer.started
	if _, err := service.Capture(context.Background()); err == nil {
		t.Fatal("concurrent capture accepted")
	}
	cancel()
	if err := <-done; !errors.Is(err, context.Canceled) {
		t.Fatalf("cancellation lost: %v", err)
	}
}
