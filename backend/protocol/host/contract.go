// Package host defines the provider-neutral contract used between xalletd
// and the selected Host capability broker. The broker receives no policy
// store or credentials: it receives one identity-bound authorization context
// and decides whether the requested operating-system capability may proceed.
package host

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	packageprotocol "github.com/akive/xallet/backend/protocol"
)

const Version = "xallet.host.v1"

type Operation string

const OperationEnforce Operation = "enforce"

type Capability string

const CapabilityProcessSpawn Capability = "host.process.spawn"

const maxProcessArguments = 4096

// ProcessIntent is the bounded native intent inspected by the Host broker.
// Environment and credentials are deliberately excluded.
type ProcessIntent struct {
	Command string   `json:"command"`
	Args    []string `json:"args,omitempty"`
	WorkDir string   `json:"workDir,omitempty"`
}

func (intent ProcessIntent) Validate() error {
	if strings.TrimSpace(intent.Command) == "" {
		return fmt.Errorf("Host process command is required")
	}
	if strings.ContainsRune(intent.Command, '\x00') || strings.ContainsRune(intent.WorkDir, '\x00') {
		return fmt.Errorf("Host process intent contains an invalid path")
	}
	if len(intent.Args) > maxProcessArguments {
		return fmt.Errorf("Host process intent has too many arguments")
	}
	for _, argument := range intent.Args {
		if strings.ContainsRune(argument, '\x00') {
			return fmt.Errorf("Host process argument contains an invalid value")
		}
	}
	return nil
}

func ProcessIntentDigest(intent ProcessIntent) (string, error) {
	if err := intent.Validate(); err != nil {
		return "", err
	}
	payload, err := json.Marshal(intent)
	if err != nil {
		return "", err
	}
	digest := sha256.Sum256(payload)
	return hex.EncodeToString(digest[:]), nil
}

// CapabilityPermit binds an allowed decision to the exact native intent and
// execution identity. It is deliberately short-lived and contains no secret.
type CapabilityPermit struct {
	Capability   Capability `json:"capability"`
	PackageID    string     `json:"packageId"`
	NodeID       string     `json:"nodeId"`
	WorkerID     string     `json:"workerId"`
	ContainerID  string     `json:"containerId,omitempty"`
	PocketID     string     `json:"pocketId,omitempty"`
	ItemID       string     `json:"itemId,omitempty"`
	LoadID       string     `json:"loadId"`
	IntentDigest string     `json:"intentDigest"`
	IssuedAt     time.Time  `json:"issuedAt"`
	ExpiresAt    time.Time  `json:"expiresAt"`
}

// EnforcementRequest binds one host capability to the exact Package, Node,
// Worker, Load, Pocket, and authorization selected by the kernel. A bounded
// native intent crosses only when the capability requires inspection;
// environment values and credentials never cross this boundary.
type EnforcementRequest struct {
	Protocol      string                               `json:"protocol"`
	RequestID     string                               `json:"requestId"`
	Operation     Operation                            `json:"operation"`
	Capability    Capability                           `json:"capability"`
	PackageID     string                               `json:"packageId"`
	NodeID        string                               `json:"nodeId"`
	WorkerID      string                               `json:"workerId"`
	ContainerID   string                               `json:"containerId,omitempty"`
	PocketID      string                               `json:"pocketId,omitempty"`
	ItemID        string                               `json:"itemId,omitempty"`
	LoadID        string                               `json:"loadId"`
	Authorization packageprotocol.AuthorizationContext `json:"authorization"`
	Process       *ProcessIntent                       `json:"process,omitempty"`
}

type EnforcementDecision struct {
	Protocol   string            `json:"protocol"`
	RequestID  string            `json:"requestId"`
	Capability Capability        `json:"capability"`
	Allowed    bool              `json:"allowed"`
	Code       string            `json:"code"`
	Reason     string            `json:"reason"`
	EnforcedAt time.Time         `json:"enforcedAt"`
	Permit     *CapabilityPermit `json:"permit,omitempty"`
}

