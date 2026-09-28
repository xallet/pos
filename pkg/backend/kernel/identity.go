package kernel

import "time"

type EntityStatus string
type AccountLinkStatus string
type AccountBindingStatus string
type ApprovalPolicy string
type DeliveryStatus string
type OperationStatus string
type ProfileIdentityKind string
type ProfileIdentityRole string

const (
	EntityActive EntityStatus = "active"

	ProfileIdentityPerson   ProfileIdentityKind = "person"
	ProfileIdentityRecovery ProfileIdentityKind = "recovery"
	ProfileIdentityDelegate ProfileIdentityKind = "delegate"
	ProfileIdentityOwner    ProfileIdentityRole = "owner"
	ProfileIdentityManager  ProfileIdentityRole = "manager"

	AccountPending  AccountLinkStatus    = "pending"
	AccountActive   AccountLinkStatus    = "active"
	AccountDisabled AccountLinkStatus    = "disabled"
	BindingOnline   AccountBindingStatus = "online"
	BindingOffline  AccountBindingStatus = "offline"
	BindingDegraded AccountBindingStatus = "degraded"
	BindingDisabled AccountBindingStatus = "disabled"

	ApprovalAutomatic ApprovalPolicy = "automatic"
	ApprovalEveryTime ApprovalPolicy = "every-time"

	DeliveryPendingApproval DeliveryStatus = "pending_approval"
	DeliveryQueued          DeliveryStatus = "queued"
	DeliveryWaitingTarget   DeliveryStatus = "waiting_target"
	DeliveryDelivering      DeliveryStatus = "delivering"
	DeliveryRetryWait       DeliveryStatus = "retry_wait"
	DeliveryDelivered       DeliveryStatus = "delivered"
	DeliveryFailed          DeliveryStatus = "failed"
	DeliveryRejected        DeliveryStatus = "rejected"

	OperationAccepted         OperationStatus = "accepted"
	OperationRunning          OperationStatus = "running"
	OperationCompleted        OperationStatus = "completed"
	OperationBlocked          OperationStatus = "blocked"
	OperationRequiresApproval OperationStatus = "requires_approval"
	OperationFailed           OperationStatus = "failed"
	OperationCancelled        OperationStatus = "cancelled"
)

// Operation is the durable, user-visible result of a requested v1 action.
// It intentionally stores a normalized outcome rather than provider-native
// diagnostics, credentials, or local host paths.
type Operation struct {
	ID          string          `json:"id"`
	EntityID    string          `json:"entityId"`
	Kind        string          `json:"kind"`
	Subject     string          `json:"subject"`
	Status      OperationStatus `json:"status"`
	Message     string          `json:"message,omitempty"`
	Result      map[string]any  `json:"result,omitempty"`
	CreatedAt   time.Time       `json:"createdAt"`
	UpdatedAt   time.Time       `json:"updatedAt"`
	CompletedAt *time.Time      `json:"completedAt,omitempty"`
}

type Entity struct {
	ID                string       `json:"id"`
	DisplayName       string       `json:"displayName"`
	CoordinatorNodeID string       `json:"coordinatorNodeId,omitempty"`
	Status            EntityStatus `json:"status"`
	CreatedAt         time.Time    `json:"createdAt"`
	UpdatedAt         time.Time    `json:"updatedAt"`
}

type EntityInput struct {
	ID                string `json:"id"`
	DisplayName       string `json:"displayName"`
	CoordinatorNodeID string `json:"coordinatorNodeId,omitempty"`
}

// Profile is the person-facing subject whose digital life is monitored inside
// an Entity. It deliberately does not represent a peer or a provider account.
type Profile struct {
	ID          string    `json:"id"`
	EntityID    string    `json:"entityId"`
	DisplayName string    `json:"displayName"`
	Status      string    `json:"status"`
	CreatedAt   time.Time `json:"createdAt"`
	UpdatedAt   time.Time `json:"updatedAt"`
}

// ProfileIdentity is a managing principal, such as a person, recovery
// principal, or delegate. It is distinct from LocalNodeIdentity, which is
// exclusively a peer signing key.
type ProfileIdentity struct {
	ID        string              `json:"id"`
	EntityID  string              `json:"entityId"`
	Kind      ProfileIdentityKind `json:"kind"`
	Label     string              `json:"label"`
	Status    string              `json:"status"`
	CreatedAt time.Time           `json:"createdAt"`
	UpdatedAt time.Time           `json:"updatedAt"`
}

type ProfileIdentityMembership struct {
	ProfileID  string              `json:"profileId"`
	IdentityID string              `json:"identityId"`
	Role       ProfileIdentityRole `json:"role"`
	CreatedAt  time.Time           `json:"createdAt"`
}

type ProfileInput struct {
	ID          string `json:"id,omitempty"`
	DisplayName string `json:"displayName"`
}

type ProfileIdentityInput struct {
	ID    string              `json:"id,omitempty"`
	Kind  ProfileIdentityKind `json:"kind,omitempty"`
	Label string              `json:"label,omitempty"`
}

