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
	"net"
	"path/filepath"
	"strings"
	"time"

	packageprotocol "github.com/xallet/xallet/protocol"
)

const Version = "xallet.host.v1"

type Operation string

const OperationEnforce Operation = "enforce"

type Capability string

const (
	CapabilityProcessSpawn      Capability = "host.process.spawn"
	CapabilityFilesystemRead    Capability = "host.filesystem.read"
	CapabilityFilesystemWrite   Capability = "host.filesystem.write"
	CapabilityNetworkConnect    Capability = "host.network.connect"
	CapabilityNetworkListen     Capability = "host.network.listen"
	CapabilityDisplayCapture    Capability = "host.display.capture"
	CapabilityDisplayInput      Capability = "host.display.input"
	CapabilityDisplayRecord     Capability = "host.display.record"
	CapabilityDisplayPermission Capability = "host.display.permission"
	CapabilityPeripheralObserve Capability = "host.peripheral.observe"
	CapabilityPeripheralAccess  Capability = "host.peripheral.access"
)

const maxProcessArguments = 4096
const maxNativeValueLength = 4096

// ProcessIntent is the bounded native intent inspected by the Host broker.
// Environment and credentials are deliberately excluded.
type ProcessIntent struct {
	Command string   `json:"command"`
	Args    []string `json:"args,omitempty"`
	WorkDir string   `json:"workDir,omitempty"`
}

// ProcessEnforcement describes the platform boundary selected by the Host
// broker for a process permit. It is private Package-to-Package data: clients
// and the public Computer graph must never depend on the launcher details.
//
// admission-only means the broker inspected and bound the exact executable,
// but no OS containment primitive was available. os-sandbox means the
// consuming Package must use the supplied platform mechanism before spawning.
type ProcessEnforcement struct {
	Mode         string   `json:"mode"`
	Platform     string   `json:"platform"`
	Mechanism    string   `json:"mechanism"`
	Launcher     string   `json:"launcher,omitempty"`
	LauncherArgs []string `json:"launcherArgs,omitempty"`
}

const (
	ProcessEnforcementAdmissionOnly = "admission-only"
	ProcessEnforcementOSSandbox     = "os-sandbox"
)

