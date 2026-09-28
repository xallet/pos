package kernel

// LoadAuthorizationStore is the durable persistence boundary for grants and
// approvals governing actions against a Worker Load or Pocket. Runtime policy
// decides whether an action matches a grant and whether an approval may be
// issued; this contract stores the neutral authorization records.
type LoadAuthorizationStore interface {
	ListLoadGrants() ([]LoadGrant, error)
	GetLoadGrant(id string) (LoadGrant, error)
	PutLoadGrant(LoadGrant) error

	FindLoadApproval(grantID, loadID string, revision int, action string) (LoadApproval, error)
	ListLoadApprovals() ([]LoadApproval, error)
	GetLoadApproval(id string) (LoadApproval, error)
	PutLoadApproval(LoadApproval) error
}