// EntitySecurityInput supplies recovery material only while establishing an
// Entity. Leaving RecoveryPhrase empty creates a new Xallet recovery phrase;
// supplying one restores the deterministic Entity it owns. Neither field is
// persisted or returned after setup.
type EntitySecurityInput struct {
	RecoveryPhrase     string `json:"recoveryPhrase,omitempty"`
	RecoveryPassphrase string `json:"recoveryPassphrase,omitempty"`
}

// EntitySecurity exposes recovery readiness without exposing an Entity's
// recovery phrase, passphrase, seed, or derived private keys.
type EntitySecurity struct {
	SeedConfigured          bool      `json:"seedConfigured"`
	RecoveryKitAvailable    bool      `json:"recoveryKitAvailable"`
	SeedFormat              string    `json:"seedFormat,omitempty"`
	EntityFingerprint       string    `json:"entityFingerprint,omitempty"`
	LegacyRecoveryAvailable bool      `json:"legacyRecoveryAvailable,omitempty"`
	UpdatedAt               time.Time `json:"updatedAt,omitempty"`
}

// EntityRecoverySeed is returned once—when Xallet creates a new Entity—so the
// client can make the user back it up. The phrase is never persisted by the
// control plane and is never returned by ordinary reads.
type EntityRecoverySeed struct {
	Schema      string `json:"schema"`
	Phrase      string `json:"phrase"`
	WordCount   int    `json:"wordCount"`
	Fingerprint string `json:"fingerprint"`
}

// EntityPeerAuthorityBinding is a public certificate issued by the
// seed-derived Entity authority. It binds one independently stored peer key to
// the Entity without storing the recovery seed or replacing the peer key.
type EntityPeerAuthorityBinding struct {
	Schema    string    `json:"schema"`
	EntityID  string    `json:"entityId"`
	PeerID    string    `json:"peerId"`
	PeerRole  PeerRole  `json:"peerRole"`
	PublicKey string    `json:"publicKey"`
	IssuedAt  time.Time `json:"issuedAt"`
	Signature string    `json:"signature"`
}

// EntityRecoveryDescriptor is a non-secret, portable companion to a recovery
// phrase. It identifies the Xallet seed format and public Entity material; it
// does not make recovery possible on its own.
type EntityRecoveryDescriptor struct {
	Schema          string                      `json:"schema"`
	EntityID        string                      `json:"entityId"`
	ProfileID       string                      `json:"profileId"`
	IdentityID      string                      `json:"identityId"`
	SeedFormat      string                      `json:"seedFormat"`
	Derivation      string                      `json:"derivation"`
	EntityPublicKey string                      `json:"entityPublicKey"`
	OwnerPublicKey  string                      `json:"ownerPublicKey"`
	Fingerprint     string                      `json:"fingerprint"`
	Coordinator     *EntityPeerAuthorityBinding `json:"coordinator,omitempty"`
	CreatedAt       time.Time                   `json:"createdAt"`
}

// EntityRecoveryBundle is an opaque, passphrase-encrypted portable file. A
// client may offer it for download, but must not inspect or log its cipher text.
type EntityRecoveryBundle struct {
	Schema    string    `json:"schema"`
	EntityID  string    `json:"entityId"`
	CreatedAt time.Time `json:"createdAt"`
	KDF       struct {
		Algorithm  string `json:"algorithm"`
		Iterations int    `json:"iterations"`
		Salt       string `json:"salt"`
	} `json:"kdf"`
	Cipher struct {
		Algorithm  string `json:"algorithm"`
		Nonce      string `json:"nonce"`
		Ciphertext string `json:"ciphertext"`
	} `json:"cipher"`
}

// EntityComputerRegistration reports the immediate local Computer observation
// that follows Entity establishment. A deferred result never rolls back the
// Entity; the daemon will retry through its normal inventory monitor.
type EntityComputerRegistration struct {
	Status     string `json:"status,omitempty"`
	ComputerID string `json:"computerId,omitempty"`
	Message    string `json:"message,omitempty"`
}

type ProfileSetupInput struct {
	Profile  ProfileInput         `json:"profile"`
	Identity ProfileIdentityInput `json:"identity"`
	Security EntitySecurityInput  `json:"security,omitempty"`
}

type ProfileSetup struct {
	Entity               Entity                     `json:"entity"`
	Profile              Profile                    `json:"profile"`
	Identity             ProfileIdentity            `json:"identity"`
	Role                 ProfileIdentityMembership  `json:"membership"`
	Security             EntitySecurity             `json:"security"`
	RecoverySeed         *EntityRecoverySeed        `json:"recoverySeed,omitempty"`
	RecoveryDescriptor   *EntityRecoveryDescriptor  `json:"recoveryDescriptor,omitempty"`
	RecoveryBundle       *EntityRecoveryBundle      `json:"recoveryBundle,omitempty"`
	ComputerRegistration EntityComputerRegistration `json:"computerRegistration,omitempty"`
}

