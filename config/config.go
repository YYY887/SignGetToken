// Package config loads and validates capture settings.
package config

import (
	"errors"
	"flag"
	"io"
	"net"
	"net/url"
	"runtime"
	"strconv"
	"time"
)

// Config contains the settings shared by command-line and desktop callers.
type Config struct {
	Target           string
	Listen           string
	DataDir          string
	Upstream         string
	Timeout          time.Duration
	IOTimeout        time.Duration
	SystemProxy      bool
	InstallCert      bool
	RemoveCertOnExit bool
	Recover          bool
	JSON             bool
}

// Default returns the capture settings for the current operating system.
func Default() Config {
	return Config{
		Target:      "https://xhbcs.henau.edu.cn",
		Listen:      "127.0.0.1:8899",
		DataDir:     ".capture",
		Timeout:     3 * time.Minute,
		IOTimeout:   30 * time.Second,
		SystemProxy: runtime.GOOS == "windows",
		InstallCert: runtime.GOOS == "windows",
	}
}

// Parse loads command-line overrides and validates the resulting configuration.
func Parse(args []string, output io.Writer) (Config, error) {
	cfg := Default()
	flags := flag.NewFlagSet("checkin-diagnostics", flag.ContinueOnError)
	flags.SetOutput(output)
	flags.StringVar(&cfg.Target, "target", cfg.Target, "目标 HTTPS 域名 URL，匹配该域名所有路径")
	flags.StringVar(&cfg.Listen, "listen", cfg.Listen, "本地代理监听地址")
	flags.StringVar(&cfg.DataDir, "data-dir", cfg.DataDir, "证书与代理恢复文件目录")
	flags.StringVar(&cfg.Upstream, "upstream", "", "上游 HTTP(S) 代理，留空沿用原系统代理，direct 表示直连")
	flags.DurationVar(&cfg.Timeout, "timeout", cfg.Timeout, "等待真实请求的最长时间")
	flags.DurationVar(&cfg.IOTimeout, "io-timeout", cfg.IOTimeout, "单次连接与转发超时")
	flags.BoolVar(&cfg.SystemProxy, "system-proxy", cfg.SystemProxy, "自动设置并恢复 Windows 当前用户代理")
	flags.BoolVar(&cfg.InstallCert, "install-cert", cfg.InstallCert, "自动信任本程序 CA，默认保留")
	flags.BoolVar(&cfg.RemoveCertOnExit, "remove-cert-on-exit", false, "退出时移除本程序 CA 的信任")
	flags.BoolVar(&cfg.Recover, "recover", false, "恢复异常退出前的代理和证书状态")
	flags.BoolVar(&cfg.JSON, "json", false, "以 JSON 输出完整抓取结果")
	if err := flags.Parse(args); err != nil {
		return Config{}, err
	}
	if flags.NArg() != 0 {
		return Config{}, errors.New("不接受位置参数")
	}
	return cfg, cfg.Validate()
}

// Validate checks target, listener, and timeout settings.
func (c Config) Validate() error {
	if c.Timeout <= 0 || c.IOTimeout <= 0 {
		return errors.New("等待和转发超时必须大于 0")
	}
	u, err := url.Parse(c.Target)
	if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || u.Fragment != "" || u.RawQuery != "" || u.Opaque != "" {
		return errors.New("target 必须是包含主机的 HTTPS URL，且不含凭据、查询参数或片段")
	}
	if u.Port() != "" {
		port, err := strconv.Atoi(u.Port())
		if err != nil || port < 1 || port > 65535 {
			return errors.New("target 端口无效")
		}
	}
	host, port, err := net.SplitHostPort(c.Listen)
	if err != nil || !net.ParseIP(host).IsLoopback() || port == "" {
		return errors.New("listen 必须使用本机回环 IP 和端口，例如 127.0.0.1:8899")
	}
	n, err := strconv.Atoi(port)
	if err != nil || n < 1 || n > 65535 {
		return errors.New("listen 端口必须为 1 到 65535")
	}
	if c.DataDir == "" {
		return errors.New("data-dir 不能为空")
	}
	if c.Upstream != "" && c.Upstream != "direct" {
		p, err := url.Parse(c.Upstream)
		if err != nil || (p.Scheme != "http" && p.Scheme != "https") || p.Hostname() == "" || (p.Path != "" && p.Path != "/") || p.RawQuery != "" || p.Fragment != "" {
			return errors.New("upstream 必须为 HTTP(S) 代理 URL 或 direct")
		}
		if p.Port() != "" {
			port, err := strconv.Atoi(p.Port())
			if err != nil || port < 1 || port > 65535 {
				return errors.New("upstream 端口无效")
			}
		}
	}
	return nil
}
