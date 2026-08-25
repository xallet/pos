package kernel

import "testing"

type identityStoreProbe struct{}

func (identityStoreProbe) GetEntity() (Entity, error)                 { return Entity{}, nil }
func (identityStoreProbe) PutEntity(Entity) (Entity, error)           { return Entity{}, nil }
func (identityStoreProbe) ListAccountLinks() ([]AccountLink, error)   { return nil, nil }
func (identityStoreProbe) GetAccountLink(string) (AccountLink, error) { return AccountLink{}, nil }
func (identityStoreProbe) FindAccountLink(string, string, string) (AccountLink, error) {
	return AccountLink{}, nil
}
func (identityStoreProbe) PutAccountLink(AccountLink) (AccountLink, error) {
	return AccountLink{}, nil
}
func (identityStoreProbe) ListAccountBindings(string) ([]AccountBinding, error) { return nil, nil }
func (identityStoreProbe) GetAccountBinding(string) (AccountBinding, error) {
	return AccountBinding{}, nil
}
func (identityStoreProbe) FindActiveAccountBinding(string, string, string) (AccountBinding, error) {
	return AccountBinding{}, nil
}
func (identityStoreProbe) PutAccountBinding(AccountBinding) (AccountBinding, error) {
	return AccountBinding{}, nil
}

func TestIdentityStoreIsAStableKernelBoundary(t *testing.T) {
	var _ IdentityStore = identityStoreProbe{}
}
