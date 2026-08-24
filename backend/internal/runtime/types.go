package runtime

import (
	"encoding/json"
	"fmt"
	"time"
)

type HostKind string

const (
	HostDesktop      HostKind = "desktop"
	HostWebExtension HostKind = "web-extension"
	HostMobile       HostKind = "mobile"
)

// NodeKind describes the place in an Entity's computer topology. A Host Node
// is the Entity's primary computer; a Guest Node is connected to that Entity
// through a Host or another Guest. Link peers are attached to a Node and do
// not create another Node by themselves.
type NodeKind string

const (
	NodeKindHost  NodeKind = "host"
	NodeKindGuest NodeKind = "guest"
)

// PeerRole describes the function of one runtime participant beneath a Node.
type PeerRole string

const (
	PeerRoleMain PeerRole = "main"
	PeerRoleSync PeerRole = "sync"
	PeerRoleLink PeerRole = "link"
)

type NodePlacement string

const (
	NodePlacementDevice NodePlacement = "device"
	NodePlacementRemote NodePlacement = "remote"
)

type NodeTrustLevel string

const (
	NodeTrustUntrusted NodeTrustLevel = "untrusted"
	NodeTrustPaired    NodeTrustLevel = "paired"
	NodeTrustTrusted   NodeTrustLevel = "trusted"
)

type ControlEventKind string

const (
	ControlEventNodeRegistered          ControlEventKind = "NODE_REGISTERED"
	ControlEventNodeSeen                ControlEventKind = "NODE_SEEN"
	ControlEventBrowserContextAvailable ControlEventKind = "BROWSER_CONTEXT_AVAILABLE"
)

type DriverKind string

const (
	DriverOCI            DriverKind = "oci"
	DriverProcess        DriverKind = "process"
	DriverExtensionSpoke DriverKind = "extension-spoke"
	DriverWebContainer   DriverKind = "webcontainer"
	DriverNodePod        DriverKind = "nodepod"
	DriverDeployCommand  DriverKind = "deploy-command"
	DriverRemoteControl  DriverKind = "remote-control"
	// DriverBrowserContext is a proxy Load. It represents Xallet's approved
	// connection to a paired browser context, never the browser process itself.
	DriverBrowserContext DriverKind = "browser-context"
	DriverVirtualMachine DriverKind = "virtual-machine"
	DriverDevContainer   DriverKind = "devcontainer"
	DriverScriptedLoad   DriverKind = "scripted-load"
)

type VMHypervisor string

const (
	HypervisorVirtualization VMHypervisor = "vz"
	HypervisorQEMU           VMHypervisor = "qemu"
	HypervisorLima           VMHypervisor = "lima"
	HypervisorUTM            VMHypervisor = "utm"
	HypervisorDeployCommand  VMHypervisor = "deploy-command"
)

type LoadStatus string
type HealthStatus string

const (
	StatusStopped          LoadStatus = "stopped"
	StatusStarting         LoadStatus = "starting"
	StatusRunning          LoadStatus = "running"
	StatusStopping         LoadStatus = "stopping"
	StatusFailed           LoadStatus = "failed"
	StatusUnsupported      LoadStatus = "unsupported"
	StatusApprovalRequired LoadStatus = "approval-required"
	StatusBlocked          LoadStatus = "blocked"
	LoadCreated            LoadStatus = "created"
	LoadRunning            LoadStatus = StatusRunning
	LoadStopped            LoadStatus = StatusStopped
	LoadFailed             LoadStatus = StatusFailed

	HealthUnknown       HealthStatus = "unknown"
	HealthStarting      HealthStatus = "starting"
	HealthHealthy       HealthStatus = "healthy"
	HealthUnhealthy     HealthStatus = "unhealthy"
	HealthNotConfigured HealthStatus = "not-configured"
)

type Port struct {
	Name     string `json:"name"`
	Port     int    `json:"port"`
	Protocol string `json:"protocol"`
}

type Secret struct {
	Key         string `json:"key"`
	Label       string `json:"label"`
	Required    bool   `json:"required"`
	Description string `json:"description,omitempty"`
}