type AccountLink struct {
	ID                string            `json:"id"`
	EntityID          string            `json:"entityId"`
	AdapterID         string            `json:"adapterId"`
	Provider          string            `json:"provider"`
	ProviderAccountID string            `json:"providerAccountId"`
	Label             string            `json:"label"`
	Status            AccountLinkStatus `json:"status"`
	Metadata          map[string]any    `json:"metadata,omitempty"`
	CreatedAt         time.Time         `json:"createdAt"`
	UpdatedAt         time.Time         `json:"updatedAt"`
}

type AccountLinkInput struct {
	ID                string            `json:"id,omitempty"`
	AdapterID         string            `json:"adapterId"`
	Provider          string            `json:"provider"`
	ProviderAccountID string            `json:"providerAccountId"`
	Label             string            `json:"label"`
	Status            AccountLinkStatus `json:"status,omitempty"`
	Metadata          map[string]any    `json:"metadata,omitempty"`
}

type AccountBinding struct {
	ID                string               `json:"id"`
	EntityID          string               `json:"entityId"`
	AccountLinkID     string               `json:"accountLinkId"`
	NodeID            string               `json:"nodeId"`
	AdapterID         string               `json:"adapterId"`
	ProviderAccountID string               `json:"providerAccountId"`
	SessionRef        string               `json:"sessionRef"`
	Capabilities      []string             `json:"capabilities"`
	Status            AccountBindingStatus `json:"status"`
	Priority          int                  `json:"priority"`
	Metadata          map[string]any       `json:"metadata,omitempty"`
	LastSeen          time.Time            `json:"lastSeen"`
	CreatedAt         time.Time            `json:"createdAt"`
	UpdatedAt         time.Time            `json:"updatedAt"`
}

type AccountBindingInput struct {
	ID                string               `json:"id,omitempty"`
	NodeID            string               `json:"nodeId"`
	AdapterID         string               `json:"adapterId"`
	ProviderAccountID string               `json:"providerAccountId,omitempty"`
	SessionRef        string               `json:"sessionRef,omitempty"`
	Capabilities      []string             `json:"capabilities"`
	Status            AccountBindingStatus `json:"status,omitempty"`
	Priority          int                  `json:"priority,omitempty"`
	Metadata          map[string]any       `json:"metadata,omitempty"`
}

type NodeEndpoint struct {
	ID             string     `json:"id"`
	NodeID         string     `json:"nodeId"`
	Capability     string     `json:"capability"`
	URL            string     `json:"url"`
	Enabled        bool       `json:"enabled"`
	LastStatusCode int        `json:"lastStatusCode,omitempty"`
	LastError      string     `json:"lastError,omitempty"`
	LastAttemptAt  *time.Time `json:"lastAttemptAt,omitempty"`
	CreatedAt      time.Time  `json:"createdAt"`
	UpdatedAt      time.Time  `json:"updatedAt"`
}

type NodeEndpointInput struct {
	ID         string `json:"id,omitempty"`
	Capability string `json:"capability"`
	URL        string `json:"url"`
	Enabled    *bool  `json:"enabled,omitempty"`
}

type Grant struct {
	ID            string         `json:"id"`
	EntityID      string         `json:"entityId"`
	Name          string         `json:"name"`
	AccountLinkID string         `json:"accountLinkId"`
	EventTypes    []string       `json:"eventTypes"`
	AllowedFields []string       `json:"allowedFields"`
	Approval      ApprovalPolicy `json:"approval"`
	Enabled       bool           `json:"enabled"`
	RevokedAt     *time.Time     `json:"revokedAt,omitempty"`
	CreatedAt     time.Time      `json:"createdAt"`
	UpdatedAt     time.Time      `json:"updatedAt"`
}

type GrantInput struct {
	ID            string         `json:"id,omitempty"`
	Name          string         `json:"name"`
	AccountLinkID string         `json:"accountLinkId"`
	EventTypes    []string       `json:"eventTypes"`
	AllowedFields []string       `json:"allowedFields"`
	Approval      ApprovalPolicy `json:"approval"`
	Enabled       *bool          `json:"enabled,omitempty"`
}

// ObservationGrant authorizes one Package to publish detailed Computer graph
// records for a Node. Package trust and active composition membership are
// evaluated separately by the kernel.
type ObservationGrant struct {
	ID           string    `json:"id"`
	EntityID     string    `json:"entityId"`
	PackageID    string    `json:"packageId"`
	NodeID       string    `json:"nodeId,omitempty"`
	AllowDetails bool      `json:"allowDetails"`
	Enabled      bool      `json:"enabled"`
	CreatedAt    time.Time `json:"createdAt"`
	UpdatedAt    time.Time `json:"updatedAt"`
}

type ObservationGrantInput struct {
	ID           string `json:"id,omitempty"`
	PackageID    string `json:"packageId"`
	NodeID       string `json:"nodeId,omitempty"`
	AllowDetails *bool  `json:"allowDetails,omitempty"`
	Enabled      *bool  `json:"enabled,omitempty"`
}
