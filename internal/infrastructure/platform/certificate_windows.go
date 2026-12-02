package platform

import (
	"bytes"
	"runtime"
	"syscall"
	"unsafe"
)

var deleteCertificate = syscall.NewLazyDLL("crypt32.dll").NewProc("CertDeleteCertificateFromStore")

func openRootStore() (syscall.Handle, error) {
	name, err := syscall.UTF16PtrFromString("ROOT")
	if err != nil {
		return 0, err
	}
	// CERT_STORE_PROV_SYSTEM_W, CURRENT_USER, OPEN_EXISTING.
	store, err := syscall.CertOpenStore(10, 0, 0, 0x00010000|0x00004000, uintptr(unsafe.Pointer(name)))
	runtime.KeepAlive(name)
	return store, err
}

func trustCertificate(der []byte) error {
	store, err := openRootStore()
	if err != nil {
		return err
	}
	defer syscall.CertCloseStore(store, 0)
	certificate, err := syscall.CertCreateCertificateContext(1, &der[0], uint32(len(der)))
	if err != nil {
		return err
	}
	defer syscall.CertFreeCertificateContext(certificate)
	return syscall.CertAddCertificateContextToStore(store, certificate, 1, nil)
}

func untrustCertificate(der []byte) error {
	store, err := openRootStore()
	if err != nil {
		return err
	}
	defer syscall.CertCloseStore(store, 0)
	current, err := findCertificate(store, der)
	if err != nil || current == nil {
		return err
	}
	ok, _, callErr := deleteCertificate.Call(uintptr(unsafe.Pointer(current)))
	if ok == 0 {
		return callErr
	}
	return nil
}

func certificateInstalled(der []byte) (bool, error) {
	store, err := openRootStore()
	if err != nil {
		return false, err
	}
	defer syscall.CertCloseStore(store, 0)
	current, err := findCertificate(store, der)
	if err != nil || current == nil {
		return false, err
	}
	syscall.CertFreeCertificateContext(current)
	return true, nil
}

func findCertificate(store syscall.Handle, der []byte) (*syscall.CertContext, error) {
	var previous *syscall.CertContext
	for {
		current, err := syscall.CertEnumCertificatesInStore(store, previous)
		if err != nil {
			if err == syscall.Errno(0x80092004) {
				return nil, nil
			}
			return nil, err
		}
		if current == nil {
			return nil, nil
		}
		encoded := unsafe.Slice(current.EncodedCert, int(current.Length))
		if bytes.Equal(encoded, der) {
			return current, nil
		}
		previous = current
	}
}