type HealthCheck struct {
	URL     string `json:"url,omitempty"`
	Command string `json:"command,omitempty"`
}

type RestartPolicy struct {
	Mode               string `json:"mode,omitempty"`
	MaxAttempts        int    `json:"maxAttempts,omitempty"`
	BaseDelaySeconds   int    `json:"baseDelaySeconds,omitempty"`
	MaxDelaySeconds    int    `json:"maxDelaySeconds,omitempty"`
	UnhealthyThreshold int    `json:"unhealthyThreshold,omitempty"`
}

type Driver struct {
	Kind           DriverKind        `json:"kind"`
	Command        string            `json:"command,omitempty"`
	Args           []string          `json:"args,omitempty"`
	CWD            string            `json:"cwd,omitempty"`
	Action         string            `json:"action,omitempty"`
	Environment    map[string]string `json:"environment,omitempty"`
	Detached       bool              `json:"detached,omitempty"`
	TimeoutSeconds int               `json:"timeoutSeconds,omitempty"`
	Reason         string            `json:"reason,omitempty"`
	Provider       string            `json:"provider,omitempty"`
	Component      string            `json:"component,omitempty"`
	PluginVersion  string            `json:"pluginVersion,omitempty"`
	Project        string            `json:"project,omitempty"`
	RemoveCommand  string            `json:"removeCommand,omitempty"`
	RemoveArgs     []string          `json:"removeArgs,omitempty"`
	Package        string            `json:"package,omitempty"`
	// Binary is a privacy-safe executable name used to verify that a scripted
	// service actually produced the Package it declares. It is never persisted as
	// an absolute host path.
	Binary          string                     `json:"binary,omitempty"`
	Commands        []string                   `json:"commands,omitempty"`
	PreviewPort     int                        `json:"previewPort,omitempty"`
	InstallCommand  string                     `json:"installCommand,omitempty"`
	StartCommand    string                     `json:"startCommand,omitempty"`
	Entry           string                     `json:"entry,omitempty"`
	Image           string                     `json:"image,omitempty"`
	PullPolicy      string                     `json:"pullPolicy,omitempty"`
	Platform        string                     `json:"platform,omitempty"`
	Build           *ImageBuildSpec            `json:"build,omitempty"`
	Engine          EnginePlacement            `json:"engine,omitempty"`
	Endpoints       map[string]EndpointSpec    `json:"endpoints,omitempty"`
	Volumes         []VolumeSpec               `json:"volumes,omitempty"`
	Secrets         map[string]SecretReference `json:"secrets,omitempty"`
	Networks        []string                   `json:"networks,omitempty"`
	Resources       ResourceSpec               `json:"resources,omitempty"`
	Devices         []DeviceSpec               `json:"devices,omitempty"`
	ContainerHealth *ContainerHealthSpec       `json:"containerHealth,omitempty"`
	User            string                     `json:"user,omitempty"`
	WorkingDir      string                     `json:"workingDir,omitempty"`
	ReadOnly        bool                       `json:"readOnly,omitempty"`
	// RunArgs are explicit engine arguments for a generated or locally
	// controlled OCI Load. Registry-authored services normally express their
	// portable configuration through the typed fields above.
	RunArgs      []string                     `json:"runArgs,omitempty"`
	Replicas     int                          `json:"replicas,omitempty"`
	Hypervisor   VMHypervisor                 `json:"hypervisor,omitempty"`
	Disk         string                       `json:"disk,omitempty"`
	Graphics     string                       `json:"graphics,omitempty"`
	GuestHealth  *GuestHealthSpec             `json:"guestHealth,omitempty"`
	Snapshot     *VMSnapshotSpec              `json:"snapshot,omitempty"`
	DevContainer *DevContainerSpec            `json:"devcontainer,omitempty"`
	Permissions  []string                     `json:"permissions,omitempty"`
	Run          map[string]LoadScriptVariant `json:"run,omitempty"`
	Tasks        []LoadTask                   `json:"tasks,omitempty"`
}

