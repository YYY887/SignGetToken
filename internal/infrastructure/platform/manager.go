// Package platform manages temporary proxy and certificate settings.
package platform

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"

	"checkin-diagnostics/config"
)

// ProxySettings is a restorable snapshot of the Windows LAN proxy configuration.
type ProxySettings struct {
	Flags         uint32 `json:"flags"`
	Server        string `json:"server"`
	Bypass        string `json:"bypass"`
	AutoConfigURL string `json:"autoConfigURL"`
}

type backup struct {
	Version     int            `json:"version"`
	Proxy       *ProxySettings `json:"proxy,omitempty"`
	Certificate []byte         `json:"certificate,omitempty"`
}

// Manager holds a process lock until proxy and certificate cleanup completes.
type Manager struct {
	cfg  config.Config
	log  *slog.Logger
	lock *os.File
}

// NewManager acquires exclusive ownership of the state directory.
func NewManager(cfg config.Config, logger *slog.Logger) (*Manager, error) {
	if logger == nil {
		return nil, errors.New("缺少日志记录器")
	}
	if err := cfg.Validate(); err != nil {
		return nil, err
	}
	if err := os.MkdirAll(cfg.DataDir, 0700); err != nil {
		return nil, fmt.Errorf("创建状态目录: %w", err)
	}
	lock, err := lockState(filepath.Join(cfg.DataDir, "session.lock"))
	if err != nil {
		return nil, fmt.Errorf("获取抓包锁，检查是否有其它进程使用该目录: %w", err)
	}
	return &Manager{cfg: cfg, log: logger, lock: lock}, nil
}

// Close releases the state-directory lock.
func (m *Manager) Close() error { return m.lock.Close() }

// Prepare recovers earlier state, saves a backup, then applies temporary settings.
func (m *Manager) Prepare(ctx context.Context, address string, certificate []byte) (Route, error) {
	if err := m.Restore(ctx); err != nil {
		return Route{}, err
	}
	if err := ctx.Err(); err != nil {
		return Route{}, err
	}
	state := backup{Version: 1}
	var route Route
	if m.cfg.SystemProxy {
		original, err := readProxy()
		if err != nil {
			return route, err
		}
		state.Proxy = &original
		route, err = routeFromSettings(original, m.cfg.Upstream)
		if err != nil {
			return route, err
		}
	}
	if m.cfg.Upstream != "" {
		route = explicitRoute(m.cfg.Upstream)
	}
	if err := route.Validate(address); err != nil {
		return route, err
	}
	if m.cfg.InstallCert && m.cfg.RemoveCertOnExit {
		state.Certificate = certificate
	}
	if state.Proxy != nil || len(state.Certificate) > 0 {
		if err := m.save(state); err != nil {
			return route, err
		}
	}
	if m.cfg.InstallCert {
		installed, err := certificateInstalled(certificate)
		if err != nil {
			return route, err
		}
		if !installed {
			if err := trustCertificate(certificate); err != nil {
				return route, fmt.Errorf("安装当前用户根证书: %w", err)
			}
		}
	}
	if state.Proxy != nil {
		if err := writeProxy(ProxySettings{Flags: 3, Server: address, Bypass: "<local>"}); err != nil {
			return route, fmt.Errorf("启用抓包代理: %w", err)
		}
		m.log.Info("系统代理已临时切换，原配置已保存")
	}
	return route, nil
}

// Restore replays a durable backup. It also works after a process crash.
func (m *Manager) Restore(ctx context.Context) error {
	data, err := os.ReadFile(m.backupPath())
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("读取恢复文件: %w", err)
	}
	var state backup
	if err := json.Unmarshal(data, &state); err != nil {
		return fmt.Errorf("恢复文件损坏，已保留: %w", err)
	}
	if state.Version != 1 {
		return errors.New("不支持的恢复文件版本，已保留")
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if state.Proxy != nil {
		if err := writeProxy(*state.Proxy); err != nil {
			return fmt.Errorf("恢复系统代理失败，恢复文件已保留: %w", err)
		}
		m.log.Info("原系统代理已恢复")
	}
	if len(state.Certificate) > 0 {
		if err := untrustCertificate(state.Certificate); err != nil {
			return fmt.Errorf("移除临时根证书失败，恢复文件已保留: %w", err)
		}
		m.log.Info("本次临时根证书已移除")
	}
	return os.Remove(m.backupPath())
}

func (m *Manager) backupPath() string { return filepath.Join(m.cfg.DataDir, "restore.json") }

func (m *Manager) save(state backup) error {
	data, err := json.Marshal(state)
	if err != nil {
		return err
	}
	file, err := os.CreateTemp(m.cfg.DataDir, "restore-*.tmp")
	if err != nil {
		return err
	}
	defer os.Remove(file.Name())
	_, writeErr := file.Write(data)
	syncErr := file.Sync()
	closeErr := file.Close()
	if err := errors.Join(writeErr, syncErr, closeErr); err != nil {
		return fmt.Errorf("保存恢复文件: %w", err)
	}
	return os.Rename(file.Name(), m.backupPath())
}
