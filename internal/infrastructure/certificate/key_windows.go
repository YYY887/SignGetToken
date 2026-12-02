package certificate

import (
	"errors"
	"runtime"
	"syscall"
	"unsafe"
)

var (
	crypt      = syscall.NewLazyDLL("crypt32.dll")
	protect    = crypt.NewProc("CryptProtectData")
	unprotect  = crypt.NewProc("CryptUnprotectData")
	freeMemory = syscall.NewLazyDLL("kernel32.dll").NewProc("LocalFree")
)

type dataBlob struct {
	Size uint32
	Data *byte
}

func protectKey(data []byte) ([]byte, string, error) {
	result, err := transformKey(data, protect)
	return result, "windows-dpapi", err
}

func unprotectKey(data []byte, protection string) ([]byte, error) {
	if protection != "windows-dpapi" {
		return nil, errors.New("未知的私钥保护方式")
	}
	return transformKey(data, unprotect)
}

func transformKey(data []byte, operation *syscall.LazyProc) ([]byte, error) {
	if len(data) == 0 {
		return nil, errors.New("CA 私钥数据为空")
	}
	input := dataBlob{Size: uint32(len(data)), Data: &data[0]}
	var output dataBlob
	// CRYPTPROTECT_UI_FORBIDDEN keeps key protection scoped to this Windows user.
	ok, _, err := operation.Call(uintptr(unsafe.Pointer(&input)), 0, 0, 0, 0, 1, uintptr(unsafe.Pointer(&output)))
	runtime.KeepAlive(data)
	if ok == 0 {
		return nil, err
	}
	defer freeMemory.Call(uintptr(unsafe.Pointer(output.Data)))
	return append([]byte(nil), unsafe.Slice(output.Data, int(output.Size))...), nil
}