type GuestHealthSpec struct {
	Kind            string `json:"kind,omitempty"`
	Port            int    `json:"port,omitempty"`
	IntervalSeconds int    `json:"intervalSeconds,omitempty"`
	TimeoutSeconds  int    `json:"timeoutSeconds,omitempty"`
	Retries         int    `json:"retries,omitempty"`
	StartupSeconds  int    `json:"startupSeconds,omitempty"`
}

type VMSnapshotSpec struct {
	Enabled   bool `json:"enabled,omitempty"`
	Retention int  `json:"retention,omitempty"`
}

type DevContainerFeatureRef struct {
	ID      string `json:"id,omitempty"`
	Version string `json:"version,omitempty"`
	Source  string `json:"source,omitempty"`
}

type DevContainerBuild struct {
	Dockerfile string            `json:"dockerfile,omitempty"`
	Context    string            `json:"context,omitempty"`
	Target     string            `json:"target,omitempty"`
	Args       map[string]string `json:"args,omitempty"`
	Options    []string          `json:"options,omitempty"`
}

type DevContainerMount struct {
	Type     string `json:"type,omitempty"`
	Source   string `json:"source,omitempty"`
	Target   string `json:"target"`
	ReadOnly bool   `json:"readOnly,omitempty"`
}

type DevContainerPortAttributes struct {
	AutoForwardPort bool `json:"autoForwardPort,omitempty"`
}

// DevContainerCommand accepts either a single string or an array of strings,
// mirroring the devcontainer.json lifecycle command fields.
type DevContainerCommand []string

func (c *DevContainerCommand) UnmarshalJSON(data []byte) error {
	var single string
	if err := json.Unmarshal(data, &single); err == nil {
		*c = []string{single}
		return nil
	}
	var list []string
	if err := json.Unmarshal(data, &list); err == nil {
		*c = list
		return nil
	}
	return fmt.Errorf("devcontainer command must be a string or an array of strings")
}

type DevContainerSpec struct {
	Name                 string                                `json:"name,omitempty"`
	Image                string                                `json:"image,omitempty"`
	Build                *DevContainerBuild                    `json:"build,omitempty"`
	OverrideImage        string                                `json:"overrideImage,omitempty"`
	ContainerEnv         map[string]string                     `json:"containerEnv,omitempty"`
	RemoteEnv            map[string]string                     `json:"remoteEnv,omitempty"`
	RemoteUser           string                                `json:"remoteUser,omitempty"`
	ContainerUser        string                                `json:"containerUser,omitempty"`
	WorkspaceFolder      string                                `json:"workspaceFolder,omitempty"`
	WorkspaceMount       string                                `json:"workspaceMount,omitempty"`
	Mounts               []DevContainerMount                   `json:"mounts,omitempty"`
	RunArgs              []string                              `json:"runArgs,omitempty"`
	ForwardPorts         []any                                 `json:"forwardPorts,omitempty"`
	PortsAttributes      map[string]DevContainerPortAttributes `json:"portsAttributes,omitempty"`
	Init                 bool                                  `json:"init,omitempty"`
	Privileged           bool                                  `json:"privileged,omitempty"`
	CapAdd               []string                              `json:"capAdd,omitempty"`
	SecurityOpt          []string                              `json:"securityOpt,omitempty"`
	OverrideCommand      bool                                  `json:"overrideCommand,omitempty"`
	Entrypoint           string                                `json:"entrypoint,omitempty"`
	AppPort              int                                   `json:"appPort,omitempty"`
	UserEnvProbe         string                                `json:"userEnvProbe,omitempty"`
	Features             map[string]DevContainerFeatureRef     `json:"features,omitempty"`
	PostCreateCommand    DevContainerCommand                   `json:"postCreateCommand,omitempty"`
	PostStartCommand     DevContainerCommand                   `json:"postStartCommand,omitempty"`
	PostAttachCommand    DevContainerCommand                   `json:"postAttachCommand,omitempty"`
	InitializeCommand    DevContainerCommand                   `json:"initializeCommand,omitempty"`
	OnCreateCommand      DevContainerCommand                   `json:"onCreateCommand,omitempty"`
	UpdateContentCommand DevContainerCommand                   `json:"updateContentCommand,omitempty"`
	ShutdownCommand      DevContainerCommand                   `json:"shutdownCommand,omitempty"`
	Customizations       map[string]map[string]any             `json:"customizations,omitempty"`
}