func (request EnforcementRequest) Validate() error {
	if request.Protocol != Version {
		return fmt.Errorf("unsupported Host protocol %q", request.Protocol)
	}
	if strings.TrimSpace(request.RequestID) == "" {
		return fmt.Errorf("Host capability request id is required")
	}
	if request.Operation != OperationEnforce {
		return fmt.Errorf("unsupported Host capability operation %q", request.Operation)
	}
	if request.Capability != CapabilityProcessSpawn {
		return fmt.Errorf("unsupported Host capability %q", request.Capability)
	}
	if strings.TrimSpace(request.PackageID) == "" || strings.TrimSpace(request.NodeID) == "" ||
		strings.TrimSpace(request.WorkerID) == "" || strings.TrimSpace(request.LoadID) == "" {
		return fmt.Errorf("Host capability request requires Package, Node, Worker, and Load identity")
	}
	if err := request.Authorization.Validate(); err != nil {
		return fmt.Errorf("Host capability authorization: %w", err)
	}
	if request.Authorization.RequestID == "" || request.Authorization.RequestID != request.RequestID {
		return fmt.Errorf("Host capability authorization does not match the request identity")
	}
	if !request.Authorization.AllowsAction() {
		return fmt.Errorf("Host capability authorization does not allow the action")
	}
	if request.Authorization.PackageID != request.PackageID ||
		request.Authorization.NodeID != request.NodeID ||
		request.Authorization.WorkerID != request.WorkerID ||
		(request.Authorization.ContainerID != "" && request.Authorization.ContainerID != request.ContainerID) ||
		(request.Authorization.PocketID != "" && request.Authorization.PocketID != request.PocketID) ||
		(request.Authorization.ItemID != "" && request.Authorization.ItemID != request.ItemID) {
		return fmt.Errorf("Host capability authorization does not match the selected execution identity")
	}
	if !request.Authorization.AllowsCapability(string(request.Capability)) {
		return fmt.Errorf("Host capability %q is not present in the authorization scope", request.Capability)
	}
	if request.Capability == CapabilityProcessSpawn {
		if request.Process == nil {
			return fmt.Errorf("Host process intent is required")
		}
		if err := request.Process.Validate(); err != nil {
			return err
		}
	}
	return nil
}

func (decision EnforcementDecision) Validate(request EnforcementRequest) error {
	if decision.Protocol != Version {
		return fmt.Errorf("unsupported Host decision protocol %q", decision.Protocol)
	}
	if decision.RequestID != request.RequestID || decision.Capability != request.Capability {
		return fmt.Errorf("Host capability decision does not match its request")
	}
	if strings.TrimSpace(decision.Code) == "" || strings.TrimSpace(decision.Reason) == "" || decision.EnforcedAt.IsZero() {
		return fmt.Errorf("Host capability decision requires code, reason, and enforcedAt")
	}
	if decision.Allowed {
		if decision.Permit == nil {
			return fmt.Errorf("allowed Host capability decision requires a permit")
		}
		if err := decision.Permit.Validate(request); err != nil {
			return err
		}
	} else if decision.Permit != nil {
		return fmt.Errorf("denied Host capability decision cannot contain a permit")
	}
	return nil
}

func NewCapabilityPermit(request EnforcementRequest, now time.Time, ttl time.Duration) (CapabilityPermit, error) {
	if err := request.Validate(); err != nil {
		return CapabilityPermit{}, err
	}
	if ttl <= 0 {
		ttl = 30 * time.Second
	}
	digest, err := ProcessIntentDigest(*request.Process)
	if err != nil {
		return CapabilityPermit{}, err
	}
	now = now.UTC()
	return CapabilityPermit{
		Capability: request.Capability, PackageID: request.PackageID, NodeID: request.NodeID,
		WorkerID: request.WorkerID, ContainerID: request.ContainerID, PocketID: request.PocketID,
		ItemID: request.ItemID, LoadID: request.LoadID, IntentDigest: digest,
		IssuedAt: now, ExpiresAt: now.Add(ttl),
	}, nil
}

func (permit CapabilityPermit) Validate(request EnforcementRequest) error {
	if permit.Capability != request.Capability || permit.PackageID != request.PackageID ||
		permit.NodeID != request.NodeID || permit.WorkerID != request.WorkerID ||
		permit.ContainerID != request.ContainerID || permit.PocketID != request.PocketID ||
		permit.ItemID != request.ItemID || permit.LoadID != request.LoadID {
		return fmt.Errorf("Host capability permit does not match its execution identity")
	}
	if permit.IssuedAt.IsZero() || permit.ExpiresAt.IsZero() || !permit.ExpiresAt.After(permit.IssuedAt) {
		return fmt.Errorf("Host capability permit has an invalid lifetime")
	}
	digest, err := ProcessIntentDigest(*request.Process)
	if err != nil {
		return err
	}
	if permit.IntentDigest != digest {
		return fmt.Errorf("Host capability permit does not match native intent")
	}
	return nil
}

// ValidateProcessPermit is used by the Worker immediately before native
// execution. It prevents a command from changing after Host inspection.
func ValidateProcessPermit(decision EnforcementDecision, authorization packageprotocol.AuthorizationContext, packageID, nodeID, workerID, loadID string, intent ProcessIntent, now time.Time) error {
	request := EnforcementRequest{
		Protocol: Version, RequestID: authorization.RequestID, Operation: OperationEnforce,
		Capability: CapabilityProcessSpawn, PackageID: packageID, NodeID: nodeID,
		WorkerID: workerID, ContainerID: authorization.ContainerID, PocketID: authorization.PocketID,
		ItemID: authorization.ItemID, LoadID: loadID, Authorization: authorization, Process: &intent,
	}
	if err := decision.Validate(request); err != nil {
		return err
	}
	if !decision.Allowed || decision.Permit == nil {
		return fmt.Errorf("Host process capability was not allowed")
	}
	if now.UTC().After(decision.Permit.ExpiresAt) {
		return fmt.Errorf("Host process capability permit expired")
	}
	return nil
}
