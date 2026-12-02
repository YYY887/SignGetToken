package capture

import (
	"checkin-diagnostics/internal/infrastructure/certificate"
	"crypto/tls"
)

type authority struct {
	der  []byte
	leaf tls.Certificate
}

func newAuthority(host string) (authority, error) {
	ca, err := certificate.Generate()
	if err != nil {
		return authority{}, err
	}
	leaf, err := ca.Issue(host)
	return authority{der: ca.Certificate.Raw, leaf: leaf}, err
}
