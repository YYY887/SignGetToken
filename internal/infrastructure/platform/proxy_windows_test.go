package platform

import (
	"testing"
	"unsafe"
)

func TestReadWinINetSnapshot(t *testing.T) {
	if unsafe.Sizeof(uintptr(0)) == 8 && unsafe.Sizeof(connectionOption{}) != 16 {
		t.Fatal("incorrect WinINet option layout")
	}
	settings, err := readProxy()
	if err != nil {
		t.Fatal(err)
	}
	if settings.Flags & ^uint32(15) != 0 {
		t.Fatalf("unexpected proxy flags: %d", settings.Flags)
	}
}
