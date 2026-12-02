// Package desktop coordinates capture and certificate controls for a desktop UI.
package desktop

import (
	"context"
	"errors"
	"sync"
	"time"

	"checkin-diagnostics/internal/application/diagnostics"
	"checkin-diagnostics/internal/domain/certificate"
)

// Certificates manages this application's current-user CA trust.
type Certificates interface {
	Status(context.Context) (certificate.Status, error)
	Install(context.Context) (certificate.Status, error)
	Remove(context.Context) (certificate.Status, error)
}

// Runner runs a capture and returns after proxy restoration.
type Runner interface {
	Capture(context.Context) (diagnostics.Report, error)
}

// State is the complete snapshot displayed by the desktop.
type State struct {
	Revision    uint64             `json:"revision"`
	Phase       string             `json:"phase"`
	Message     string             `json:"message"`
	Error       string             `json:"error"`
	Token       string             `json:"token"`
	URL         string             `json:"url"`
	CapturedAt  time.Time          `json:"capturedAt"`
	Certificate certificate.Status `json:"certificate"`
}

// Service serializes capture, cancellation, and certificate mutations.
type Service struct {
	runner       Runner
	certificates Certificates
	mu           sync.Mutex
	state        State
	cancel       context.CancelFunc
	done         chan struct{}
	busy         bool
	notify       func(State)
}

// NewService validates dependencies.
func NewService(runner Runner, certificates Certificates) (*Service, error) {
	if runner == nil || certificates == nil {
		return nil, errors.New("缺少抓包或证书服务")
	}
	return &Service{runner: runner, certificates: certificates, state: State{Phase: "idle", Message: "准备开始抓包"}}, nil
}

// Subscribe connects the application's state emitter.
func (s *Service) Subscribe(notify func(State)) { s.mu.Lock(); s.notify = notify; s.mu.Unlock() }

// State returns the latest complete snapshot.
func (s *Service) State() State { s.mu.Lock(); defer s.mu.Unlock(); return s.state }

func (s *Service) update(change func(*State)) {
	s.mu.Lock()
	change(&s.state)
	s.state.Revision++
	state, notify := s.state, s.notify
	s.mu.Unlock()
	if notify != nil {
		notify(state)
	}
}

// RefreshCertificate updates the certificate status from the OS.
func (s *Service) RefreshCertificate(ctx context.Context) error {
	status, err := s.certificates.Status(ctx)
	s.update(func(state *State) {
		state.Certificate = status
		if err != nil {
			state.Error = err.Error()
		}
	})
	return err
}

// Start starts one asynchronous capture, automatically installing missing trust.
func (s *Service) Start(parent context.Context) error {
	s.mu.Lock()
	if s.busy {
		s.mu.Unlock()
		return errors.New("当前任务尚未完成")
	}
	ctx, cancel := context.WithCancel(parent)
	s.cancel, s.done, s.busy = cancel, make(chan struct{}), true
	s.mu.Unlock()
	s.update(func(state *State) { state.Phase, state.Message, state.Error = "preparing", "正在准备抓包", "" })
	go s.run(ctx)
	return nil
}

func (s *Service) run(ctx context.Context) {
	status, err := s.certificates.Status(ctx)
	if err == nil && (!status.Installed || status.Expired) {
		s.update(func(state *State) {
			state.Phase, state.Message = "installing", "需要安装 SSL 证书，正在自动安装，请同意系统提示"
		})
		status, err = s.certificates.Install(ctx)
	}
	s.update(func(state *State) { state.Certificate = status })
	if err != nil {
		s.finish(diagnostics.Report{}, err)
		return
	}
	if err := ctx.Err(); err != nil {
		s.finish(diagnostics.Report{}, err)
		return
	}
	s.update(func(state *State) { state.Phase, state.Message = "preparing", "正在设置本地代理" })
	report, err := s.runner.Capture(ctx)
	s.finish(report, err)
}

// Ready marks the proxy as listening after platform setup succeeds.
func (s *Service) Ready() {
	s.update(func(state *State) {
		if state.Phase != "stopping" {
			state.Phase, state.Message = "capturing", "正在监听，请在微信中打开签到页面"
		}
	})
}

func (s *Service) finish(report diagnostics.Report, err error) {
	phase, message, errorText := "success", "已获取 Token，原代理已恢复", ""
	switch {
	case err != nil && errors.Is(err, diagnostics.ErrRestore):
		phase, message, errorText = "error", "代理恢复失败，请查看错误信息", err.Error()
	case err != nil && errors.Is(err, context.Canceled):
		phase, message = "idle", "已停止抓包，原代理已恢复"
	case err != nil:
		phase, message, errorText = "error", "抓包未完成", err.Error()
	}
	s.mu.Lock()
	if report.Token != "" {
		s.state.Token, s.state.URL, s.state.CapturedAt = report.Token, report.URL, report.ObservedAt
	}
	s.state.Phase, s.state.Message, s.state.Error = phase, message, errorText
	s.state.Revision++
	state, notify := s.state, s.notify
	s.cancel()
	s.cancel, s.busy = nil, false
	close(s.done)
	s.mu.Unlock()
	if notify != nil {
		notify(state)
	}
}

// Stop cancels the current capture and leaves cleanup running until completion.
func (s *Service) Stop() {
	s.mu.Lock()
	cancel := s.cancel
	if cancel == nil {
		s.mu.Unlock()
		return
	}
	s.state.Phase, s.state.Message = "stopping", "正在停止并恢复原代理"
	s.state.Revision++
	state, notify := s.state, s.notify
	s.mu.Unlock()
	if notify != nil {
		notify(state)
	}
	cancel()
}

// WaitStopped cancels the capture and waits for cleanup before window shutdown.
func (s *Service) WaitStopped(ctx context.Context) error {
	s.Stop()
	s.mu.Lock()
	done := s.done
	s.mu.Unlock()
	if done == nil {
		return nil
	}
	select {
	case <-done:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// ChangeCertificate explicitly installs or removes this application's CA.
func (s *Service) ChangeCertificate(ctx context.Context, install bool) error {
	s.mu.Lock()
	if s.busy {
		s.mu.Unlock()
		return errors.New("请先停止抓包，再管理证书")
	}
	operation, cancel := context.WithCancel(ctx)
	s.busy, s.cancel, s.done = true, cancel, make(chan struct{})
	s.mu.Unlock()
	s.update(func(state *State) {
		state.Phase, state.Message, state.Error = "certificate", "正在更新证书状态", ""
	})
	var status certificate.Status
	var err error
	if install {
		status, err = s.certificates.Install(operation)
	} else {
		status, err = s.certificates.Remove(operation)
	}
	s.update(func(state *State) {
		cancel()
		s.busy, s.cancel = false, nil
		close(s.done)
		state.Certificate = status
		state.Phase, state.Message = "idle", "证书已删除，下次开始抓包会自动安装"
		if install {
			state.Message = "证书已安装，可以开始抓包"
		}
		if err != nil {
			state.Phase, state.Message, state.Error = "error", "证书操作失败", err.Error()
		}
	})
	return err
}
