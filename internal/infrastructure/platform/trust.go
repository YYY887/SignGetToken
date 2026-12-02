package platform

// UserTrust manages the application's CA in the current user's root store.
type UserTrust struct{}

// Installed checks for an exact certificate match.
func (UserTrust) Installed(der []byte) (bool, error) { return certificateInstalled(der) }

// Install adds a certificate to the current user's root store.
func (UserTrust) Install(der []byte) error { return trustCertificate(der) }

// Remove deletes an exact certificate match.
func (UserTrust) Remove(der []byte) error { return untrustCertificate(der) }