type HostTarget struct {
	Enabled bool    `json:"enabled"`
	Notes   string  `json:"notes,omitempty"`
	Driver  *Driver `json:"driver,omitempty"`
}

type Manifest struct {
	ID            string                  `json:"loadId"`
	ServiceID     string                  `json:"id"`
	ApplicationID string                  `json:"applicationId,omitempty"`
	ItemID        string                  `json:"itemId,omitempty"`
	Name          string                  `json:"name"`
	Version       string                  `json:"version"`
	Summary       string                  `json:"summary"`
	Category      string                  `json:"category"`
	Capabilities  []string                `json:"capabilities"`
	Features      []string                `json:"features,omitempty"`
	Secrets       []Secret                `json:"secrets,omitempty"`
	Ports         []Port                  `json:"ports,omitempty"`
	Health        *HealthCheck            `json:"health,omitempty"`
	Restart       RestartPolicy           `json:"restart,omitempty"`
	Hosts         map[HostKind]HostTarget `json:"hosts"`
}

type State struct {
	LoadID         string               `json:"loadId"`
	ServiceID      string               `json:"serviceId"`
	Host           HostKind             `json:"host"`
	NativeID       string               `json:"nativeId,omitempty"`
	Endpoint       string               `json:"endpoint,omitempty"`
	DesiredStatus  LoadStatus           `json:"desiredStatus"`
	Status         LoadStatus           `json:"status"`
	Message        string               `json:"message,omitempty"`
	Logs           []string             `json:"logs"`
	Process        *ProcessState        `json:"process,omitempty"`
	VirtualMachine *VirtualMachineState `json:"virtualMachine,omitempty"`
	Health         HealthState          `json:"health"`
	Reconcile      ReconcileState       `json:"reconcile"`
	UpdatedAt      time.Time            `json:"updatedAt"`
}

type HealthState struct {
	Status               HealthStatus `json:"status"`
	Message              string       `json:"message,omitempty"`
	CheckedAt            *time.Time   `json:"checkedAt,omitempty"`
	ConsecutiveSuccesses int          `json:"consecutiveSuccesses"`
	ConsecutiveFailures  int          `json:"consecutiveFailures"`
}

type ReconcileState struct {
	RestartAttempts int        `json:"restartAttempts"`
	NextRestartAt   *time.Time `json:"nextRestartAt,omitempty"`
	LastObservedAt  *time.Time `json:"lastObservedAt,omitempty"`
}

type ProcessState struct {
	PID       int        `json:"pid"`
	Identity  string     `json:"identity"`
	Command   []string   `json:"command"`
	StartedAt time.Time  `json:"startedAt"`
	ExitedAt  *time.Time `json:"exitedAt,omitempty"`
	ExitCode  *int       `json:"exitCode,omitempty"`
}

type VirtualMachineState struct {
	Process    *ProcessState `json:"process,omitempty"`
	Hypervisor VMHypervisor  `json:"hypervisor"`
	Image      string        `json:"image,omitempty"`
	Disk       string        `json:"disk,omitempty"`
}

type ChannelEvent struct {
	ID                string         `json:"id"`
	ContentID         string         `json:"contentId,omitempty"`
	PayloadCID        string         `json:"payloadCid,omitempty"`
	AdapterID         string         `json:"adapterId"`
	Provider          string         `json:"provider"`
	ProviderAccountID string         `json:"providerAccountId,omitempty"`
	ProviderEventID   string         `json:"providerEventId,omitempty"`
	UpstreamKey       string         `json:"upstreamKey,omitempty"`
	Identity          map[string]any `json:"identity,omitempty"`
	SourceNodeID      string         `json:"sourceNodeId,omitempty"`
	AccountBindingID  string         `json:"accountBindingId,omitempty"`
	ChannelID         string         `json:"channelId,omitempty"`
	ChannelName       string         `json:"channelName,omitempty"`
	SenderID          string         `json:"senderId,omitempty"`
	SenderName        string         `json:"senderName,omitempty"`
	EventType         string         `json:"eventType"`
	Text              string         `json:"text,omitempty"`
	Payload           map[string]any `json:"payload,omitempty"`
	OccurredAt        time.Time      `json:"occurredAt,omitempty"`
	ReceivedAt        time.Time      `json:"receivedAt"`
}

