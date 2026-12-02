// Package authheader describes authorization header metadata.
package authheader

import "strings"

// Bearer extracts a single unambiguous bearer credential.
func Bearer(values []string) (authorization, token string, ok bool) {
	if len(values) != 1 {
		return "", "", false
	}
	fields := strings.Fields(values[0])
	if len(fields) != 2 || !strings.EqualFold(fields[0], "Bearer") {
		return "", "", false
	}
	return values[0], fields[1], true
}

// Status records whether an authorization header declares a scheme and value.
type Status struct {
	Present      bool   `json:"present"`
	Scheme       string `json:"scheme,omitempty"`
	ValuePresent bool   `json:"valuePresent"`
	Multiple     bool   `json:"multiple,omitempty"`
}

// Inspect reports metadata about the supplied header lines.
func Inspect(values []string) Status {
	status := Status{Present: len(values) > 0, Multiple: len(values) > 1}
	if len(values) != 1 {
		return status
	}

	fields := strings.Fields(values[0])
	if len(fields) == 0 {
		return status
	}

	status.ValuePresent = len(fields) > 1
	switch {
	case strings.EqualFold(fields[0], "Bearer"):
		status.Scheme = "Bearer"
	case strings.EqualFold(fields[0], "Basic"):
		status.Scheme = "Basic"
	case strings.EqualFold(fields[0], "Digest"):
		status.Scheme = "Digest"
	default:
		status.Scheme = "other"
	}
	return status
}
