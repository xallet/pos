package kernel

import (
	"testing"
	"time"
)

type passkeyStoreProbe struct{}

func (passkeyStoreProbe) ListPasskeyCredentials(string) ([]PasskeyCredentialRecord, error) {
	return nil, nil
}
func (passkeyStoreProbe) CountPasskeyCredentials(string) (int, error)        { return 0, nil }
func (passkeyStoreProbe) PutPasskeyCredential(PasskeyCredentialRecord) error { return nil }
func (passkeyStoreProbe) TouchPasskeyCredential(string, string, []byte, time.Time) (bool, error) {
	return false, nil
}
func (passkeyStoreProbe) SavePasskeyCeremony(PasskeyCeremonyRecord) error { return nil }
func (passkeyStoreProbe) ConsumePasskeyCeremony(string, string, time.Time) (PasskeyCeremonyRecord, error) {
	return PasskeyCeremonyRecord{}, nil
}
func (passkeyStoreProbe) CreateIdentitySession(IdentitySessionRecord) error { return nil }
func (passkeyStoreProbe) AuthorizeIdentitySession([]byte, time.Time) (bool, error) {
	return false, nil
}

func TestPasskeyStoreIsAStableKernelBoundary(t *testing.T) {
	var _ PasskeyStore = passkeyStoreProbe{}
}
