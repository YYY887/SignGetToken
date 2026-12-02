package certificate

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"os"
	"sync"
	"time"

	domain "checkin-diagnostics/internal/domain/certificate"
)

// Trust manages this CA in the operating system's certificate store.
type Trust interface {
	Installed([]byte) (bool, error)
	Install([]byte) error
	Remove([]byte) error
}

// Service manages CA installation, status, renewal, and explicit removal.
type Service struct {
	store *Store
	trust Trust
	mu    sync.Mutex
}

// NewService validates the storage and trust dependencies.
func NewService(store *Store, trust Trust) (*Service, error) {
	if store == nil || trust == nil {
		return nil, errors.New("缺少证书存储或信任管理依赖")
	}
	return &Service{store: store, trust: trust}, nil
}

// Status checks the actual OS trust store.
func (s *Service) Status(ctx context.Context) (domain.Status, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return domain.Status{}, err
	}
	ca, err := s.store.Read()
	if errors.Is(err, os.ErrNotExist) {
		return domain.Status{}, nil
	}
	if err != nil {
		return domain.Status{}, err
	}
	return s.status(ca)
}

// Install creates and trusts the CA, renewing it when expired.
func (s *Service) Install(ctx context.Context) (domain.Status, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return domain.Status{}, err
	}
	ca, err := s.store.Ensure()
	if err != nil {
		return domain.Status{}, err
	}
	if time.Now().After(ca.Certificate.NotAfter) {
		if err := s.trust.Remove(ca.Certificate.Raw); err != nil {
			return domain.Status{}, err
		}
		ca, err = s.store.Renew()
		if err != nil {
			return domain.Status{}, err
		}
	}
	installed, err := s.trust.Installed(ca.Certificate.Raw)
	if err != nil {
		return domain.Status{}, err
	}
	if !installed {
		if err := s.trust.Install(ca.Certificate.Raw); err != nil {
			return domain.Status{}, err
		}
	}
	return s.status(ca)
}

// Remove removes only this application's certificate trust and retains its files.
func (s *Service) Remove(ctx context.Context) (domain.Status, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return domain.Status{}, err
	}
	ca, err := s.store.Read()
	if errors.Is(err, os.ErrNotExist) {
		return domain.Status{}, nil
	}
	if err != nil {
		return domain.Status{}, err
	}
	if err := s.trust.Remove(ca.Certificate.Raw); err != nil {
		return domain.Status{}, err
	}
	return s.status(ca)
}

func (s *Service) status(ca *Authority) (domain.Status, error) {
	installed, err := s.trust.Installed(ca.Certificate.Raw)
	if err != nil {
		return domain.Status{}, err
	}
	hash := sha256.Sum256(ca.Certificate.Raw)
	return domain.Status{Available: true, Installed: installed, Expired: time.Now().After(ca.Certificate.NotAfter),
		ExpiresAt: ca.Certificate.NotAfter, Fingerprint: hex.EncodeToString(hash[:])}, nil
}
