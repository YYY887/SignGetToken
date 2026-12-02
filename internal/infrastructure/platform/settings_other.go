//go:build !windows

package platform

import "errors"

func certificateInstalled([]byte) (bool, error) { return false, nil }

func readProxy() (ProxySettings, error) {
	return ProxySettings{}, errors.New("自动系统代理需要 Windows 程序，请在 WSL 中运行 ./checkin-diagnostics.exe")
}
func writeProxy(ProxySettings) error {
	return errors.New("恢复 Windows 代理需要运行 Windows 版程序")
}
func trustCertificate([]byte) error {
	return errors.New("自动证书安装需要 Windows 程序；手动模式请设 -install-cert=false")
}
func untrustCertificate([]byte) error {
	return errors.New("移除 Windows 证书需要运行 Windows 版程序")
}
