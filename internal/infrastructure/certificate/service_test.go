package certificate

import (
	"bytes"
	"context"
	"crypto/sha256"
	"crypto/x509"
	"sync"
	"testing"
)

type testTrust struct {
	mu           sync.Mutex
	certificates map[[32]byte]bool
	installs     int
}

func (t *testTrust) Installed(der []byte) (bool, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.certificates[sha256.Sum256(der)], nil
}
func (t *testTrust) Install(der []byte) error {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.certificates[sha256.Sum256(der)] = true
	t.installs++
	return nil
}
func (t *testTrust) Remove(der []byte) error {
	t.mu.Lock()
	defer t.mu.Unlock()
	delete(t.certificates, sha256.Sum256(der))
	return nil
}

func TestReusableAuthorityAndExplicitTrustRemoval(t *testing.T) {
	directory := t.TempDir()
	store := NewStore(directory)
	trust := &testTrust{certificates: make(map[[32]byte]bool)}
	service, err := NewService(store, trust)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	before, err := service.Status(ctx)
	if err != nil || before.Available || before.Installed {
		t.Fatal("missing CA was reported as installed")
	}
	first, err := service.Install(ctx)
	if err != nil || !first.Installed {
		t.Fatalf("installation failed: %v", err)
	}
	ca, err := store.Read()
	if err != nil {
		t.Fatal(err)
	}
	reopened, err := NewStore(directory).Read()
	if err != nil || !bytes.Equal(ca.Certificate.Raw, reopened.Certificate.Raw) {
		t.Fatal("authority was replaced across launches")
	}
	leaf, err := reopened.Issue("xhbcs.henau.edu.cn")
	if err != nil {
		t.Fatal(err)
	}
	cert, err := x509.ParseCertificate(leaf.Certificate[0])
	if err != nil {
		t.Fatal(err)
	}
	roots := x509.NewCertPool()
	roots.AddCert(ca.Certificate)
	if _, err := cert.Verify(x509.VerifyOptions{Roots: roots, DNSName: "xhbcs.henau.edu.cn"}); err != nil {
		t.Fatal(err)
	}
	if _, err := service.Install(ctx); err != nil || trust.installs != 1 {
		t.Fatal("repeated installation was not idempotent")
	}
	removed, err := service.Remove(ctx)
	if err != nil || removed.Installed {
		t.Fatal("certificate trust was not removed")
	}
	reinstalled, err := service.Install(ctx)
	if err != nil || !reinstalled.Installed || reinstalled.Fingerprint != first.Fingerprint || trust.installs != 2 {
		t.Fatal("reinstall did not reuse the application's certificate")
	}
}
