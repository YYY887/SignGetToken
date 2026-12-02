package diagnostics

import "time"

// Report contains the first matching request after response forwarding finishes.
type Report struct {
	Method        string    `json:"method"`
	URL           string    `json:"url"`
	Authorization string    `json:"authorization"`
	Token         string    `json:"token"`
	StatusCode    int       `json:"statusCode"`
	ObservedAt    time.Time `json:"observedAt"`
}
