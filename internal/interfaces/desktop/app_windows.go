// Package desktop exposes application commands to the Wails frontend.
package desktop

import (
	"context"
	"errors"
	"time"

	application "checkin-diagnostics/internal/application/desktop"
	"github.com/wailsapp/wails/v2/pkg/runtime"
)

// TutorialURL is the exact WeChat authorization link supplied for the tutorial.
const TutorialURL = "https://open.weixin.qq.com/connect/oauth2/authorize?appid=wx312828c5c278c93c&redirect_uri=https%3A%2F%2Fxhbcs.henau.edu.cn&response_type=code&scope=snsapi_userinfo&state=e2d79c94-b89b-4647-aec5-26a2f1956769&connect_redirect=1#wechat_redirect"

// App adapts desktop bindings to the capture controller.
type App struct {
	service *application.Service
	ctx     context.Context
}

// NewApp creates the Wails binding adapter.
func NewApp(service *application.Service) (*App, error) {
	if service == nil {
		return nil, errors.New("缺少桌面服务")
	}
	return &App{service: service}, nil
}

// Startup connects the runtime context and state events.
func (a *App) Startup(ctx context.Context) {
	a.ctx = ctx
	a.service.Subscribe(func(state application.State) { runtime.EventsEmit(ctx, "capture:state", state) })
}

// BeforeClose waits for proxy cleanup while the window is still alive.
func (a *App) BeforeClose(context.Context) bool {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	if err := a.service.WaitStopped(ctx); err != nil {
		return true
	}
	return false
}

// GetState refreshes the OS certificate status and returns the UI snapshot.
func (a *App) GetState() application.State {
	a.service.RefreshCertificate(a.ctx)
	return a.service.State()
}

// StartCapture starts a real capture without blocking the interface.
func (a *App) StartCapture() error { return a.service.Start(a.ctx) }

// StopCapture initiates proxy restoration.
func (a *App) StopCapture() { a.service.Stop() }

// InstallCertificate installs this application's reusable CA.
func (a *App) InstallCertificate() error { return a.service.ChangeCertificate(a.ctx, true) }

// RemoveCertificate removes this application's CA from the trust store.
func (a *App) RemoveCertificate() error { return a.service.ChangeCertificate(a.ctx, false) }

// CopyToken copies only the value after the Bearer prefix.
func (a *App) CopyToken() error {
	token := a.service.State().Token
	if token == "" {
		return errors.New("还没有可复制的 Token")
	}
	return runtime.ClipboardSetText(a.ctx, token)
}

// CopyTutorialLink copies the supplied WeChat URL.
func (a *App) CopyTutorialLink() error { return runtime.ClipboardSetText(a.ctx, TutorialURL) }
