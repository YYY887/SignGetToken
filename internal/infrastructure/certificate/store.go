package certificate

import (
	"bytes"
	"crypto/ecdsa"
	"crypto/x509"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
)

type savedAuthority struct {
	Certificate   []byte `json:"certificate"`
	PrivateKey    []byte `json:"privateKey"`
	KeyProtection string `json:"keyProtection,omitempty"`
}

// Store persists the application's CA in its private data directory.
type Store struct {
	directory string
	mu        sync.Mutex
}

// NewStore constructs a store without creating or installing a certificate.
func NewStore(directory string) *Store { return &Store{directory: directory} }

// Read loads an existing authority and verifies the key matches its certificate.
func (s *Store) Read() (*Authority, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.read()
}

// Ensure loads a CA or creates it on first use.
func (s *Store) Ensure() (*Authority, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	ca, err := s.read()
	if !errors.Is(err, os.ErrNotExist) {
		return ca, err
	}
	return s.create()
}

// Renew replaces an expired authority after its previous trust has been removed.
func (s *Store) Renew() (*Authority, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.create()
}

func (s *Store) read() (*Authority, error) {
	data, err := os.ReadFile(filepath.Join(s.directory, "authority.json"))
	if err != nil {
		return nil, err
	}
	var saved savedAuthority
	if err := json.Unmarshal(data, &saved); err != nil {
		return nil, fmt.Errorf("读取 CA 文件: %w", err)
	}
	cert, err := x509.ParseCertificate(saved.Certificate)
	if err != nil {
		return nil, fmt.Errorf("读取 CA 证书: %w", err)
	}
	keyData := saved.PrivateKey
	if saved.KeyProtection != "" {
		keyData, err = unprotectKey(keyData, saved.KeyProtection)
		if err != nil {
			return nil, fmt.Errorf("解锁 CA 私钥: %w", err)
		}
	}
	privateKey, err := x509.ParsePKCS8PrivateKey(keyData)
	if err != nil {
		return nil, fmt.Errorf("读取 CA 私钥: %w", err)
	}
	key, ok := privateKey.(*ecdsa.PrivateKey)
	if !ok || !cert.IsCA || !cert.BasicConstraintsValid {
		return nil, errors.New("本地 CA 格式无效")
	}
	public, err := x509.MarshalPKIXPublicKey(&key.PublicKey)
	if err != nil {
		return nil, err
	}
	certPublic, err := x509.MarshalPKIXPublicKey(cert.PublicKey)
	if err != nil {
		return nil, err
	}
	if !bytes.Equal(public, certPublic) {
		return nil, errors.New("本地 CA 的证书和私钥不匹配")
	}
	if err := cert.CheckSignatureFrom(cert); err != nil {
		return nil, fmt.Errorf("CA 签名校验失败: %w", err)
	}
	return &Authority{Certificate: cert, key: key}, nil
}

func (s *Store) create() (*Authority, error) {
	ca, err := Generate()
	if err != nil {
		return nil, err
	}
	key, err := x509.MarshalPKCS8PrivateKey(ca.key)
	if err != nil {
		return nil, err
	}
	protected, protection, err := protectKey(key)
	if err != nil {
		return nil, fmt.Errorf("保护 CA 私钥: %w", err)
	}
	data, err := json.Marshal(savedAuthority{Certificate: ca.Certificate.Raw, PrivateKey: protected, KeyProtection: protection})
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(s.directory, 0700); err != nil {
		return nil, err
	}
	file, err := os.CreateTemp(s.directory, "authority-*.tmp")
	if err != nil {
		return nil, err
	}
	defer os.Remove(file.Name())
	_, writeErr := file.Write(data)
	syncErr := file.Sync()
	closeErr := file.Close()
	if err := errors.Join(writeErr, syncErr, closeErr); err != nil {
		return nil, err
	}
	if err := os.Rename(file.Name(), filepath.Join(s.directory, "authority.json")); err != nil {
		return nil, err
	}
	return ca, nil
}
