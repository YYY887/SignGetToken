// Package certificate describes local certificate trust state.
package certificate

import "time"

// Status is the current user's trust state for this application's CA.
type Status struct {
	Available   bool      `json:"available"`
	Installed   bool      `json:"installed"`
	Expired     bool      `json:"expired"`
	ExpiresAt   time.Time `json:"expiresAt"`
	Fingerprint string    `json:"fingerprint"`
}
