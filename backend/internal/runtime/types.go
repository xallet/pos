package runtime

import "time"

type HostKind string

const (
	HostDesktop      HostKind = "desktop"
	HostWebExtension HostKind = "web-extension"
	HostMobile       HostKind = "mobile"
)

type NodeRole string

const (
	NodeRoleHost NodeRole = "host"
	NodeRoleLink NodeRole = "link"
	NodeRoleSync NodeRole = "sync"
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
	ControlEventNodeRegistered ControlEventKind = "NODE_REGISTERED"
	ControlEventNodeSeen       ControlEventKind = "NODE_SEEN"
)

type DriverKind string

const (
	DriverCompose        DriverKind = "compose"
	DriverProcess        DriverKind = "process"
	DriverExtensionSpoke DriverKind = "extension-spoke"
	DriverWebContainer   DriverKind = "webcontainer"
	DriverNodePod        DriverKind = "nodepod"
	DriverDeployCommand  DriverKind = "deploy-command"
	DriverRemoteControl  DriverKind = "remote-control"
)

type WorkloadStatus string

const (
	StatusStopped     WorkloadStatus = "stopped"
	StatusStarting    WorkloadStatus = "starting"
	StatusRunning     WorkloadStatus = "running"
	StatusStopping    WorkloadStatus = "stopping"
	StatusFailed      WorkloadStatus = "failed"
	StatusUnsupported WorkloadStatus = "unsupported"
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

type Driver struct {
	Kind           DriverKind `json:"kind"`
	ComposeFile    string     `json:"composeFile,omitempty"`
	Services       []string   `json:"services,omitempty"`
	Profiles       []string   `json:"profiles,omitempty"`
	Command        string     `json:"command,omitempty"`
	Args           []string   `json:"args,omitempty"`
	CWD            string     `json:"cwd,omitempty"`
	Reason         string     `json:"reason,omitempty"`
	Package        string     `json:"package,omitempty"`
	Commands       []string   `json:"commands,omitempty"`
	PreviewPort    int        `json:"previewPort,omitempty"`
	InstallCommand string     `json:"installCommand,omitempty"`
	StartCommand   string     `json:"startCommand,omitempty"`
	Entry          string     `json:"entry,omitempty"`
}

type HostTarget struct {
	Enabled bool    `json:"enabled"`
	Notes   string  `json:"notes,omitempty"`
	Driver  *Driver `json:"driver,omitempty"`
}

type Manifest struct {
	ID           string                  `json:"id"`
	Name         string                  `json:"name"`
	Version      string                  `json:"version"`
	Summary      string                  `json:"summary"`
	Category     string                  `json:"category"`
	Capabilities []string                `json:"capabilities"`
	Secrets      []Secret                `json:"secrets,omitempty"`
	Ports        []Port                  `json:"ports,omitempty"`
	Health       *HealthCheck            `json:"health,omitempty"`
	Hosts        map[HostKind]HostTarget `json:"hosts"`
}

type State struct {
	WorkloadID string         `json:"workloadId"`
	Host       HostKind       `json:"host"`
	Status     WorkloadStatus `json:"status"`
	Message    string         `json:"message,omitempty"`
	Logs       []string       `json:"logs"`
	UpdatedAt  time.Time      `json:"updatedAt"`
}

type WorkloadView struct {
	Manifest Manifest `json:"manifest"`
	State    State    `json:"state"`
}

type ChannelEvent struct {
	ID                string         `json:"id"`
	AdapterID         string         `json:"adapterId"`
	Provider          string         `json:"provider"`
	ProviderAccountID string         `json:"providerAccountId,omitempty"`
	ChannelID         string         `json:"channelId,omitempty"`
	ChannelName       string         `json:"channelName,omitempty"`
	SenderID          string         `json:"senderId,omitempty"`
	SenderName        string         `json:"senderName,omitempty"`
	EventType         string         `json:"eventType"`
	Text              string         `json:"text,omitempty"`
	Payload           map[string]any `json:"payload,omitempty"`
	ReceivedAt        time.Time      `json:"receivedAt"`
}

type ChannelEventInput struct {
	ID                string         `json:"id,omitempty"`
	AdapterID         string         `json:"adapterId,omitempty"`
	Provider          string         `json:"provider"`
	ProviderAccountID string         `json:"providerAccountId,omitempty"`
	ChannelID         string         `json:"channelId,omitempty"`
	ChannelName       string         `json:"channelName,omitempty"`
	SenderID          string         `json:"senderId,omitempty"`
	SenderName        string         `json:"senderName,omitempty"`
	EventType         string         `json:"eventType,omitempty"`
	Text              string         `json:"text,omitempty"`
	Payload           map[string]any `json:"payload,omitempty"`
	ReceivedAt        time.Time      `json:"receivedAt,omitempty"`
}

type NodeRecord struct {
	NodeID       string         `json:"nodeId"`
	EntityID     string         `json:"entityId"`
	Role         NodeRole       `json:"role"`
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

type NodeRecordInput struct {
	NodeID       string         `json:"nodeId,omitempty"`
	EntityID     string         `json:"entityId"`
	Role         NodeRole       `json:"role"`
	Placement    NodePlacement  `json:"placement"`
	Platform     string         `json:"platform"`
	Capabilities []string       `json:"capabilities,omitempty"`
	PublicKey    string         `json:"publicKey,omitempty"`
	TrustLevel   NodeTrustLevel `json:"trustLevel,omitempty"`
	LastSeen     time.Time      `json:"lastSeen,omitempty"`
	SyncCursor   string         `json:"syncCursor,omitempty"`
}

type ControlEvent struct {
	ID         string           `json:"id"`
	EntityID   string           `json:"entityId"`
	NodeID     string           `json:"nodeId,omitempty"`
	Kind       ControlEventKind `json:"kind"`
	Payload    map[string]any   `json:"payload,omitempty"`
	OccurredAt time.Time        `json:"occurredAt"`
}
