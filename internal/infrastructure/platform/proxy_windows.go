package platform

import (
	"fmt"
	"runtime"
	"syscall"
	"unsafe"
)

var (
	wininet     = syscall.NewLazyDLL("wininet.dll")
	queryOption = wininet.NewProc("InternetQueryOptionW")
	setOption   = wininet.NewProc("InternetSetOptionW")
	globalFree  = syscall.NewLazyDLL("kernel32.dll").NewProc("GlobalFree")
)

// The uint64 union gives the required pointer/FILETIME size on Windows.
type connectionOption struct {
	Kind  uint32
	Value uint64
}

type connectionOptions struct {
	Size       uint32
	Connection *uint16
	Count      uint32
	Error      uint32
	Options    *connectionOption
}

func readProxy() (ProxySettings, error) {
	options := []connectionOption{{Kind: 10}, {Kind: 2}, {Kind: 3}, {Kind: 4}}
	list := connectionOptions{Count: uint32(len(options)), Options: &options[0]}
	list.Size = uint32(unsafe.Sizeof(list))
	size := list.Size
	ok, _, callErr := queryOption.Call(0, 75, uintptr(unsafe.Pointer(&list)), uintptr(unsafe.Pointer(&size)))
	if ok == 0 {
		return ProxySettings{}, fmt.Errorf("查询 WinINet 代理: %w", callErr)
	}
	strings := make([]string, 3)
	for i := 1; i < len(options); i++ {
		ptr := *(**uint16)(unsafe.Pointer(&options[i].Value))
		if ptr == nil {
			continue
		}
		chars := make([]uint16, 0, 128)
		for n := 0; n < 32768; n++ {
			char := *(*uint16)(unsafe.Add(unsafe.Pointer(ptr), uintptr(n)*2))
			if char == 0 {
				break
			}
			chars = append(chars, char)
		}
		strings[i-1] = syscall.UTF16ToString(chars)
		globalFree.Call(uintptr(unsafe.Pointer(ptr)))
	}
	return ProxySettings{Flags: uint32(options[0].Value), Server: strings[0], Bypass: strings[1], AutoConfigURL: strings[2]}, nil
}

func writeProxy(settings ProxySettings) error {
	options := []connectionOption{{Kind: 1, Value: uint64(settings.Flags)}, {Kind: 2}, {Kind: 3}, {Kind: 4}}
	texts := make([]*uint16, 0, 3)
	for i, text := range []string{settings.Server, settings.Bypass, settings.AutoConfigURL} {
		ptr, err := syscall.UTF16PtrFromString(text)
		if err != nil {
			return err
		}
		texts = append(texts, ptr)
		*(**uint16)(unsafe.Pointer(&options[i+1].Value)) = ptr
	}
	list := connectionOptions{Count: uint32(len(options)), Options: &options[0]}
	list.Size = uint32(unsafe.Sizeof(list))
	ok, _, callErr := setOption.Call(0, 75, uintptr(unsafe.Pointer(&list)), uintptr(list.Size))
	runtime.KeepAlive(texts)
	if ok == 0 {
		return fmt.Errorf("写入 WinINet 代理: %w", callErr)
	}
	for _, option := range []uintptr{39, 37} {
		if ok, _, err := setOption.Call(0, option, 0, 0); ok == 0 {
			return fmt.Errorf("刷新 WinINet 代理: %w", err)
		}
	}
	return nil
}
