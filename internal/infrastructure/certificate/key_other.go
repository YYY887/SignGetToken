//go:build !windows

package certificate

import "errors"

func protectKey(data []byte) ([]byte, string, error) { return data, "", nil }
func unprotectKey([]byte, string) ([]byte, error) {
	return nil, errors.New("该 CA 的私钥由 Windows 用户保护，请使用 Windows 版本运行")
}
