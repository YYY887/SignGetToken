// Package diagnostics coordinates a one-shot capture for CLI and desktop callers.
package diagnostics

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"
)

// ErrRestore marks failure to restore the original system configuration.
var ErrRestore = errors.New("系统状态恢复失败")

// Capturer forwards real traffic and restores resources before returning.
type Capturer interface {
	Capture(ctx context.Context) (Report, error)
}

// Service bounds the lifetime of a capture and rejects concurrent runs.
type Service struct {
	capturer Capturer
	timeout  time.Duration
	mu       sync.Mutex
}

// NewService validates dependencies and constructs a capture service.
func NewService(capturer Capturer, timeout time.Duration) (*Service, error) {
	if capturer == nil {
		return nil, errors.New("缺少抓包后端")
	}
	if timeout <= 0 {
		return nil, errors.New("抓包超时必须大于 0")
	}
	return &Service{capturer: capturer, timeout: timeout}, nil
}

// Capture waits for a real matching request and returns its authorization.
func (s *Service) Capture(ctx context.Context) (Report, error) {
	if !s.mu.TryLock() {
		return Report{}, errors.New("已有抓包任务运行中")
	}
	defer s.mu.Unlock()
	ctx, cancel := context.WithTimeout(ctx, s.timeout)
	defer cancel()
	report, err := s.capturer.Capture(ctx)
	if err != nil {
		return report, fmt.Errorf("抓包会话: %w", err)
	}
	return report, nil
}