type ChannelEventInput struct {
	ID                string         `json:"id,omitempty"`
	AdapterID         string         `json:"adapterId,omitempty"`
	Provider          string         `json:"provider"`
	ProviderAccountID string         `json:"providerAccountId,omitempty"`
	ProviderEventID   string         `json:"providerEventId,omitempty"`
	UpstreamKey       string         `json:"upstreamKey,omitempty"`
	Identity          map[string]any `json:"identity,omitempty"`
	SourceNodeID      string         `json:"sourceNodeId,omitempty"`
	AccountBindingID  string         `json:"accountBindingId,omitempty"`
	ChannelID         string         `json:"channelId,omitempty"`
	ChannelName       string         `json:"channelName,omitempty"`
	SenderID          string         `json:"senderId,omitempty"`
	SenderName        string         `json:"senderName,omitempty"`
	EventType         string         `json:"eventType,omitempty"`
	Text              string         `json:"text,omitempty"`
	Payload           map[string]any `json:"payload,omitempty"`
	OccurredAt        time.Time      `json:"occurredAt,omitempty"`
	ReceivedAt        time.Time      `json:"receivedAt,omitempty"`
}

// NodeRecord is the private, durable peer registry row retained by routing and
// replication internals. It is intentionally not returned from the Node HTTP
// collection: clients receive NodeTopology, which owns explicit NodePeer
// records. Keeping this wire row private lets peer IDs remain stable while the
// product model remains Node-first.
type NodeRecord struct {
	NodeID       string         `json:"nodeId"`
	EntityID     string         `json:"entityId"`
	NodeKind     NodeKind       `json:"nodeKind,omitempty"`
	PeerRole     PeerRole       `json:"peerRole,omitempty"`
	ParentNodeID string         `json:"parentNodeId,omitempty"`
	Placement    NodePlacement  `json:"placement"`
	Platform     string         `json:"platform"`
	Capabilities []string       `json:"capabilities"`
	PublicKey    string         `json:"publicKey,omitempty"`
	TrustLevel   NodeTrustLevel `json:"trustLevel"`
	LastSeen     time.Time      `json:"lastSeen"`
	SyncCursor   string         `json:"syncCursor,omitempty"`
	RegisteredAt time.Time      `json:"registeredAt"`
	UpdatedAt    time.Time      `json:"updatedAt"`
}

// NodeDetail is the public view of a node. Host identity and its observed
// Computer are deliberately adjacent: identity says who participates in the
// entity, while Computer says what that host can safely operate right now.
// Link and sync nodes simply omit Computer.
type NodeDetail struct {
	NodeRecord
	Computer *Computer `json:"computer,omitempty"`
}

// NodePeer is one running participant attached to a Node. A Main peer owns
// the local xalletd runtime, a Sync peer represents xalletd on a Guest Node,
// and Link peers are clients such as the desktop app or browser extension.
//
// It intentionally separates the runtime identity from the Computer/Node
// that contains it. Provider and routing internals still use their stable
// peer IDs, while product clients operate on NodeTopology.
type NodePeer struct {
	PeerID       string         `json:"peerId"`
	PeerRole     PeerRole       `json:"peerRole"`
	Platform     string         `json:"platform,omitempty"`
	Capabilities []string       `json:"capabilities,omitempty"`
	PublicKey    string         `json:"publicKey,omitempty"`
	TrustLevel   NodeTrustLevel `json:"trustLevel"`
	LastSeen     time.Time      `json:"lastSeen"`
	SyncCursor   string         `json:"syncCursor,omitempty"`
	RegisteredAt time.Time      `json:"registeredAt"`
	UpdatedAt    time.Time      `json:"updatedAt"`
}

