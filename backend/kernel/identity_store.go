package kernel

// IdentityStore is the durable persistence boundary for Entity identity and
// provider-account records. Validation, trust checks, auditing, and event
// routing remain in the runtime control plane; this contract contains only
// neutral record reads and writes.
type IdentityStore interface {
	GetEntity() (Entity, error)
	PutEntity(Entity) (Entity, error)

	ListAccountLinks() ([]AccountLink, error)
	GetAccountLink(id string) (AccountLink, error)
	FindAccountLink(entityID, provider, providerAccountID string) (AccountLink, error)
	PutAccountLink(AccountLink) (AccountLink, error)

	ListAccountBindings(accountLinkID string) ([]AccountBinding, error)
	GetAccountBinding(id string) (AccountBinding, error)
	FindActiveAccountBinding(accountLinkID, nodeID, adapterID string) (AccountBinding, error)
	PutAccountBinding(AccountBinding) (AccountBinding, error)
}