func (enforcement ProcessEnforcement) Validate() error {
	switch enforcement.Mode {
	case ProcessEnforcementAdmissionOnly:
		if strings.TrimSpace(enforcement.Platform) == "" || strings.TrimSpace(enforcement.Mechanism) == "" {
			return fmt.Errorf("admission-only process enforcement requires platform and mechanism")
		}
		if enforcement.Launcher != "" || len(enforcement.LauncherArgs) != 0 {
			return fmt.Errorf("admission-only process enforcement cannot contain a launcher")
		}
	case ProcessEnforcementOSSandbox:
		if strings.TrimSpace(enforcement.Platform) == "" || strings.TrimSpace(enforcement.Mechanism) == "" {
			return fmt.Errorf("OS process enforcement requires platform and mechanism")
		}
		if strings.TrimSpace(enforcement.Mechanism) != "job-object" && !validNativePath(enforcement.Launcher) {
			return fmt.Errorf("OS process enforcement requires an absolute launcher")
		}
	default:
		return fmt.Errorf("unsupported process enforcement mode %q", enforcement.Mode)
	}
	if len(enforcement.LauncherArgs) > maxProcessArguments {
		return fmt.Errorf("process enforcement has too many launcher arguments")
	}
	for _, argument := range enforcement.LauncherArgs {
		if strings.ContainsRune(argument, '\x00') {
			return fmt.Errorf("process enforcement launcher argument contains an invalid value")
		}
	}
	return nil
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

// FilesystemIntent describes one exact native filesystem operation. Paths are
// private Package-to-Package data: they are needed by the Host broker and the
// Package consuming the permit, but must never enter the public Computer graph.
type FilesystemIntent struct {
	Operation string `json:"operation"`
	Path      string `json:"path"`
	Recursive bool   `json:"recursive,omitempty"`
}

func (intent FilesystemIntent) Validate() error {
	switch intent.Operation {
	case "read", "write", "create", "remove":
	default:
		return fmt.Errorf("unsupported Host filesystem operation %q", intent.Operation)
	}
	if !validNativePath(intent.Path) {
		return fmt.Errorf("Host filesystem intent requires an absolute native path")
	}
	return nil
}

// NetworkScope describes the deliberately narrow exposure requested for a
// Host network listener. The zero value retains the ordinary concrete-local
// listener policy. Application and peer-route scopes are reserved for their
// exact kernel-admitted gateway routes; neither is a general all-interface
// escape hatch.
type NetworkScope string

const (
	NetworkScopeApplication NetworkScope = "application"
	NetworkScopePeerRoute   NetworkScope = "peer-route"
)

// NetworkIntent identifies a destination or listener without carrying HTTP
// paths, query strings, credentials, or payload data. Gateway-scoped listeners
// may use an ephemeral port and an all-interface bind only after the Host
// broker verifies the matching authorization context.
type NetworkIntent struct {
	Operation string       `json:"operation"`
	Protocol  string       `json:"protocol"`
	Host      string       `json:"host"`
	Port      int          `json:"port"`
	Scope     NetworkScope `json:"scope,omitempty"`
}

func (intent NetworkIntent) Validate() error {
	if intent.Operation != "connect" && intent.Operation != "listen" {
		return fmt.Errorf("unsupported Host network operation %q", intent.Operation)
	}
	switch strings.ToLower(strings.TrimSpace(intent.Protocol)) {
	case "tcp", "udp", "http", "https", "ws", "wss":
	default:
		return fmt.Errorf("unsupported Host network protocol %q", intent.Protocol)
	}
	host := strings.TrimSpace(intent.Host)
	if host == "" || len(host) > 253 || strings.ContainsAny(host, "\x00/\\?#@ \t\r\n") {
		return fmt.Errorf("Host network intent contains an invalid host")
	}
	if strings.TrimSpace(string(intent.Scope)) != string(intent.Scope) {
		return fmt.Errorf("Host network intent contains an invalid scope")
	}
	switch intent.Scope {
	case "", NetworkScopeApplication, NetworkScopePeerRoute:
	default:
		return fmt.Errorf("unsupported Host network scope %q", intent.Scope)
	}
	if intent.Port < 0 || intent.Port > 65535 {
		return fmt.Errorf("Host network intent contains an invalid port")
	}
	if intent.Port == 0 && (intent.Operation != "listen" || (intent.Scope != NetworkScopeApplication && intent.Scope != NetworkScopePeerRoute)) {
		return fmt.Errorf("Host network ephemeral ports require a gateway-scoped listener")
	}
	if intent.Port == 0 {
		return nil
	}
	if intent.Port < 1 {
		return fmt.Errorf("Host network intent contains an invalid port")
	}
	return nil
}

func (intent NetworkIntent) IsUnspecifiedHost() bool {
	host := strings.Trim(strings.TrimSpace(intent.Host), "[]")
	if host == "*" {
		return true
	}
	address := net.ParseIP(host)
	return address != nil && address.IsUnspecified()
}

// DisplayIntent deliberately excludes captured content and typed text. The
// permit binds the action class to one surface, while sensitive content stays
// inside the Display Organizer Package.
type DisplayIntent struct {
	Operation  string `json:"operation"`
	SurfaceID  string `json:"surfaceId,omitempty"`
	InputKind  string `json:"inputKind,omitempty"`
	Format     string `json:"format,omitempty"`
	Permission string `json:"permission,omitempty"`
}

func (intent DisplayIntent) Validate() error {
	switch intent.Operation {
	case "capture", "input", "record", "permission":
	default:
		return fmt.Errorf("unsupported Host display operation %q", intent.Operation)
	}
	if intent.Operation == "permission" {
		if !validBoundedIdentifier(intent.Permission) {
			return fmt.Errorf("Host display permission is required")
		}
		return nil
	}
	if !validBoundedIdentifier(intent.SurfaceID) {
		return fmt.Errorf("Host display surface identity is required")
	}
	if intent.Operation == "input" && !validBoundedIdentifier(intent.InputKind) {
		return fmt.Errorf("Host display input kind is required")
	}
	return nil
}

// PeripheralIntent scopes access to a privacy-safe device class. Provider
// identifiers and serial numbers remain inside the selected Organizer.
type PeripheralIntent struct {
	Operation string `json:"operation"`
	Class     string `json:"class"`
}

func (intent PeripheralIntent) Validate() error {
	if intent.Operation != "observe" && intent.Operation != "access" {
		return fmt.Errorf("unsupported Host peripheral operation %q", intent.Operation)
	}
	if !validBoundedIdentifier(intent.Class) {
		return fmt.Errorf("Host peripheral class is required")
	}
	return nil
}

func validNativePath(value string) bool {
	value = strings.TrimSpace(value)
	if value == "" || len(value) > maxNativeValueLength || strings.ContainsRune(value, '\x00') {
		return false
	}
	if filepath.IsAbs(value) || strings.HasPrefix(value, `\\`) {
		return true
	}
	return len(value) >= 3 && value[1] == ':' && (value[2] == '\\' || value[2] == '/')
}

func validBoundedIdentifier(value string) bool {
	value = strings.TrimSpace(value)
	return value != "" && len(value) <= 256 && !strings.ContainsRune(value, '\x00')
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
	// NativeTarget is a private, canonical OS target selected by the Host
	// broker. Process and filesystem Packages must use it for the admitted
	// native operation rather than resolving a user-controlled name again.
	NativeTarget string `json:"nativeTarget,omitempty"`
	// NativeWorkDir is the broker-resolved working directory for a process
	// permit. It is required when the process intent names a working directory.
	NativeWorkDir string `json:"nativeWorkDir,omitempty"`
	// ProcessEnforcement is set for process permits issued by the current Host
	// broker. Older manually-created permits may omit it and therefore retain
	// admission-only semantics inside development/test callers.
	ProcessEnforcement *ProcessEnforcement `json:"processEnforcement,omitempty"`
	IssuedAt           time.Time           `json:"issuedAt"`
	ExpiresAt          time.Time           `json:"expiresAt"`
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
	Filesystem    *FilesystemIntent                    `json:"filesystem,omitempty"`
	Network       *NetworkIntent                       `json:"network,omitempty"`
	Display       *DisplayIntent                       `json:"display,omitempty"`
	Peripheral    *PeripheralIntent                    `json:"peripheral,omitempty"`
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
	if !supportedCapability(request.Capability) {
		return fmt.Errorf("unsupported Host capability %q", request.Capability)
	}
	if strings.TrimSpace(request.PackageID) == "" || strings.TrimSpace(request.NodeID) == "" {
		return fmt.Errorf("Host capability request requires Package and Node identity")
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
		request.Authorization.ContainerID != request.ContainerID ||
		request.Authorization.PocketID != request.PocketID ||
		request.Authorization.ItemID != request.ItemID {
		return fmt.Errorf("Host capability authorization does not match the selected execution identity")
	}
	if !request.Authorization.AllowsCapability(string(request.Capability)) {
		return fmt.Errorf("Host capability %q is not present in the authorization scope", request.Capability)
	}
	_, err := request.IntentDigest()
	return err
}

func supportedCapability(capability Capability) bool {
	switch capability {
	case CapabilityProcessSpawn, CapabilityFilesystemRead, CapabilityFilesystemWrite,
		CapabilityNetworkConnect, CapabilityNetworkListen, CapabilityDisplayCapture,
		CapabilityDisplayInput, CapabilityDisplayRecord, CapabilityDisplayPermission,
		CapabilityPeripheralObserve, CapabilityPeripheralAccess:
		return true
	default:
		return false
	}
}

// IntentDigest validates that exactly the native intent matching Capability is
// present, then returns its stable digest. This keeps permits capability-bound
// and prevents an unrelated intent from being smuggled beside the approved one.
func (request EnforcementRequest) IntentDigest() (string, error) {
	present := 0
	for _, value := range []bool{request.Process != nil, request.Filesystem != nil, request.Network != nil, request.Display != nil, request.Peripheral != nil} {
		if value {
			present++
		}
	}
	if present != 1 {
		return "", fmt.Errorf("Host capability request requires exactly one matching native intent")
	}
	var intent any
	switch request.Capability {
	case CapabilityProcessSpawn:
		if request.Process == nil {
			return "", fmt.Errorf("Host process intent is required")
		}
		if err := request.Process.Validate(); err != nil {
			return "", err
		}
		intent = request.Process
	case CapabilityFilesystemRead, CapabilityFilesystemWrite:
		if request.Filesystem == nil {
			return "", fmt.Errorf("Host filesystem intent is required")
		}
		if err := request.Filesystem.Validate(); err != nil {
			return "", err
		}
		if request.Capability == CapabilityFilesystemRead && request.Filesystem.Operation != "read" {
			return "", fmt.Errorf("Host filesystem read capability cannot permit %q", request.Filesystem.Operation)
		}
		if request.Capability == CapabilityFilesystemWrite && request.Filesystem.Operation == "read" {
			return "", fmt.Errorf("Host filesystem write capability cannot permit read intent")
		}
		intent = request.Filesystem
	case CapabilityNetworkConnect, CapabilityNetworkListen:
		if request.Network == nil {
			return "", fmt.Errorf("Host network intent is required")
		}
		if err := request.Network.Validate(); err != nil {
			return "", err
		}
		wanted := "connect"
		if request.Capability == CapabilityNetworkListen {
			wanted = "listen"
		}
		if request.Network.Operation != wanted {
			return "", fmt.Errorf("Host network %s capability cannot permit %q", wanted, request.Network.Operation)
		}
		intent = request.Network
	case CapabilityDisplayCapture, CapabilityDisplayInput, CapabilityDisplayRecord, CapabilityDisplayPermission:
		if request.Display == nil {
			return "", fmt.Errorf("Host display intent is required")
		}
		if err := request.Display.Validate(); err != nil {
			return "", err
		}
		wanted := map[Capability]string{CapabilityDisplayCapture: "capture", CapabilityDisplayInput: "input", CapabilityDisplayRecord: "record", CapabilityDisplayPermission: "permission"}[request.Capability]
		if request.Display.Operation != wanted {
			return "", fmt.Errorf("Host display %s capability cannot permit %q", wanted, request.Display.Operation)
		}
		intent = request.Display
	case CapabilityPeripheralObserve, CapabilityPeripheralAccess:
		if request.Peripheral == nil {
			return "", fmt.Errorf("Host peripheral intent is required")
		}
		if err := request.Peripheral.Validate(); err != nil {
			return "", err
		}
		wanted := "observe"
		if request.Capability == CapabilityPeripheralAccess {
			wanted = "access"
		}
		if request.Peripheral.Operation != wanted {
			return "", fmt.Errorf("Host peripheral %s capability cannot permit %q", wanted, request.Peripheral.Operation)
		}
		intent = request.Peripheral
	default:
		return "", fmt.Errorf("unsupported Host capability %q", request.Capability)
	}
	payload, err := json.Marshal(intent)
	if err != nil {
		return "", err
	}
	digest := sha256.Sum256(payload)
	return hex.EncodeToString(digest[:]), nil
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
	digest, err := request.IntentDigest()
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
	digest, err := request.IntentDigest()
	if err != nil {
		return err
	}
	if permit.IntentDigest != digest {
		return fmt.Errorf("Host capability permit does not match native intent")
	}
	if request.Capability == CapabilityProcessSpawn || request.Capability == CapabilityFilesystemRead || request.Capability == CapabilityFilesystemWrite {
		if !validNativePath(permit.NativeTarget) {
			return fmt.Errorf("Host permit requires a canonical native target")
		}
		if request.Capability == CapabilityProcessSpawn && request.Process != nil && strings.TrimSpace(request.Process.WorkDir) != "" && !validNativePath(permit.NativeWorkDir) {
			return fmt.Errorf("Host process permit requires a canonical working directory")
		}
		if request.Capability == CapabilityProcessSpawn && permit.ProcessEnforcement != nil {
			if err := permit.ProcessEnforcement.Validate(); err != nil {
				return err
			}
		}
	}
	return nil
}

// ValidateCapabilityPermit is used by a Package immediately before a native
// action. It rejects denied, changed, expired, or identity-mismatched permits.
func ValidateCapabilityPermit(decision EnforcementDecision, request EnforcementRequest, now time.Time) error {
	if err := decision.Validate(request); err != nil {
		return err
	}
	if !decision.Allowed || decision.Permit == nil {
		return fmt.Errorf("Host capability %q was not allowed", request.Capability)
	}
	if now.UTC().After(decision.Permit.ExpiresAt) {
		return fmt.Errorf("Host capability %q permit expired", request.Capability)
	}
	return nil
}

// PermittedFilesystemTarget validates a filesystem decision immediately before
// use and returns the canonical native path selected by the Host broker.
func PermittedFilesystemTarget(decision EnforcementDecision, request EnforcementRequest, now time.Time) (string, error) {
	if request.Capability != CapabilityFilesystemRead && request.Capability != CapabilityFilesystemWrite {
		return "", fmt.Errorf("Host capability %q is not a filesystem capability", request.Capability)
	}
	if err := ValidateCapabilityPermit(decision, request, now); err != nil {
		return "", err
	}
	return decision.Permit.NativeTarget, nil
}

// PermittedProcessTarget validates a process decision immediately before use
// and returns the canonical executable selected by the Host broker.
func PermittedProcessTarget(decision EnforcementDecision, authorization packageprotocol.AuthorizationContext, packageID, nodeID, workerID, loadID string, intent ProcessIntent, now time.Time) (string, error) {
	permitted, err := PermittedProcessIntent(decision, authorization, packageID, nodeID, workerID, loadID, intent, now)
	if err != nil {
		return "", err
	}
	return permitted.Command, nil
}

// PermittedProcessIntent validates a process decision immediately before use
// and returns the canonical executable and working directory selected by the
// Host broker.
func PermittedProcessIntent(decision EnforcementDecision, authorization packageprotocol.AuthorizationContext, packageID, nodeID, workerID, loadID string, intent ProcessIntent, now time.Time) (ProcessIntent, error) {
	permitted, _, err := PermittedProcessLaunch(decision, authorization, packageID, nodeID, workerID, loadID, intent, now)
	return permitted, err
}

// PermittedProcessLaunch validates a process decision immediately before use
// and returns both the broker-selected canonical intent and its platform
// enforcement instruction.
func PermittedProcessLaunch(decision EnforcementDecision, authorization packageprotocol.AuthorizationContext, packageID, nodeID, workerID, loadID string, intent ProcessIntent, now time.Time) (ProcessIntent, ProcessEnforcement, error) {
	request := EnforcementRequest{
		Protocol: Version, RequestID: authorization.RequestID, Operation: OperationEnforce,
		Capability: CapabilityProcessSpawn, PackageID: packageID, NodeID: nodeID,
		WorkerID: workerID, ContainerID: authorization.ContainerID, PocketID: authorization.PocketID,
		ItemID: authorization.ItemID, LoadID: loadID, Authorization: authorization, Process: &intent,
	}
	if decision.Capability != CapabilityProcessSpawn {
		return ProcessIntent{}, ProcessEnforcement{}, fmt.Errorf("Host capability decision does not match its process request")
	}
	if err := ValidateCapabilityPermit(decision, request, now); err != nil {
		return ProcessIntent{}, ProcessEnforcement{}, err
	}
	permitted := intent
	permitted.Command = decision.Permit.NativeTarget
	permitted.WorkDir = decision.Permit.NativeWorkDir
	enforcement := ProcessEnforcement{Mode: ProcessEnforcementAdmissionOnly, Platform: "unknown", Mechanism: "legacy-permit"}
	if decision.Permit.ProcessEnforcement != nil {
		enforcement = *decision.Permit.ProcessEnforcement
	}
	return permitted, enforcement, nil
}

// ValidateProcessPermit is used by the Worker immediately before native
// execution. It prevents a command from changing after Host inspection.
func ValidateProcessPermit(decision EnforcementDecision, authorization packageprotocol.AuthorizationContext, packageID, nodeID, workerID, loadID string, intent ProcessIntent, now time.Time) error {
	_, err := PermittedProcessTarget(decision, authorization, packageID, nodeID, workerID, loadID, intent, now)
	return err
}