// NodeTopology is the product-facing aggregate for one computer or remote
// placement. A Node has one Main or Sync peer and may have many Link peers.
// A Link peer never creates another Node merely by being registered.
type NodeTopology struct {
	NodeID       string         `json:"nodeId"`
	EntityID     string         `json:"entityId"`
	NodeKind     NodeKind       `json:"nodeKind,omitempty"`
	Placement    NodePlacement  `json:"placement"`
	Platform     string         `json:"platform"`
	TrustLevel   NodeTrustLevel `json:"trustLevel"`
	LastSeen     time.Time      `json:"lastSeen"`
	RegisteredAt time.Time      `json:"registeredAt"`
	UpdatedAt    time.Time      `json:"updatedAt"`
	Peers        []NodePeer     `json:"peers"`
}

type NodeTopologyDetail struct {
	NodeTopology
	Computer *Computer `json:"computer,omitempty"`
}

// ComputerMonitorEntry is the compact entity-wide operator view of a host
// Computer. It deliberately reports only identity, safe health, timestamps,
// and graph counts; clients use GET /api/nodes/{nodeId} when they need the
// full privacy-safe Computer inventory.
//
// A host may appear before it has published an inventory. In that case Health
// is "unknown" and ObservedAt is zero, which is distinct from a previously
// reported Computer whose inventory has become stale.
type ComputerMonitorEntry struct {
	NodeID                       string              `json:"nodeId"`
	Platform                     string              `json:"platform,omitempty"`
	Placement                    NodePlacement       `json:"placement"`
	TrustLevel                   NodeTrustLevel      `json:"trustLevel"`
	LastSeen                     time.Time           `json:"lastSeen,omitempty"`
	ObservedAt                   time.Time           `json:"observedAt,omitempty"`
	Health                       ComputerHealth      `json:"health"`
	Loads                        ComputerLoadSummary `json:"loads"`
	PackageCount                 int                 `json:"packageCount,omitempty"`
	ManagerPackageCount          int                 `json:"managerPackageCount,omitempty"`
	BuilderPackageCount          int                 `json:"builderPackageCount,omitempty"`
	BrowserContextCount          int                 `json:"browserContextCount,omitempty"`
	AvailableBrowserContextCount int                 `json:"availableBrowserContextCount,omitempty"`
	GuestComputerCount           int                 `json:"guestComputerCount,omitempty"`
	RunningGuestComputerCount    int                 `json:"runningGuestComputerCount,omitempty"`
}

// ComputerLoadSummary is the privacy-safe operational count of Load
// observations currently associated with one Computer. It includes freshness
// explicitly because a remembered running Load is not evidence that its host
// is still operating it. Placement counts separately distinguish the current
// executor from historical observations left behind after a Load moves. State
// and health totals describe current placements only; freshness totals retain
// all observations so lost reporters remain diagnosable.
type ComputerLoadSummary struct {
	ObservedLoadCount         int `json:"observedLoadCount,omitempty"`
	CurrentPlacementLoadCount int `json:"currentPlacementLoadCount,omitempty"`
	UnplannedLoadCount        int `json:"unplannedLoadCount,omitempty"`
	HistoricalLoadCount       int `json:"historicalLoadCount,omitempty"`
	FreshLoadCount            int `json:"freshLoadCount,omitempty"`
	StaleLoadCount            int `json:"staleLoadCount,omitempty"`
	DesiredRunningCount       int `json:"desiredRunningCount,omitempty"`
	RunningCount              int `json:"runningCount,omitempty"`
	StartingCount             int `json:"startingCount,omitempty"`
	BlockedCount              int `json:"blockedCount,omitempty"`
	FailedCount               int `json:"failedCount,omitempty"`
	UnhealthyCount            int `json:"unhealthyCount,omitempty"`
}

type ComputerLoadPlacementState string

