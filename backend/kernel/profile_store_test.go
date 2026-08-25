package kernel

import "testing"

type profileStoreProbe struct{}

func (profileStoreProbe) GetProfile(string) (Profile, error) { return Profile{}, nil }
func (profileStoreProbe) GetActiveProfileIdentity(string, string) (ProfileIdentity, error) {
	return ProfileIdentity{}, nil
}
func (profileStoreProbe) GetProfileSetup(string) (ProfileRecordSet, error) {
	return ProfileRecordSet{}, nil
}
func (profileStoreProbe) GetEntitySeed(string) (EntitySeedRecord, error) {
	return EntitySeedRecord{}, nil
}

func (profileStoreProbe) GetEntitySecurity(string) (EntitySecurityRecord, error) {
	return EntitySecurityRecord{}, nil
}
func (profileStoreProbe) PutProfileSetup(ProfileRecordSet) error { return nil }

func TestProfileStoreIsAStableKernelBoundary(t *testing.T) {
	var _ ProfileStore = profileStoreProbe{}
}
