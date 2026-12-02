package desktop

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"checkin-diagnostics/internal/application/diagnostics"
	"checkin-diagnostics/internal/domain/certificate"
)

type testCertificates struct {
	mu        sync.Mutex
	installed bool
	installs  int
}

func (c *testCertificates) Status(context.Context) (certificate.Status, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return certificate.Status{Available: true, Installed: c.installed}, nil
}
func (c *testCertificates) Install(context.Context) (certificate.Status, error) {
	c.mu.Lock()
	c.installed = true
	c.installs++
	c.mu.Unlock()
	return c.Status(context.Background())
}
func (c *testCertificates) Remove(context.Context) (certificate.Status, error) {
	c.mu.Lock()
	c.installed = false
	c.mu.Unlock()
	return c.Status(context.Background())
}

type testRunner struct {
	started chan struct{}
	results chan diagnostics.Report
	ready   func()
	err     error
}

func (r *testRunner) Capture(ctx context.Context) (diagnostics.Report, error) {
	r.ready()
	r.started <- struct{}{}
	select {
	case report := <-r.results:
		return report, r.err
	case <-ctx.Done():
		return diagnostics.Report{}, errors.Join(ctx.Err(), r.err)
	}
}

func TestAutomaticInstallCaptureRetentionAndReinstall(t *testing.T) {
	certificates := &testCertificates{}
	runner := &testRunner{started: make(chan struct{}, 1), results: make(chan diagnostics.Report, 1)}
	service, err := NewService(runner, certificates)
	if err != nil {
		t.Fatal(err)
	}
	runner.ready = service.Ready
	states := make(chan State, 20)
	service.Subscribe(func(state State) { states <- state })
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	defer service.WaitStopped(context.Background())
	if err := service.Start(ctx); err != nil {
		t.Fatal(err)
	}
	<-runner.started
	if service.State().Phase != "capturing" {
		t.Fatal("proxy readiness was not displayed")
	}
	if err := service.ChangeCertificate(ctx, false); err == nil {
		t.Fatal("certificate was removed during capture")
	}
	runner.results <- diagnostics.Report{Token: "token-without-prefix", Authorization: "Bearer token-without-prefix", ObservedAt: time.Now()}
	for {
		select {
		case state := <-states:
			if state.Phase != "success" {
				continue
			}
			if state.Token != "token-without-prefix" || !state.Certificate.Installed {
				t.Fatal("result or persistent trust was lost")
			}
			goto captured
		case <-ctx.Done():
			t.Fatal("capture did not complete")
		}
	}
captured:
	if err := service.ChangeCertificate(ctx, false); err != nil {
		t.Fatal(err)
	}
	if service.State().Token != "token-without-prefix" {
		t.Fatal("certificate removal cleared the captured token")
	}
	if err := service.Start(ctx); err != nil {
		t.Fatal(err)
	}
	<-runner.started
	if certificates.installs != 2 {
		t.Fatal("deleted certificate was not automatically reinstalled")
	}
	if err := service.WaitStopped(ctx); err != nil {
		t.Fatal(err)
	}
	if service.State().Phase != "idle" || !service.State().Certificate.Installed {
		t.Fatal("cancellation removed certificate or left task active")
	}
}

func TestRestoreFailureRemainsVisibleAfterCancellation(t *testing.T) {
	runner := &testRunner{started: make(chan struct{}, 1), results: make(chan diagnostics.Report), err: diagnostics.ErrRestore}
	service, err := NewService(runner, &testCertificates{installed: true})
	if err != nil {
		t.Fatal(err)
	}
	runner.ready = service.Ready
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	if err := service.Start(ctx); err != nil {
		t.Fatal(err)
	}
	<-runner.started
	if err := service.WaitStopped(ctx); err != nil {
		t.Fatal(err)
	}
	if service.State().Phase != "error" {
		t.Fatal("restore error was hidden by cancellation")
	}
}