const (
	ComputerLoadPlacementCurrent    ComputerLoadPlacementState = "current"
	ComputerLoadPlacementUnplanned  ComputerLoadPlacementState = "unplanned"
	ComputerLoadPlacementHistorical ComputerLoadPlacementState = "historical"
)

// ComputerLoadView is the node-scoped operator drill-down for one Load. It
// intentionally leaves out messages, process state, VM details, and logs;
// those can include host or workload-private values and are available only
// through their dedicated Load APIs when authorized.
type ComputerLoadView struct {
	LoadID         string                     `json:"loadId"`
	PocketID       string                     `json:"pocketId,omitempty"`
	ItemID         string                     `json:"itemId,omitempty"`
	Kind           PocketItemKind             `json:"kind,omitempty"`
	ServiceID      string                     `json:"serviceId"`
	DesiredStatus  LoadStatus                 `json:"desiredStatus"`
	Status         LoadStatus                 `json:"status"`
	Health         HealthStatus               `json:"health,omitempty"`
	InstanceCount  int                        `json:"instanceCount,omitempty"`
	ObservedAt     time.Time                  `json:"observedAt"`
	Fresh          bool                       `json:"fresh"`
	PlacementState ComputerLoadPlacementState `json:"placementState"`
	// CurrentPlacement means this observation is for the current placement
	// revision on this Computer. False keeps an old observation useful for
	// diagnosis without presenting it as work currently assigned here.
	CurrentPlacement bool `json:"currentPlacement"`
	// Failover is present only for an observation that matches the current
	// distributed placement. It reuses the control-plane recovery assessment;
	// unplanned and historical observations do not imply a recovery action.
	Failover *LoadFailoverAssessment `json:"failover,omitempty"`
}

type NodeRecordInput struct {
	NodeID       string         `json:"nodeId,omitempty"`
	EntityID     string         `json:"entityId"`
	NodeKind     NodeKind       `json:"nodeKind,omitempty"`
	PeerRole     PeerRole       `json:"peerRole,omitempty"`
	ParentNodeID string         `json:"parentNodeId,omitempty"`
	Placement    NodePlacement  `json:"placement"`
	Platform     string         `json:"platform"`
	Capabilities []string       `json:"capabilities,omitempty"`
	PublicKey    string         `json:"publicKey,omitempty"`
	TrustLevel   NodeTrustLevel `json:"trustLevel,omitempty"`
	LastSeen     time.Time      `json:"lastSeen,omitempty"`
	SyncCursor   string         `json:"syncCursor,omitempty"`
}

type LocalNodeIdentity struct {
	NodeID       string    `json:"nodeId"`
	PublicKey    string    `json:"publicKey"`
	KeyProvider  string    `json:"keyProvider,omitempty"`
	KeyReference string    `json:"keyReference,omitempty"`
	PrivateKey   string    `json:"-"`
	CreatedAt    time.Time `json:"createdAt"`
}

// UnmarshalJSON accepts the pre-Keychain identity shape solely so a local
// upgrade can move its private key into the configured node key store. The
// PrivateKey field remains excluded from all subsequent state writes.
func (identity *LocalNodeIdentity) UnmarshalJSON(body []byte) error {
	type persistedIdentity struct {
		NodeID       string    `json:"nodeId"`
		PublicKey    string    `json:"publicKey"`
		KeyProvider  string    `json:"keyProvider,omitempty"`
		KeyReference string    `json:"keyReference,omitempty"`
		PrivateKey   string    `json:"privateKey,omitempty"`
		CreatedAt    time.Time `json:"createdAt"`
	}
	var persisted persistedIdentity
	if err := json.Unmarshal(body, &persisted); err != nil {
		return err
	}
	*identity = LocalNodeIdentity{
		NodeID:       persisted.NodeID,
		PublicKey:    persisted.PublicKey,
		KeyProvider:  persisted.KeyProvider,
		KeyReference: persisted.KeyReference,
		PrivateKey:   persisted.PrivateKey,
		CreatedAt:    persisted.CreatedAt,
	}
	return nil
}

type LocalNodeIdentityView struct {
	NodeID    string    `json:"nodeId"`
	PublicKey string    `json:"publicKey"`
	CreatedAt time.Time `json:"createdAt"`
}

