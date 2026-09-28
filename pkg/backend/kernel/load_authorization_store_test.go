package kernel

import "testing"

type loadAuthorizationStoreProbe struct{}

func (loadAuthorizationStoreProbe) ListLoadGrants() ([]LoadGrant, error) { return nil, nil }
func (loadAuthorizationStoreProbe) GetLoadGrant(string) (LoadGrant, error) {
	return LoadGrant{}, nil
}
func (loadAuthorizationStoreProbe) PutLoadGrant(LoadGrant) error { return nil }
func (loadAuthorizationStoreProbe) FindLoadApproval(string, string, int, string) (LoadApproval, error) {
	return LoadApproval{}, nil
}
func (loadAuthorizationStoreProbe) ListLoadApprovals() ([]LoadApproval, error) { return nil, nil }
func (loadAuthorizationStoreProbe) GetLoadApproval(string) (LoadApproval, error) {
	return LoadApproval{}, nil
}
func (loadAuthorizationStoreProbe) PutLoadApproval(LoadApproval) error { return nil }

func TestLoadAuthorizationStoreIsAStableKernelBoundary(t *testing.T) {
	var _ LoadAuthorizationStore = loadAuthorizationStoreProbe{}
}