type ControlEvent struct {
	ID            string           `json:"id"`
	EntityID      string           `json:"entityId"`
	NodeID        string           `json:"nodeId,omitempty"`
	SourceNodeID  string           `json:"sourceNodeId,omitempty"`
	SourceEventID string           `json:"sourceEventId,omitempty"`
	Kind          ControlEventKind `json:"kind"`
	Payload       map[string]any   `json:"payload,omitempty"`
	OccurredAt    time.Time        `json:"occurredAt"`
}

type SyncEventBatchInput struct {
	SourceNodeID string         `json:"sourceNodeId"`
	Events       []ControlEvent `json:"events"`
	Cursor       string         `json:"cursor,omitempty"`
}

type SyncEventBatchResult struct {
	Ingested   []ControlEvent `json:"ingested"`
	Duplicates []string       `json:"duplicates"`
	NextCursor string         `json:"nextCursor,omitempty"`
}

type NodeDiscovery struct {
	Service      string            `json:"service"`
	Host         HostKind          `json:"host"`
	Version      string            `json:"version"`
	NodeKinds    []NodeKind        `json:"nodeKinds,omitempty"`
	PeerRoles    []PeerRole        `json:"peerRoles,omitempty"`
	Placements   []NodePlacement   `json:"placements"`
	Capabilities []string          `json:"capabilities"`
	Endpoints    map[string]string `json:"endpoints"`
}

type PairingToken struct {
	Token            string     `json:"token"`
	EntityID         string     `json:"entityId"`
	AllowedPeerRoles []PeerRole `json:"allowedPeerRoles"`
	Purpose          string     `json:"purpose,omitempty"`
	ParentNodeID     string     `json:"parentNodeId,omitempty"`
	GuestComputerID  string     `json:"guestComputerId,omitempty"`
	GatewayNodeID    string     `json:"gatewayNodeId,omitempty"`
	CreatedAt        time.Time  `json:"createdAt"`
	ExpiresAt        time.Time  `json:"expiresAt"`
	UsedAt           time.Time  `json:"usedAt,omitempty"`
	PairedNodeID     string     `json:"pairedNodeId,omitempty"`
}

type PairingTokenInput struct {
	EntityID         string     `json:"entityId"`
	AllowedPeerRoles []PeerRole `json:"allowedPeerRoles,omitempty"`
	TTLSeconds       int        `json:"ttlSeconds,omitempty"`
	Purpose          string     `json:"purpose,omitempty"`
	ParentNodeID     string     `json:"parentNodeId,omitempty"`
	GuestComputerID  string     `json:"guestComputerId,omitempty"`
}

type PairingClaimInput struct {
	Token     string          `json:"token"`
	Node      NodeRecordInput `json:"node"`
	Signature string          `json:"signature"`
}

type PairingClaimResult struct {
	Node            NodeRecord    `json:"node"`
	Discovery       NodeDiscovery `json:"discovery"`
	SyncCursor      string        `json:"syncCursor,omitempty"`
	GuestComputerID string        `json:"guestComputerId,omitempty"`
}

// GuestEnrollmentBootstrap is a one-time secret handoff for a guest image.
// It is intentionally not part of a Computer inventory, Load state, or
// manifest. A guest must claim it using its own generated node key.
type GuestEnrollmentBootstrap struct {
	Token           string    `json:"token"`
	EntityID        string    `json:"entityId"`
	ParentNodeID    string    `json:"parentNodeId"`
	GuestComputerID string    `json:"guestComputerId"`
	ClaimURL        string    `json:"claimUrl"`
	InventoryURL    string    `json:"inventoryUrl"`
	ExpiresAt       time.Time `json:"expiresAt"`
}

type GuestEnrollmentInput struct {
	TTLSeconds int `json:"ttlSeconds,omitempty"`
}

type GuestInventoryAdmissionInput struct {
	SourceNodeID string               `json:"sourceNodeId"`
	Inventory    HostRuntimeInventory `json:"inventory"`
	Signature    string               `json:"signature"`
}
