package runtime

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	packagekernel "github.com/akive/xallet/backend/kernel"
	"github.com/google/uuid"
)

type PocketItemKind string

const (
	PocketItemNetwork     PocketItemKind = "network"
	PocketItemStorage     PocketItemKind = "storage"
	PocketItemDisplay     PocketItemKind = "display"
	PocketItemWorker      PocketItemKind = "worker"
	PocketItemContainer   PocketItemKind = "container"
	PocketItemVirtualizer PocketItemKind = "virtualizer"
	PocketItemOrganizer   PocketItemKind = "organizer"
)

type PocketItemGroup string

const (
	PocketItemGroupCore PocketItemGroup = "core"
	PocketItemGroupEdge PocketItemGroup = "edge"
)

type PocketItemMaterialization string

const (
	PocketItemMaterializesLoad  PocketItemMaterialization = "load"
	PocketItemMaterializesState PocketItemMaterialization = "state"
)

// PocketComposition contains Pocket-level container topology. It is not a
// separate application resource: container Items in the enclosing Pocket are
// compiled through the managed OCI controller as one composition. A
// distributed composition keeps the same portable Item declaration but
// materializes its container Items as independent Loads so a signed placement
// can select a different trusted Computer for each Item.
type PocketComposition struct {
	Mode      string                      `json:"mode,omitempty"`
	Domain    string                      `json:"domain,omitempty"`
	Placement PocketPlacement             `json:"placement,omitempty"`
	Rollout   PocketRolloutPolicy         `json:"rollout,omitempty"`
	Networks  map[string]NetworkSpec      `json:"networks,omitempty"`
	Volumes   map[string]PocketVolumeSpec `json:"volumes,omitempty"`
}

// PocketCore is the internal lowering shape for Core Items. Public Pockets
// author network, storage, and display as Items in group=core; these values
// feed legacy composition providers without creating a second public tree.
type PocketCoreKind string

const (
	PocketCoreNetwork PocketCoreKind = "network"
	PocketCoreStorage PocketCoreKind = "storage"
	PocketCoreDisplay PocketCoreKind = "display"
)

type PocketCore struct {
	ID        string         `json:"id"`
	Kind      PocketCoreKind `json:"kind"`
	Mode      string         `json:"mode,omitempty"`
	Class     string         `json:"class,omitempty"`
	Driver    string         `json:"driver,omitempty"`
	Scope     string         `json:"scope,omitempty"`
	Provider  string         `json:"provider,omitempty"`
	Reference string         `json:"reference,omitempty"`
	Access    string         `json:"access,omitempty"`
	Lifecycle string         `json:"lifecycle,omitempty"`
	Placement string         `json:"placement,omitempty"`
	Viewer    string         `json:"viewer,omitempty"`
}

// PocketItemState is the live state produced by a state-materialized Item.
// Core foundations and Organizers produce State; executable Items produce Loads.
type PocketItemState struct {
	Status         string    `json:"status"`
	Message        string    `json:"message,omitempty"`
	ComputerNodeID string    `json:"computerNodeId,omitempty"`
	Scope          string    `json:"scope,omitempty"`
	Driver         string    `json:"driver,omitempty"`
	Placement      string    `json:"placement,omitempty"`
	UpdatedAt      time.Time `json:"updatedAt,omitempty"`
}

// PocketItemUses names the Core capabilities an Item consumes. The runtime
// lowers network and storage uses to the OCI planner's existing network and
// logical-volume contracts; display remains a typed attachment intent.
type PocketItemUses struct {
	Network  string                     `json:"network,omitempty"`
	Storage  []PocketStorageAttachment  `json:"storage,omitempty"`
	Display  string                     `json:"display,omitempty"`
	Link     *PocketLinkUse             `json:"link,omitempty"`
	Builders []PocketBuilderRequirement `json:"builders,omitempty"`
}

// PocketProvisionSpec is the user-facing preparation intent for an
// Organizer Item. It is lowered to the existing approved shell Organizer
// plan during Pocket normalization; shell remains a provisioning method, not
// a general-purpose Load.
type PocketProvisionSpec struct {
	Driver  string                       `json:"driver"`
	Package string                       `json:"package"`
	Run     map[string]LoadScriptVariant `json:"run"`
	Verify  PocketProvisionVerification  `json:"verify"`
}

type PocketProvisionVerification struct {
	Builders []PocketBuilderRequirement `json:"builders"`
}

func (spec *PocketProvisionSpec) normalize() error {
	if spec == nil {
		return nil
	}
	spec.Driver = strings.ToLower(strings.TrimSpace(spec.Driver))
	if spec.Driver != "shell" {
		return errors.New("pocket provision driver must be shell")
	}
	spec.Package = strings.TrimSpace(spec.Package)
	if spec.Package == "" {
		return errors.New("pocket provision package is required")
	}
	if len(spec.Run) == 0 {
		return errors.New("pocket provision requires run variants")
	}
	for platform, variant := range spec.Run {
		if strings.TrimSpace(platform) == "" || strings.TrimSpace(variant.Script) == "" {
			return errors.New("pocket provision has an incomplete run variant")
		}
		if !supportedOrganizerShell(variant.Shell) {
			return fmt.Errorf("pocket provision uses unsupported shell %q", variant.Shell)
		}
	}
	if len(spec.Verify.Builders) == 0 {
		return errors.New("pocket provision requires at least one Builder verification")
	}
	for index := range spec.Verify.Builders {
		requirement, err := normalizePocketBuilderRequirement(spec.Verify.Builders[index])
		if err != nil {
			return err
		}
		spec.Verify.Builders[index] = requirement
	}
	return nil
}

// PocketBuilderRequirement names a portable executable capability. It does not
// carry a local executable path; that is resolved against a target Computer.
// It accepts concise YAML such as `runtime.python>=3.12`.
type PocketBuilderRequirement struct {
	Capability string `json:"capability"`
	Version    string `json:"version,omitempty"`
}

func (r *PocketBuilderRequirement) UnmarshalJSON(data []byte) error {
	var concise string
	if err := json.Unmarshal(data, &concise); err == nil {
		capability, version := splitBuilderRequirement(concise)
		r.Capability, r.Version = capability, version
		return nil
	}
	type raw PocketBuilderRequirement
	var value raw
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&value); err != nil {
		return err
	}
	*r = PocketBuilderRequirement(value)
	return nil
}

// PocketItemRuntime is derived execution state. It is returned with an Item
// view but is never portable Pocket intent.
type PocketItemRuntime struct {
	Uses        map[string]PocketItemUseRuntime `json:"uses,omitempty"`
	Container   *PocketContainerRuntime         `json:"container,omitempty"`
	Virtualizer *PocketVirtualizerRuntime       `json:"virtualizer,omitempty"`
}

// PocketContainerRuntime is the observed execution foundation selected for a
// container Item. It is derived from the Computer inventory and is never part
// of portable Pocket intent. The selected OCI Manager Package creates the
// resulting Container through its engine adapter.
type PocketContainerRuntime struct {
	Status          string                        `json:"status"`
	Message         string                        `json:"message,omitempty"`
	ComputerNodeID  string                        `json:"computerNodeId,omitempty"`
	PackageID       string                        `json:"packageId,omitempty"`
	GuestComputerID string                        `json:"guestComputerId,omitempty"`
	EngineID        EngineID                      `json:"engineId,omitempty"`
	ObservedAt      time.Time                     `json:"observedAt,omitempty"`
	Resolution      packagekernel.ResolutionTrail `json:"resolution,omitempty"`
}

// PocketVirtualizerRuntime records the local virtualizer Organizer Package selected for a
// virtualizer Item and the guest Computer it observes. It never substitutes a
// guest address, account, or host identity for the guest's own Xallet node.
type PocketVirtualizerRuntime struct {
	Status             string                        `json:"status"`
	Message            string                        `json:"message,omitempty"`
	ComputerNodeID     string                        `json:"computerNodeId,omitempty"`
	OrganizerPackageID string                        `json:"organizerPackageId,omitempty"`
	GuestComputerID    string                        `json:"guestComputerId,omitempty"`
	GuestNodeID        string                        `json:"guestNodeId,omitempty"`
	Hypervisor         string                        `json:"hypervisor,omitempty"`
	ObservedAt         time.Time                     `json:"observedAt,omitempty"`
	Resolution         packagekernel.ResolutionTrail `json:"resolution,omitempty"`
}

// PocketItemUseRuntime is the generic public view of resolving a declared
// Item use. Link context resolution is provider-neutral at this boundary.
type PocketItemUseRuntime struct {
	Status      string                    `json:"status"`
	Message     string                    `json:"message,omitempty"`
	Candidates  []PocketItemUseTarget     `json:"candidates,omitempty"`
	Selected    *PocketItemUseTarget      `json:"selected,omitempty"`
	Resolutions []PocketItemUseResolution `json:"resolutions,omitempty"`
}

type PocketItemUseResolution struct {
	Capability string                        `json:"capability"`
	Version    string                        `json:"version,omitempty"`
	Resolution packagekernel.ResolutionTrail `json:"resolution"`
}

type PocketItemUseTarget struct {
	ComputerNodeID string `json:"computerNodeId"`
	PackageID      string `json:"packageId"`
	ContextID      string `json:"contextId"`
	Capability     string `json:"capability,omitempty"`
	Version        string `json:"version,omitempty"`
}

// PocketLinkUse is portable intent for a Link capability. It selects an
// observed Package and capabilities, never an ephemeral live context.
type PocketLinkUse struct {
	PackageID    string   `json:"packageId,omitempty"`
	Capabilities []string `json:"capabilities"`
}

type PocketStorageAttachment struct {
	Ref      string `json:"ref"`
	Mount    string `json:"mount"`
	ReadOnly bool   `json:"readOnly,omitempty"`
}

// PocketItemConnection is a typed, private Item-to-Item relationship. It is
// declarative state for provider adapters such as interaction engines; Xallet
// continues to own the target Item and its endpoints.
type PocketItemConnection struct {
	Item     string         `json:"item"`
	Endpoint string         `json:"endpoint"`
	Engine   map[string]any `json:"engine,omitempty"`
}

type PocketPlacement struct {
	Strategy string `json:"strategy,omitempty"`
}

// PocketPackageInstall remains an internal package-adapter recipe. Portable
// Pocket authoring uses Organizer commands instead of package setup records.
type PocketPackageInstall struct {
	Command string   `json:"command"`
	Args    []string `json:"args,omitempty"`
}

type PocketPackage struct {
	Name    string                `json:"name"`
	Binary  string                `json:"binary,omitempty"`
	Install *PocketPackageInstall `json:"install,omitempty"`
}

// UnmarshalJSON accepts the concise YAML/JSON form ("ffmpeg") as well as
// the expanded package object used when selecting a binary or approval mode.
func (p *PocketPackage) UnmarshalJSON(data []byte) error {
	var name string
	if err := json.Unmarshal(data, &name); err == nil {
		p.Name = name
		return nil
	}
	type rawPocketPackage PocketPackage
	var value rawPocketPackage
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&value); err != nil {
		return err
	}
	*p = PocketPackage(value)
	return nil
}

// PocketOrganizer is the internal normalized configuration used by the
// organizer plugin protocol. Authored Pockets represent it as an Item with
// kind=organizer; it is not a separate Pocket-level resource.
type PocketOrganizer struct {
	Plugin    *PluginReference `json:"plugin,omitempty"`
	Provider  string           `json:"provider,omitempty"`
	Component string           `json:"component,omitempty"`
	Project   string           `json:"project,omitempty"`
	CWD       string           `json:"cwd,omitempty"`
	// Approval defaults to required. Use automatic only for a deliberately
	// trusted Pocket whose organizer may apply and remove changes unattended.
	Approval      string         `json:"approval,omitempty"`
	DesiredStatus string         `json:"desiredStatus,omitempty"`
	Configuration map[string]any `json:"configuration,omitempty"`
}

type PocketOrganizerApprovalStatus string

const (
	OrganizerApprovalPending  PocketOrganizerApprovalStatus = "pending"
	OrganizerApprovalApproved PocketOrganizerApprovalStatus = "approved"
	OrganizerApprovalRejected PocketOrganizerApprovalStatus = "rejected"
)

type PocketOrganizerObservation struct {
	ResourceCount int      `json:"resourceCount,omitempty"`
	DesiredCount  int      `json:"desiredCount,omitempty"`
	ReadyCount    int      `json:"readyCount,omitempty"`
	NativeIDs     []string `json:"nativeIds,omitempty"`
}

type PocketOrganizerPlanChange struct {
	ID       string `json:"id"`
	Action   string `json:"action"`
	Resource string `json:"resource,omitempty"`
	Summary  string `json:"summary,omitempty"`
}

// PocketOrganizerPlan is the durable safe projection of the last Organizer
// plan. It contains enough information for the kernel to explain and gate the
// next mutation without retaining provider commands or native payloads.
type PocketOrganizerPlan struct {
	ID               string                      `json:"id"`
	Status           string                      `json:"status,omitempty"`
	RequiresApproval bool                        `json:"requiresApproval,omitempty"`
	Changes          []PocketOrganizerPlanChange `json:"changes,omitempty"`
}

// PocketOrganizerState is the durable observation of a Pocket organizer. It
// is not a Load because an organizer is a control-plane integration, not a
// Worker, Container, or virtualizer it creates.
type PocketOrganizerState struct {
	Status            LoadStatus                    `json:"status,omitempty"`
	Message           string                        `json:"message,omitempty"`
	NativeID          string                        `json:"nativeId,omitempty"`
	Endpoint          string                        `json:"endpoint,omitempty"`
	Fingerprint       string                        `json:"fingerprint,omitempty"`
	ApprovalID        string                        `json:"approvalId,omitempty"`
	ApprovalAction    string                        `json:"approvalAction,omitempty"`
	ApprovalStatus    PocketOrganizerApprovalStatus `json:"approvalStatus,omitempty"`
	Plan              *PocketOrganizerPlan          `json:"plan,omitempty"`
	ComputerNodeID    string                        `json:"computerNodeId,omitempty"`
	ManagerPackageIDs []string                      `json:"managerPackageIds,omitempty"`
	Observation       PocketOrganizerObservation    `json:"observation,omitempty"`
	ObservedAt        time.Time                     `json:"observedAt,omitempty"`
	UpdatedAt         time.Time                     `json:"updatedAt,omitempty"`
}

type PocketItem struct {
	ID              string                    `json:"id"`
	Group           PocketItemGroup           `json:"group"`
	Kind            PocketItemKind            `json:"kind"`
	Materialization PocketItemMaterialization `json:"materialization,omitempty"`
	Name            string                    `json:"name,omitempty"`
	Source          string                    `json:"source,omitempty"`
	Runner          string                    `json:"runner,omitempty"`
	Provider        string                    `json:"provider,omitempty"`
	Reference       string                    `json:"reference,omitempty"`
	Component       string                    `json:"component,omitempty"`
	Plugin          *PluginReference          `json:"plugin,omitempty"`
	Organizer       string                    `json:"organizer,omitempty"`
	Project         string                    `json:"project,omitempty"`
	CWD             string                    `json:"cwd,omitempty"`
	Approval        string                    `json:"approval,omitempty"`
	OrganizerState  *PocketOrganizerState     `json:"organizerState,omitempty"`
	State           *PocketItemState          `json:"state,omitempty"`
	DesiredStatus   string                    `json:"desiredStatus,omitempty"`
	LoadIDs         []string                  `json:"loadIds,omitempty"`
	Configuration   map[string]any            `json:"configuration,omitempty"`
	Provision       *PocketProvisionSpec      `json:"provision,omitempty"`
	Uses            PocketItemUses            `json:"uses,omitempty"`
	Runtime         *PocketItemRuntime        `json:"runtime,omitempty"`
	Connects        []PocketItemConnection    `json:"connects,omitempty"`
	// Core Item fields. Network, storage, and display Items use these directly.
	Mode      string `json:"mode,omitempty"`
	Class     string `json:"class,omitempty"`
	Driver    string `json:"driver,omitempty"`
	Scope     string `json:"scope,omitempty"`
	Access    string `json:"access,omitempty"`
	Lifecycle string `json:"lifecycle,omitempty"`
	Placement string `json:"placement,omitempty"`
	Viewer    string `json:"viewer,omitempty"`

	// Container Item fields. They are populated when a Pocket Item represents
	// a container composition member; Workers and virtualizers use the
	// provider-neutral fields above.
	Image             string                     `json:"image,omitempty"`
	Build             *ImageBuildSpec            `json:"build,omitempty"`
	PullPolicy        string                     `json:"pullPolicy,omitempty"`
	Platform          string                     `json:"platform,omitempty"`
	Replicas          int                        `json:"replicas,omitempty"`
	Command           []string                   `json:"command,omitempty"`
	Environment       map[string]string          `json:"environment,omitempty"`
	Secrets           map[string]SecretReference `json:"secrets,omitempty"`
	Volumes           []VolumeSpec               `json:"volumes,omitempty"`
	Mounts            []PocketVolumeMount        `json:"mounts,omitempty"`
	Networks          []string                   `json:"networks,omitempty"`
	Resources         ResourceSpec               `json:"resources,omitempty"`
	Devices           []DeviceSpec               `json:"devices,omitempty"`
	Health            *ContainerHealthSpec       `json:"health,omitempty"`
	Startup           *StartupPolicy             `json:"startup,omitempty"`
	User              string                     `json:"user,omitempty"`
	WorkingDir        string                     `json:"workingDir,omitempty"`
	ReadOnly          bool                       `json:"readOnly,omitempty"`
	DependsOn         map[string]Dependency      `json:"depends_on,omitempty"`
	Init              bool                       `json:"init,omitempty"`
	Privileged        bool                       `json:"privileged,omitempty"`
	CapAdd            []string                   `json:"capAdd,omitempty"`
	SecurityOpt       []string                   `json:"securityOpt,omitempty"`
	RunArgs           []string                   `json:"runArgs,omitempty"`
	PreStartCommands  []string                   `json:"preStartCommands,omitempty"`
	PostStartCommands []string                   `json:"postStartCommands,omitempty"`
	Extension         PocketItemExtension        `json:"x-xallet,omitempty"`
}

type PocketItemInput struct {
	ID            string                 `json:"id,omitempty"`
	Group         PocketItemGroup        `json:"group,omitempty"`
	Kind          PocketItemKind         `json:"kind"`
	Name          string                 `json:"name,omitempty"`
	Source        string                 `json:"source,omitempty"`
	Runner        string                 `json:"runner,omitempty"`
	Provider      string                 `json:"provider,omitempty"`
	Reference     string                 `json:"reference,omitempty"`
	Component     string                 `json:"component,omitempty"`
	Plugin        *PluginReference       `json:"plugin,omitempty"`
	Organizer     string                 `json:"organizer,omitempty"`
	Project       string                 `json:"project,omitempty"`
	CWD           string                 `json:"cwd,omitempty"`
	Approval      string                 `json:"approval,omitempty"`
	Replicas      int                    `json:"replicas,omitempty"`
	DesiredStatus string                 `json:"desiredStatus,omitempty"`
	Configuration map[string]any         `json:"configuration,omitempty"`
	Provision     *PocketProvisionSpec   `json:"provision,omitempty"`
	Uses          PocketItemUses         `json:"uses,omitempty"`
	Connects      []PocketItemConnection `json:"connects,omitempty"`
	Mode          string                 `json:"mode,omitempty"`
	Class         string                 `json:"class,omitempty"`
	Driver        string                 `json:"driver,omitempty"`
	Scope         string                 `json:"scope,omitempty"`
	Access        string                 `json:"access,omitempty"`
	Lifecycle     string                 `json:"lifecycle,omitempty"`
	Placement     string                 `json:"placement,omitempty"`
	Viewer        string                 `json:"viewer,omitempty"`

	// Container composition fields. These are direct Item fields rather than
	// a second Compose/Application document shape.
	Image             string                     `json:"image,omitempty"`
	Build             *ImageBuildSpec            `json:"build,omitempty"`
	PullPolicy        string                     `json:"pullPolicy,omitempty"`
	Platform          string                     `json:"platform,omitempty"`
	Command           []string                   `json:"command,omitempty"`
	Environment       map[string]string          `json:"environment,omitempty"`
	Secrets           map[string]SecretReference `json:"secrets,omitempty"`
	Volumes           []VolumeSpec               `json:"volumes,omitempty"`
	Mounts            []PocketVolumeMount        `json:"mounts,omitempty"`
	Networks          []string                   `json:"networks,omitempty"`
	Resources         ResourceSpec               `json:"resources,omitempty"`
	Devices           []DeviceSpec               `json:"devices,omitempty"`
	Health            *ContainerHealthSpec       `json:"health,omitempty"`
	Startup           *StartupPolicy             `json:"startup,omitempty"`
	User              string                     `json:"user,omitempty"`
	WorkingDir        string                     `json:"workingDir,omitempty"`
	ReadOnly          bool                       `json:"readOnly,omitempty"`
	DependsOn         map[string]Dependency      `json:"dependsOn,omitempty"`
	Init              bool                       `json:"init,omitempty"`
	Privileged        bool                       `json:"privileged,omitempty"`
	CapAdd            []string                   `json:"capAdd,omitempty"`
	SecurityOpt       []string                   `json:"securityOpt,omitempty"`
	RunArgs           []string                   `json:"runArgs,omitempty"`
	PreStartCommands  []string                   `json:"preStartCommands,omitempty"`
	PostStartCommands []string                   `json:"postStartCommands,omitempty"`
	Engine            EnginePlacement            `json:"engine,omitempty"`
	Endpoints         map[string]EndpointSpec    `json:"endpoints,omitempty"`
}

type PocketInput struct {
	ID            string             `json:"id,omitempty"`
	ApplicationID string             `json:"applicationId,omitempty"`
	Name          string             `json:"name,omitempty"`
	Composition   *PocketComposition `json:"composition,omitempty"`
	Items         []PocketItemInput  `json:"items"`
}

// LoadSpec is the provider-neutral desired description of a live Load.
type LoadSpec struct {
	LoadID        string           `json:"loadId"`
	PocketID      string           `json:"pocketId"`
	ItemID        string           `json:"itemId"`
	Kind          PocketItemKind   `json:"kind"`
	Source        string           `json:"source,omitempty"`
	Runner        string           `json:"runner,omitempty"`
	Provider      string           `json:"provider,omitempty"`
	Component     string           `json:"component,omitempty"`
	Plugin        *PluginReference `json:"plugin,omitempty"`
	DesiredStatus LoadStatus       `json:"desiredStatus"`
	Configuration map[string]any   `json:"configuration,omitempty"`
}

// Load is the live runtime realization of a Pocket Item. It exposes a
// provider-neutral spec and observation rather than a Manifest/State wrapper.
type Load struct {
	LoadID string `json:"loadId"`
	ID     string `json:"id,omitempty"`
	// ContainerID is the Xallet-owned isolation identity for a Manager-created
	// Container. EngineNativeID remains provider-owned and is not the graph ID.
	ContainerID    string          `json:"containerId,omitempty"`
	PocketID       string          `json:"pocketId"`
	ItemID         string          `json:"itemId"`
	Kind           PocketItemKind  `json:"kind"`
	ServiceID      string          `json:"serviceId,omitempty"`
	ApplicationID  string          `json:"applicationId,omitempty"`
	Replica        int             `json:"replica,omitempty"`
	EngineID       EngineID        `json:"engineId,omitempty"`
	EngineNativeID string          `json:"engineNativeId,omitempty"`
	NativeID       string          `json:"nativeId,omitempty"`
	Endpoint       string          `json:"endpoint,omitempty"`
	Status         LoadStatus      `json:"status,omitempty"`
	LastError      string          `json:"lastError,omitempty"`
	Health         string          `json:"health,omitempty"`
	Healthy        bool            `json:"healthy,omitempty"`
	ObservedAt     time.Time       `json:"observedAt,omitempty"`
	CreatedAt      time.Time       `json:"createdAt,omitempty"`
	UpdatedAt      time.Time       `json:"updatedAt,omitempty"`
	Spec           LoadSpec        `json:"spec"`
	Observation    LoadObservation `json:"observation"`
}

type PocketRecord struct {
	PocketID string `json:"pocketId"`
	// ApplicationID is an in-memory binding to the older OCI composition
	// controller. It is reconstructed from the provider plan and is never
	// persisted or projected as a second Pocket identity.
	ApplicationID string             `json:"-"`
	Name          string             `json:"name,omitempty"`
	Composition   *PocketComposition `json:"composition,omitempty"`
	Items         []PocketItem       `json:"items,omitempty"`
	LoadIDs       []string           `json:"loadIds"`
}

// UnmarshalJSON accepts the one historical persistence field required to
// migrate existing snapshots. New snapshots omit it and reconstruct the
// private controller binding from canonical Pocket IDs.
func (record *PocketRecord) UnmarshalJSON(data []byte) error {
	type alias PocketRecord
	var persisted struct {
		alias
		LegacyApplicationID string `json:"applicationId,omitempty"`
	}
	if err := json.Unmarshal(data, &persisted); err != nil {
		return err
	}
	*record = PocketRecord(persisted.alias)
	record.ApplicationID = strings.TrimSpace(persisted.LegacyApplicationID)
	return nil
}

// PocketIntent is the portable, peer-replicable part of a Pocket. Load IDs,
// organizer progress, and Computer-specific foundations are deliberately not
// included: every Computer materializes its own local observations and waits
// for a signed placement command before it executes a replicated Item.
type PocketIntent struct {
	PocketID      string             `json:"pocketId"`
	ApplicationID string             `json:"applicationId,omitempty"`
	Name          string             `json:"name,omitempty"`
	Composition   *PocketComposition `json:"composition,omitempty"`
	Items         []PocketItem       `json:"items"`
}

func pocketIntentFromRecord(record PocketRecord) PocketIntent {
	intent := PocketIntent{
		PocketID:      record.PocketID,
		ApplicationID: record.ApplicationID,
		Name:          record.Name,
		Composition:   clonePocketComposition(record.Composition),
		Items:         clonePocketItems(record.Items),
	}
	for index := range intent.Items {
		intent.Items[index].LoadIDs = nil
		intent.Items[index].Runtime = nil
		intent.Items[index].State = nil
		intent.Items[index].OrganizerState = nil
	}
	return intent
}

func pocketInputFromIntent(intent PocketIntent) (PocketInput, error) {
	items, err := json.Marshal(intent.Items)
	if err != nil {
		return PocketInput{}, err
	}
	var inputItems []PocketItemInput
	if err := json.Unmarshal(items, &inputItems); err != nil {
		return PocketInput{}, err
	}
	return PocketInput{
		ID: intent.PocketID, ApplicationID: intent.ApplicationID, Name: intent.Name,
		Composition: clonePocketComposition(intent.Composition), Items: inputItems,
	}, nil
}

// Pocket is the canonical user-defined execution intent. It may contain
// declared Items and the live Loads materialized from those Items.
type Pocket struct {
	PocketID      string             `json:"pocketId"`
	ApplicationID string             `json:"applicationId,omitempty"`
	Name          string             `json:"name,omitempty"`
	Composition   *PocketComposition `json:"composition,omitempty"`
	Items         []PocketItem       `json:"items"`
	Loads         []Load             `json:"loads"`
}

type PocketView struct {
	PocketID      string             `json:"pocketId"`
	ApplicationID string             `json:"applicationId,omitempty"`
	Name          string             `json:"name,omitempty"`
	Composition   *PocketComposition `json:"composition,omitempty"`
	Items         []PocketItem       `json:"items"`
	Status        string             `json:"status,omitempty"`
	DesiredStatus string             `json:"desiredStatus,omitempty"`
	Message       string             `json:"message,omitempty"`
	Loads         []Load             `json:"loads"`
}

func newPocketView(record PocketRecord, loads []Load) PocketView {
	return PocketView{
		PocketID:      record.PocketID,
		ApplicationID: record.ApplicationID,
		Name:          record.Name,
		Composition:   clonePocketComposition(record.Composition),
		Items:         clonePocketItems(record.Items),
		Loads:         loads,
	}
}

func newLoadView(pocketID string, item PocketItem, manifest Manifest, state State) Load {
	desired := state.DesiredStatus
	if desired == "" {
		desired = StatusStopped
	}
	return Load{
		LoadID:        manifest.ID,
		PocketID:      pocketID,
		ItemID:        item.ID,
		Kind:          item.Kind,
		ServiceID:     manifest.ServiceID,
		ApplicationID: manifest.ApplicationID,
		NativeID:      state.NativeID,
		Endpoint:      state.Endpoint,
		Spec: LoadSpec{
			LoadID: manifest.ID, PocketID: pocketID, ItemID: item.ID, Kind: item.Kind,
			Source: item.Source, Runner: item.Runner, Provider: item.Provider, Component: item.Component, Plugin: clonePluginReference(item.Plugin), DesiredStatus: desired,
			Configuration: clonePocketConfiguration(item.Configuration),
		},
		Observation: loadObservationFromState(pocketID, item, state),
	}
}

func newPocketLoad(pocketID, applicationID string, instance Load, item PocketItem) Load {
	status := StatusStopped
	if instance.Status == LoadRunning {
		status = StatusRunning
	} else if instance.Status == LoadFailed {
		status = StatusFailed
	}
	if item.ID == "" {
		item = PocketItem{ID: instance.ServiceID, Kind: PocketItemContainer, Name: instance.ServiceID, Source: instance.ServiceID}
	}
	desired := itemDesiredStatus(item)
	return Load{
		LoadID:        instance.ID,
		PocketID:      pocketID,
		ItemID:        instance.ServiceID,
		Kind:          PocketItemContainer,
		ServiceID:     instance.ServiceID,
		ApplicationID: applicationID,
		Spec:          LoadSpec{LoadID: instance.ID, PocketID: pocketID, ItemID: item.ID, Kind: item.Kind, Source: item.Source, Runner: item.Runner, Provider: item.Provider, Component: item.Component, Plugin: clonePluginReference(item.Plugin), DesiredStatus: desired, Configuration: clonePocketConfiguration(item.Configuration)},
		Observation:   pocketLoadObservation(instance, pocketID, item, status),
	}
}

func pocketLoadObservation(instance Load, pocketID string, item PocketItem, status LoadStatus) LoadObservation {
	health := HealthState{Status: HealthUnknown}
	if instance.Health != "" {
		health.Message = instance.Health
		if instance.Healthy {
			health.Status = HealthHealthy
		} else {
			health.Status = HealthUnhealthy
		}
	}
	return LoadObservation{LoadID: instance.ID, PocketID: pocketID, ItemID: item.ID, Kind: item.Kind, ServiceID: instance.ServiceID, Status: status, DesiredStatus: itemDesiredStatus(item), InstanceCount: 1, Health: health, Message: instance.LastError, ObservedAt: instance.UpdatedAt}
}

func (s *Store) ListPocketViews(serviceID string) []PocketView {
	s.mu.RLock()
	defer s.mu.RUnlock()
	views := make([]PocketView, 0, len(s.pockets))
	for _, record := range s.pockets {
		view := PocketView{PocketID: record.PocketID, ApplicationID: record.ApplicationID, Name: record.Name, Composition: clonePocketComposition(record.Composition), Items: clonePocketItems(record.Items), Loads: []Load{}}
		if record.ApplicationID != "" {
			if application, ok := s.pocketRuntimes[record.ApplicationID]; ok {
				view.Status = string(application.Status)
				view.DesiredStatus = string(application.Desired)
				view.Message = application.LastError
			}
		}
		for _, loadID := range record.LoadIDs {
			if manifest, ok := s.manifests[loadID]; ok {
				if serviceID != "" && manifest.ServiceID != serviceID {
					continue
				}
				item := itemForManifest(manifest, loadID)
				for _, candidate := range record.Items {
					if containsPocketString(candidate.LoadIDs, loadID) {
						item = candidate
						break
					}
				}
				load := newLoadView(record.PocketID, item, manifest, s.states[loadID])
				if instance, found := s.pocketLoadForIDLocked(manifest.ApplicationID, loadID); found {
					load.Observation = pocketLoadObservation(instance, record.PocketID, item, pocketLoadStatus(instance))
				}
				view.Loads = append(view.Loads, load)
				continue
			}
			for applicationID, application := range s.pocketRuntimes {
				for _, instance := range application.Loads {
					if instance.ID != loadID || (serviceID != "" && instance.ServiceID != serviceID) {
						continue
					}
					item := PocketItem{}
					for _, candidate := range record.Items {
						if candidate.ID == instance.ServiceID {
							item = candidate
							break
						}
					}
					view.Loads = append(view.Loads, newPocketLoad(record.PocketID, applicationID, instance, item))
				}
			}
		}
		if serviceID != "" && len(view.Loads) == 0 {
			continue
		}
		if len(view.Loads) > 0 && view.Status == "" {
			view.Status = string(view.Loads[0].Observation.Status)
			view.DesiredStatus = string(view.Loads[0].Observation.DesiredStatus)
			view.Message = view.Loads[0].Observation.Message
		}
		if len(view.Items) == 0 {
			for _, load := range view.Loads {
				view.Items = append(view.Items, PocketItem{ID: load.ItemID, Kind: load.Kind, Materialization: PocketItemMaterializesLoad, Name: load.ServiceID, LoadIDs: []string{load.LoadID}})
			}
		}
		views = append(views, view)
	}
	sort.Slice(views, func(i, j int) bool { return views[i].PocketID < views[j].PocketID })
	return views
}

func pocketLoadStatus(instance Load) LoadStatus {
	switch instance.Status {
	case LoadRunning:
		return StatusRunning
	case LoadCreated:
		return StatusStarting
	case LoadFailed:
		return StatusFailed
	default:
		return StatusStopped
	}
}

func (s *Store) pocketLoadForIDLocked(applicationID, loadID string) (Load, bool) {
	if applicationID == "" {
		return Load{}, false
	}
	application, ok := s.pocketRuntimes[applicationID]
	if !ok {
		return Load{}, false
	}
	for _, instance := range application.Loads {
		instanceLoadID := instance.LoadID
		if instanceLoadID == "" {
			instanceLoadID = pocketLoadID(applicationID, instance.ServiceID, instance.Replica)
		}
		if instanceLoadID == loadID {
			return instance, true
		}
	}
	return Load{}, false
}

func clonePocketItems(items []PocketItem) []PocketItem {
	if items == nil {
		return []PocketItem{}
	}
	cloned := make([]PocketItem, len(items))
	for index, item := range items {
		cloned[index] = item
		cloned[index].LoadIDs = append([]string(nil), item.LoadIDs...)
		cloned[index].Plugin = clonePluginReference(item.Plugin)
		cloned[index].Uses = clonePocketItemUses(item.Uses)
		cloned[index].Provision = clonePocketProvision(item.Provision)
		cloned[index].Runtime = clonePocketItemRuntime(item.Runtime)
		cloned[index].Connects = clonePocketItemConnections(item.Connects)
		if item.OrganizerState != nil {
			state := clonePocketOrganizerState(*item.OrganizerState)
			cloned[index].OrganizerState = &state
		}
		if item.State != nil {
			state := *item.State
			cloned[index].State = &state
		}
		if item.Configuration != nil {
			cloned[index].Configuration = map[string]any{}
			for key, value := range item.Configuration {
				cloned[index].Configuration[key] = value
			}
		}
	}
	return cloned
}

func clonePocketProvision(provision *PocketProvisionSpec) *PocketProvisionSpec {
	if provision == nil {
		return nil
	}
	cloned := *provision
	cloned.Run = cloneLoadScriptVariants(provision.Run)
	cloned.Verify.Builders = append([]PocketBuilderRequirement(nil), provision.Verify.Builders...)
	return &cloned
}

func clonePocketCore(core []PocketCore) []PocketCore {
	return append([]PocketCore(nil), core...)
}

func clonePocketItemUses(uses PocketItemUses) PocketItemUses {
	uses.Storage = append([]PocketStorageAttachment(nil), uses.Storage...)
	uses.Builders = append([]PocketBuilderRequirement(nil), uses.Builders...)
	if uses.Link != nil {
		link := *uses.Link
		link.Capabilities = append([]string(nil), uses.Link.Capabilities...)
		uses.Link = &link
	}
	return uses
}

func clonePocketItemRuntime(runtime *PocketItemRuntime) *PocketItemRuntime {
	if runtime == nil {
		return nil
	}
	cloned := &PocketItemRuntime{Uses: map[string]PocketItemUseRuntime{}}
	for name, value := range runtime.Uses {
		value.Candidates = append([]PocketItemUseTarget(nil), value.Candidates...)
		if value.Selected != nil {
			selected := *value.Selected
			value.Selected = &selected
		}
		cloned.Uses[name] = value
	}
	if runtime.Container != nil {
		container := *runtime.Container
		cloned.Container = &container
	}
	if runtime.Virtualizer != nil {
		virtualizer := *runtime.Virtualizer
		cloned.Virtualizer = &virtualizer
	}
	return cloned
}

func clonePocketItemConnections(connections []PocketItemConnection) []PocketItemConnection {
	if connections == nil {
		return nil
	}
	cloned := make([]PocketItemConnection, len(connections))
	for index, connection := range connections {
		cloned[index] = connection
		cloned[index].Engine = clonePocketConfiguration(connection.Engine)
	}
	return cloned
}

func clonePocketComposition(composition *PocketComposition) *PocketComposition {
	if composition == nil {
		return nil
	}
	cloned := *composition
	if composition.Networks != nil {
		cloned.Networks = make(map[string]NetworkSpec, len(composition.Networks))
		for id, network := range composition.Networks {
			cloned.Networks[id] = network
		}
	}
	if composition.Volumes != nil {
		cloned.Volumes = make(map[string]PocketVolumeSpec, len(composition.Volumes))
		for id, volume := range composition.Volumes {
			cloned.Volumes[id] = volume
		}
	}
	return &cloned
}

func cloneStartupPolicy(policy *StartupPolicy) *StartupPolicy {
	if policy == nil {
		return nil
	}
	cloned := *policy
	return &cloned
}

func cloneDependencies(values map[string]Dependency) map[string]Dependency {
	if values == nil {
		return nil
	}
	cloned := make(map[string]Dependency, len(values))
	for id, value := range values {
		cloned[id] = value
	}
	return cloned
}

func clonePocketConfiguration(configuration map[string]any) map[string]any {
	if configuration == nil {
		return nil
	}
	cloned := make(map[string]any, len(configuration))
	for key, value := range configuration {
		cloned[key] = value
	}
	return cloned
}

func clonePluginReference(reference *PluginReference) *PluginReference {
	if reference == nil {
		return nil
	}
	cloned := *reference
	return &cloned
}

func clonePocketOrganizer(organizer *PocketOrganizer) *PocketOrganizer {
	if organizer == nil {
		return nil
	}
	cloned := *organizer
	cloned.Plugin = clonePluginReference(organizer.Plugin)
	cloned.Configuration = clonePocketConfiguration(organizer.Configuration)
	return &cloned
}

func clonePocketOrganizerState(state PocketOrganizerState) PocketOrganizerState {
	state.ManagerPackageIDs = append([]string(nil), state.ManagerPackageIDs...)
	state.Observation.NativeIDs = append([]string(nil), state.Observation.NativeIDs...)
	if state.Plan != nil {
		plan := *state.Plan
		plan.Changes = append([]PocketOrganizerPlanChange(nil), state.Plan.Changes...)
		state.Plan = &plan
	}
	return state
}

func loadObservationFromState(pocketID string, item PocketItem, state State) LoadObservation {
	return LoadObservation{
		LoadID:           state.LoadID,
		PocketID:         pocketID,
		ItemID:           item.ID,
		Kind:             item.Kind,
		ServiceID:        state.ServiceID,
		NodeID:           string(state.Host),
		BuilderPackageID: state.BuilderPackageID,
		DesiredStatus:    state.DesiredStatus,
		Status:           state.Status,
		Message:          state.Message,
		Health:           state.Health,
		InstanceCount:    loadInstanceCount(state),
		Process:          state.Process,
		VirtualMachine:   state.VirtualMachine,
		ObservedAt:       state.UpdatedAt,
	}
}

func loadInstanceCount(state State) int {
	if state.Process != nil || state.VirtualMachine != nil {
		if state.Status == StatusRunning || state.Status == StatusStarting {
			return 1
		}
	}
	return 0
}

func itemForManifest(manifest Manifest, loadID string) PocketItem {
	kind := PocketItemWorker
	for _, target := range manifest.Hosts {
		if target.Driver == nil {
			continue
		}
		switch target.Driver.Kind {
		case DriverOCI, DriverDevContainer:
			kind = PocketItemContainer
		case DriverVirtualMachine:
			kind = PocketItemVirtualizer
		case DriverProcess, DriverScriptedLoad:
			kind = PocketItemWorker
		}
		break
	}
	return PocketItem{ID: manifest.ServiceID, Kind: kind, Materialization: PocketItemMaterializesLoad, Name: manifest.Name, Source: manifest.ServiceID, LoadIDs: []string{loadID}, DesiredStatus: string(StatusStopped)}
}

func normalizePocketItems(items []PocketItemInput, _ []PocketCore) ([]PocketItem, error) {
	// Assign stable IDs and normalize Core Items first so every Item can refer
	// to foundations by Item ID through uses.network/storage/display.
	prepared := append([]PocketItemInput(nil), items...)
	seen := map[string]bool{}
	for index := range prepared {
		prepared[index].ID = strings.TrimSpace(prepared[index].ID)
		if prepared[index].ID == "" {
			prepared[index].ID = "item-" + uuid.NewString()
		}
		if seen[prepared[index].ID] {
			return nil, errors.New("pocket item ids must be unique")
		}
		seen[prepared[index].ID] = true
	}
	coreByID := map[string]PocketCore{}
	for _, input := range prepared {
		if !isPocketCoreItemKind(input.Kind) {
			continue
		}
		value, err := normalizePocketCore([]PocketCore{{ID: input.ID, Kind: PocketCoreKind(input.Kind), Mode: input.Mode, Class: input.Class, Driver: input.Driver, Scope: input.Scope, Provider: input.Provider, Reference: input.Reference, Access: input.Access, Lifecycle: input.Lifecycle, Placement: input.Placement, Viewer: input.Viewer}})
		if err != nil {
			return nil, err
		}
		coreByID[input.ID] = value[0]
	}
	result := make([]PocketItem, 0, len(items))
	for _, input := range prepared {
		id := input.ID
		if input.Kind == "" {
			return nil, errors.New("pocket item kind is required")
		}
		switch input.Kind {
		case PocketItemNetwork, PocketItemStorage, PocketItemDisplay, PocketItemWorker, PocketItemContainer, PocketItemVirtualizer, PocketItemOrganizer:
		default:
			return nil, errors.New("pocket item kind is unsupported")
		}
		if input.Provision != nil {
			if input.Kind != PocketItemOrganizer {
				return nil, fmt.Errorf("pocket Item %q provision must belong to an Organizer Item", id)
			}
			provision := *input.Provision
			if err := provision.normalize(); err != nil {
				return nil, fmt.Errorf("pocket Item %q provision: %w", id, err)
			}
			if strings.TrimSpace(input.Source) != "" && !isPocketCommandOrganizerInput(input) {
				return nil, fmt.Errorf("pocket Item %q provision cannot be combined with another source", id)
			}
			if len(input.Configuration) > 0 {
				return nil, fmt.Errorf("pocket Item %q provision cannot be combined with configuration", id)
			}
			input.Source = shellOrganizerID
			input.Configuration = map[string]any{
				"commands": []any{map[string]any{
					"id": "install-" + id, "package": provision.Package, "run": provision.Run,
				}},
				"verify": map[string]any{"builders": provision.Verify.Builders},
			}
			input.Provision = &provision
		}
		group := PocketItemGroup(strings.ToLower(strings.TrimSpace(string(input.Group))))
		if group == "" {
			if isPocketCoreItemKind(input.Kind) {
				group = PocketItemGroupCore
			} else {
				group = PocketItemGroupEdge
			}
		}
		if (isPocketCoreItemKind(input.Kind) && group != PocketItemGroupCore) || (!isPocketCoreItemKind(input.Kind) && group != PocketItemGroupEdge) {
			return nil, fmt.Errorf("pocket item %q kind %q must be in the %s group", id, input.Kind, map[bool]string{true: "core", false: "edge"}[isPocketCoreItemKind(input.Kind)])
		}
		provider := strings.ToLower(strings.TrimSpace(input.Provider))
		component := strings.TrimSpace(input.Component)
		project := strings.TrimSpace(input.Project)
		cwd := strings.TrimSpace(input.CWD)
		approval := strings.ToLower(strings.TrimSpace(input.Approval))
		if input.Kind == PocketItemOrganizer {
			if isPocketCommandOrganizerInput(input) {
				if _, err := parsePocketCommandOrganizerConfiguration(input.Configuration); err != nil {
					return nil, fmt.Errorf("pocket organizer Item %q commands: %w", id, err)
				}
			} else if !isBuilderInstallerOrganizerInput(input) && (input.Plugin == nil || strings.TrimSpace(input.Plugin.Source) == "") {
				if component == "" && provider == "" {
					return nil, errors.New("organizer Items require a plugin, component, or provider")
				}
			}
			switch approval {
			case "", "required":
				approval = "required"
			case "automatic":
			default:
				return nil, errors.New("organizer Item approval must be required or automatic")
			}
		} else if strings.TrimSpace(input.Organizer) != "" {
			input.Organizer = strings.TrimSpace(input.Organizer)
		}
		if input.Plugin != nil {
			input.Plugin = clonePluginReference(input.Plugin)
			input.Plugin.Source = strings.TrimSpace(input.Plugin.Source)
			input.Plugin.Version = strings.TrimSpace(input.Plugin.Version)
		}
		uses, err := normalizePocketItemUses(input.Uses, coreByID)
		if err != nil {
			return nil, fmt.Errorf("pocket Item %q uses: %w", id, err)
		}
		if uses.Network != "" && len(input.Networks) > 0 {
			return nil, fmt.Errorf("pocket Item %q cannot set both uses.network and networks", id)
		}
		if len(uses.Storage) > 0 && len(input.Mounts) > 0 {
			return nil, fmt.Errorf("pocket Item %q cannot set both uses.storage and mounts", id)
		}
		if uses.Link != nil && input.Kind != PocketItemWorker {
			return nil, fmt.Errorf("pocket Item %q uses.link is supported only by Worker Items", id)
		}
		if uses.Network != "" {
			input.Networks = []string{uses.Network}
		}
		if len(uses.Storage) > 0 {
			input.Mounts = make([]PocketVolumeMount, 0, len(uses.Storage))
			for _, storage := range uses.Storage {
				input.Mounts = append(input.Mounts, PocketVolumeMount{Volume: storage.Ref, Target: storage.Mount, ReadOnly: storage.ReadOnly})
			}
		}
		desiredStatus := strings.ToLower(strings.TrimSpace(input.DesiredStatus))
		if desiredStatus == "" && input.Kind == PocketItemOrganizer {
			desiredStatus = string(StatusRunning)
		}
		result = append(result, PocketItem{
			ID: id, Group: group, Kind: input.Kind, Materialization: pocketItemMaterialization(input.Kind), Name: input.Name, Source: input.Source, Runner: input.Runner,
			Provider: provider, Reference: strings.TrimSpace(input.Reference), Component: component, Plugin: clonePluginReference(input.Plugin),
			Organizer: strings.TrimSpace(input.Organizer), Project: project, CWD: cwd, Approval: approval,
			Replicas: input.Replicas, DesiredStatus: desiredStatus, Configuration: clonePocketConfiguration(input.Configuration), Provision: clonePocketProvision(input.Provision), Uses: uses, Connects: clonePocketItemConnections(input.Connects),
			Mode: coreByID[id].Mode, Class: coreByID[id].Class, Driver: coreByID[id].Driver, Scope: coreByID[id].Scope, Access: coreByID[id].Access, Lifecycle: coreByID[id].Lifecycle, Placement: coreByID[id].Placement, Viewer: coreByID[id].Viewer,
			Image: input.Image, Build: cloneImageBuildSpec(input.Build), PullPolicy: input.PullPolicy,
			Platform: input.Platform, Command: append([]string(nil), input.Command...),
			Environment: cloneStringMap(input.Environment), Secrets: cloneSecretReferences(input.Secrets),
			Volumes: append([]VolumeSpec(nil), input.Volumes...), Mounts: append([]PocketVolumeMount(nil), input.Mounts...),
			Networks: append([]string(nil), input.Networks...), Resources: input.Resources,
			Devices: append([]DeviceSpec(nil), input.Devices...), Health: cloneContainerHealthSpec(input.Health),
			Startup: cloneStartupPolicy(input.Startup), User: input.User, WorkingDir: input.WorkingDir,
			ReadOnly: input.ReadOnly, DependsOn: cloneDependencies(input.DependsOn), Init: input.Init,
			Privileged: input.Privileged, CapAdd: append([]string(nil), input.CapAdd...),
			SecurityOpt: append([]string(nil), input.SecurityOpt...), RunArgs: append([]string(nil), input.RunArgs...),
			PreStartCommands: append([]string(nil), input.PreStartCommands...), PostStartCommands: append([]string(nil), input.PostStartCommands...),
			Extension: PocketItemExtension{Engine: cloneEnginePlacement(input.Engine), Endpoints: cloneEndpointSpecs(input.Endpoints)},
		})
	}
	organizers := map[string]bool{}
	for _, item := range result {
		if item.Kind == PocketItemOrganizer {
			organizers[item.ID] = true
		}
	}
	for _, item := range result {
		if item.Kind != PocketItemOrganizer && item.Organizer != "" && !organizers[item.Organizer] {
			return nil, fmt.Errorf("pocket Item %q references unknown organizer Item %q", item.ID, item.Organizer)
		}
	}
	itemIDs := make(map[string]bool, len(result))
	for _, item := range result {
		itemIDs[item.ID] = true
	}
	for _, item := range result {
		for _, connection := range item.Connects {
			if !itemIDs[connection.Item] {
				return nil, fmt.Errorf("pocket Item %q connects to unknown Item %q", item.ID, connection.Item)
			}
			if strings.TrimSpace(connection.Endpoint) == "" {
				return nil, fmt.Errorf("pocket Item %q connection to %q requires an endpoint", item.ID, connection.Item)
			}
		}
	}
	return result, nil
}

// validateKernelPocket keeps the runtime's provider-rich Pocket record behind
// the neutral Kernel contract. Runtime owns runner fields and native adapter
// configuration; the Kernel owns Item identity, core dependencies, and which
// Items materialize as live Loads.
func validateKernelPocket(id string, items []PocketItem) error {
	portable := kernelPocketFromItems(id, items)
	if err := portable.Validate(); err != nil {
		return fmt.Errorf("invalid Pocket intent: %w", err)
	}
	return nil
}

func kernelPocketFromItems(id string, items []PocketItem) packagekernel.Pocket {
	portable := packagekernel.Pocket{ID: id, Items: make([]packagekernel.PocketItem, 0, len(items))}
	for _, item := range items {
		portableItem := packagekernel.PocketItem{
			ID: item.ID, Group: packagekernel.PocketItemGroup(item.Group),
			Kind: packagekernel.PocketItemKind(item.Kind), DesiredStatus: strings.ToLower(strings.TrimSpace(item.DesiredStatus)),
		}
		if item.Uses.Network != "" {
			portableItem.Uses = append(portableItem.Uses, packagekernel.PocketUse{Kind: packagekernel.PocketItemNetwork, Target: item.Uses.Network})
		}
		if item.Uses.Display != "" {
			portableItem.Uses = append(portableItem.Uses, packagekernel.PocketUse{Kind: packagekernel.PocketItemDisplay, Target: item.Uses.Display})
		}
		for _, storage := range item.Uses.Storage {
			portableItem.Uses = append(portableItem.Uses, packagekernel.PocketUse{Kind: packagekernel.PocketItemStorage, Target: storage.Ref})
		}
		portable.Items = append(portable.Items, portableItem)
	}
	return portable
}

func normalizePocketCore(input []PocketCore) ([]PocketCore, error) {
	if input == nil {
		return nil, nil
	}
	result := make([]PocketCore, 0, len(input))
	seen := map[string]bool{}
	for _, value := range input {
		value.ID = strings.TrimSpace(value.ID)
		if value.ID == "" {
			return nil, errors.New("pocket core id is required")
		}
		if seen[value.ID] {
			return nil, fmt.Errorf("pocket core ids must be unique: %q", value.ID)
		}
		seen[value.ID] = true
		value.Mode = strings.ToLower(strings.TrimSpace(value.Mode))
		value.Class = strings.ToLower(strings.TrimSpace(value.Class))
		value.Driver = strings.TrimSpace(value.Driver)
		value.Scope = strings.ToLower(strings.TrimSpace(value.Scope))
		value.Provider = strings.ToLower(strings.TrimSpace(value.Provider))
		value.Reference = strings.TrimSpace(value.Reference)
		value.Access = strings.ToLower(strings.TrimSpace(value.Access))
		value.Lifecycle = strings.ToLower(strings.TrimSpace(value.Lifecycle))
		value.Placement = strings.ToLower(strings.TrimSpace(value.Placement))
		value.Viewer = strings.ToLower(strings.TrimSpace(value.Viewer))
		switch value.Kind {
		case PocketCoreNetwork:
			if value.Mode == "" {
				value.Mode = "private"
			}
			if value.Mode != "private" && value.Mode != "shared" {
				return nil, fmt.Errorf("pocket network core %q mode must be private or shared", value.ID)
			}
			if value.Scope == "" {
				value.Scope = "engine-local"
			}
			if value.Scope != "engine-local" && value.Scope != "xallet" {
				return nil, fmt.Errorf("pocket network core %q scope must be engine-local or xallet", value.ID)
			}
		case PocketCoreStorage:
			if value.Class == "" {
				value.Class = "local-durable"
			}
			if value.Class != "local-durable" && value.Class != "transferable-local" && value.Class != "engine-local" && value.Class != "external" {
				return nil, fmt.Errorf("pocket storage core %q class must be local-durable, transferable-local, engine-local, or external", value.ID)
			}
			if value.Driver == "" {
				switch value.Class {
				case "engine-local":
					value.Driver = "engine-local"
				case "external":
					value.Driver = "external"
				default:
					value.Driver = "xallet-local"
				}
			}
			if value.Scope == "" {
				switch value.Class {
				case "engine-local":
					value.Scope = "engine"
				case "external":
					value.Scope = "provider"
				default:
					value.Scope = "host"
				}
			}
			if value.Access == "" {
				value.Access = "single-writer"
			}
			if value.Driver != "xallet-local" && value.Driver != "engine-local" && value.Driver != "external" {
				return nil, fmt.Errorf("pocket storage core %q driver must be xallet-local, engine-local, or external", value.ID)
			}
			if value.Scope != "host" && value.Scope != "engine" && value.Scope != "provider" {
				return nil, fmt.Errorf("pocket storage core %q scope must be host, engine, or provider", value.ID)
			}
			if value.Class == "local-durable" && (value.Driver != "xallet-local" || value.Scope != "host") {
				return nil, fmt.Errorf("pocket storage core %q local-durable storage must use xallet-local host scope", value.ID)
			}
			if value.Class == "engine-local" && (value.Driver != "engine-local" || value.Scope != "engine") {
				return nil, fmt.Errorf("pocket storage core %q engine-local storage must use engine-local engine scope", value.ID)
			}
			if value.Class == "transferable-local" && (value.Driver != "xallet-local" || value.Scope != "host") {
				return nil, fmt.Errorf("pocket storage core %q transferable-local storage must use xallet-local host scope", value.ID)
			}
			if value.Class == "external" {
				if value.Driver != "external" || value.Scope != "provider" {
					return nil, fmt.Errorf("pocket storage core %q external storage must use external provider scope", value.ID)
				}
				if value.Provider == "" || value.Reference == "" {
					return nil, fmt.Errorf("pocket storage core %q external storage requires provider and reference", value.ID)
				}
			} else if value.Provider != "" || value.Reference != "" {
				return nil, fmt.Errorf("pocket storage core %q provider and reference are only valid for external storage", value.ID)
			}
			if value.Access != "single-writer" && value.Access != "shared" && value.Access != "read-only-many" {
				return nil, fmt.Errorf("pocket storage core %q access must be single-writer, shared, or read-only-many", value.ID)
			}
			if value.Lifecycle == "" {
				value.Lifecycle = "retain"
			}
			if value.Lifecycle != "retain" && value.Lifecycle != "application" {
				return nil, fmt.Errorf("pocket storage core %q lifecycle must be retain or application", value.ID)
			}
			if value.Class == "external" && value.Lifecycle != "retain" {
				return nil, fmt.Errorf("pocket storage core %q external storage must use retain lifecycle", value.ID)
			}
		case PocketCoreDisplay:
			if value.Placement == "" {
				return nil, fmt.Errorf("pocket display core %q placement is required", value.ID)
			}
			switch value.Placement {
			case "host-native", "host-x11", "oci-x11", "oci-wayland", "virtualizer":
			default:
				return nil, fmt.Errorf("pocket display core %q placement is unsupported", value.ID)
			}
			if value.Viewer == "" {
				value.Viewer = "authenticated"
			}
			if value.Viewer != "authenticated" && value.Viewer != "none" {
				return nil, fmt.Errorf("pocket display core %q viewer must be authenticated or none", value.ID)
			}
		default:
			return nil, fmt.Errorf("pocket core %q kind must be network, storage, or display", value.ID)
		}
		result = append(result, value)
	}
	return result, nil
}

func normalizePocketItemUses(input PocketItemUses, core map[string]PocketCore) (PocketItemUses, error) {
	input.Network = strings.TrimSpace(input.Network)
	input.Display = strings.TrimSpace(input.Display)
	if input.Network != "" {
		value, found := core[input.Network]
		if !found || value.Kind != PocketCoreNetwork {
			return PocketItemUses{}, fmt.Errorf("network %q is not a declared network core", input.Network)
		}
	}
	if input.Display != "" {
		value, found := core[input.Display]
		if !found || value.Kind != PocketCoreDisplay {
			return PocketItemUses{}, fmt.Errorf("display %q is not a declared display core", input.Display)
		}
	}
	for index := range input.Storage {
		storage := &input.Storage[index]
		storage.Ref = strings.TrimSpace(storage.Ref)
		storage.Mount = strings.TrimSpace(storage.Mount)
		value, found := core[storage.Ref]
		if !found || value.Kind != PocketCoreStorage {
			return PocketItemUses{}, fmt.Errorf("storage %q is not a declared storage core", storage.Ref)
		}
		if storage.Mount == "" {
			return PocketItemUses{}, fmt.Errorf("storage %q mount is required", storage.Ref)
		}
	}
	if input.Link != nil {
		link := *input.Link
		link.PackageID = strings.TrimSpace(link.PackageID)
		if link.PackageID == "" {
			return PocketItemUses{}, errors.New("Link packageId is required")
		}
		link.Capabilities = uniqueSortedStrings(link.Capabilities)
		if len(link.Capabilities) == 0 {
			return PocketItemUses{}, errors.New("Link capabilities are required")
		}
		input.Link = &link
	}
	seenBuilders := map[string]bool{}
	for index := range input.Builders {
		requirement, err := normalizePocketBuilderRequirement(input.Builders[index])
		if err != nil {
			return PocketItemUses{}, err
		}
		key := requirement.Capability + requirement.Version
		if seenBuilders[key] {
			return PocketItemUses{}, fmt.Errorf("duplicate builder requirement %q", key)
		}
		seenBuilders[key] = true
		input.Builders[index] = requirement
	}
	input.Builders = append([]PocketBuilderRequirement(nil), input.Builders...)
	input.Storage = append([]PocketStorageAttachment(nil), input.Storage...)
	return input, nil
}

func pocketItemMaterialization(kind PocketItemKind) PocketItemMaterialization {
	if isPocketCoreItemKind(kind) || kind == PocketItemOrganizer {
		return PocketItemMaterializesState
	}
	return PocketItemMaterializesLoad
}

func isPocketCoreItemKind(kind PocketItemKind) bool {
	return kind == PocketItemNetwork || kind == PocketItemStorage || kind == PocketItemDisplay
}

func pocketCoreItems(items []PocketItem) []PocketCore {
	values := []PocketCore{}
	for _, item := range items {
		if isPocketCoreItemKind(item.Kind) {
			values = append(values, PocketCore{ID: item.ID, Kind: PocketCoreKind(item.Kind), Mode: item.Mode, Class: item.Class, Driver: item.Driver, Scope: item.Scope, Provider: item.Provider, Reference: item.Reference, Access: item.Access, Lifecycle: item.Lifecycle, Placement: item.Placement, Viewer: item.Viewer})
		}
	}
	return values
}

func normalizePocketComposition(input *PocketComposition) (*PocketComposition, error) {
	if input == nil {
		return nil, nil
	}
	composition := clonePocketComposition(input)
	composition.Mode = strings.ToLower(strings.TrimSpace(composition.Mode))
	switch composition.Mode {
	case "", "strict", "loose":
	default:
		return nil, errors.New("pocket composition mode must be strict or loose")
	}
	composition.Domain = strings.ToLower(strings.TrimSpace(composition.Domain))
	composition.Rollout.Strategy = strings.ToLower(strings.TrimSpace(composition.Rollout.Strategy))
	if composition.Rollout.Strategy != "" && composition.Rollout.Strategy != DefaultPocketRolloutStrategy {
		return nil, fmt.Errorf("pocket composition rollout strategy must be %s", DefaultPocketRolloutStrategy)
	}
	if composition.Rollout.ProgressDeadlineSeconds < 0 || composition.Rollout.ProgressDeadlineSeconds > MaxPocketRolloutDeadlineSeconds {
		return nil, fmt.Errorf("pocket composition rollout progressDeadlineSeconds must be between 0 and %d", MaxPocketRolloutDeadlineSeconds)
	}
	if value := composition.Rollout.MaxSurge; value != nil && (*value < 0 || *value > MaxPocketRolloutReplicas) {
		return nil, fmt.Errorf("pocket composition rollout maxSurge must be between 0 and %d", MaxPocketRolloutReplicas)
	}
	if value := composition.Rollout.MaxUnavailable; value != nil && (*value < 0 || *value > MaxPocketRolloutReplicas) {
		return nil, fmt.Errorf("pocket composition rollout maxUnavailable must be between 0 and %d", MaxPocketRolloutReplicas)
	}
	composition.Placement.Strategy = strings.ToLower(strings.TrimSpace(composition.Placement.Strategy))
	switch composition.Placement.Strategy {
	case "", "prefer-local", "distributed":
	default:
		return nil, errors.New("pocket composition placement strategy must be prefer-local or distributed")
	}
	for networkID, network := range composition.Networks {
		networkID = strings.TrimSpace(networkID)
		if networkID == "" {
			return nil, errors.New("pocket composition network id is required")
		}
		if network.Scope != "" && network.Scope != "engine-local" && network.Scope != "xallet" {
			return nil, fmt.Errorf("pocket composition network %s scope must be engine-local or xallet", networkID)
		}
	}
	return composition, nil
}

// Distributed container Items use one independently placed Load per replica.
// Until the XNI proxy allocates and advertises per-replica listener ports,
// published entity endpoints and cross-Item startup dependencies have no safe
// distributed meaning. Rejecting them is preferable to silently collapsing
// work back onto one Computer or exposing an ambiguous port.
func validateDistributedPocketItems(composition *PocketComposition, items []PocketItem) error {
	if !pocketCompositionDistributed(composition) {
		return nil
	}
	for _, item := range items {
		if item.Kind != PocketItemContainer {
			continue
		}
		if item.Replicas > 1 {
			return fmt.Errorf("distributed container Item %q replicas require the XNI replica gateway", item.ID)
		}
		if item.Build != nil {
			return fmt.Errorf("distributed container Item %q build requires a portable build-context transfer", item.ID)
		}
		if len(item.DependsOn) > 0 {
			return fmt.Errorf("distributed container Item %q dependsOn requires cross-Computer readiness routing", item.ID)
		}
	}
	return nil
}

func (s *Store) materializePocketItemsLocked(pocket *PocketRecord, inert bool) error {
	if pocket.Composition != nil && !pocketCompositionDistributed(pocket.Composition) {
		// Composition Items are materialized together by the managed OCI
		// controller, preserving their dependency, network, and volume topology.
		return nil
	}
	loadIntents, err := kernelPocketFromItems(pocket.PocketID, pocket.Items).MaterializedLoadIntents()
	if err != nil {
		return fmt.Errorf("derive Pocket Loads: %w", err)
	}
	loadableItems := make(map[string]bool, len(loadIntents))
	for _, intent := range loadIntents {
		loadableItems[intent.ItemID] = true
	}
	activeLoadIDs := make([]string, 0, len(pocket.Items))
	for index := range pocket.Items {
		item := &pocket.Items[index]
		if !loadableItems[item.ID] {
			item.LoadIDs = nil
			continue
		}
		replicas := effectivePocketItemReplicas(*item)
		if len(item.LoadIDs) > replicas {
			for _, loadID := range item.LoadIDs[replicas:] {
				s.retireLoadLocked(loadID, "pocket item replica removed; load is being stopped")
			}
			item.LoadIDs = append([]string(nil), item.LoadIDs[:replicas]...)
		}
		for replica := len(item.LoadIDs) + 1; replica <= replicas; replica++ {
			loadID := pocketItemLoadID(pocket.PocketID, *item, replica)
			manifest := s.manifestForPocketItem(pocket.PocketID, *item, loadID)
			state := newLoadState(s.host, manifest, time.Now().UTC())
			if inert {
				state.DesiredStatus = StatusStopped
				state.Message = "awaiting signed placement command"
			} else {
				state.DesiredStatus = itemDesiredStatus(*item)
				state.Message = "materialized from pocket item"
			}
			s.manifests[loadID] = manifest
			s.states[loadID] = state
			item.LoadIDs = append(item.LoadIDs, loadID)
		}
		activeLoadIDs = append(activeLoadIDs, item.LoadIDs...)
	}
	pocket.LoadIDs = uniquePocketStrings(activeLoadIDs)
	return nil
}

func effectivePocketItemReplicas(item PocketItem) int {
	if item.Replicas <= 0 {
		return 1
	}
	return item.Replicas
}

// pocketItemLoadID is stable for an unchanged Item and changes when its
// declared source/configuration changes. That gives reconciliation a durable
// identity for unchanged replicas while making replacement explicit.
func pocketItemLoadID(pocketID string, item PocketItem, replica int) string {
	copy := item
	copy.LoadIDs = nil
	copy.Runtime = nil
	payload, _ := json.Marshal(copy)
	seed := fmt.Sprintf("xallet:pocket-load/v1/%s/%s/%d/%s", pocketID, item.ID, replica, payload)
	return uuid.NewSHA1(uuid.NameSpaceURL, []byte(seed)).String()
}

func pocketItemOwnsLoadID(pocketID string, item PocketItem, loadID string) bool {
	for replica := 1; replica <= effectivePocketItemReplicas(item); replica++ {
		if pocketItemLoadID(pocketID, item, replica) == loadID {
			return true
		}
	}
	return false
}

func uniquePocketStrings(values []string) []string {
	seen := make(map[string]bool, len(values))
	result := make([]string, 0, len(values))
	for _, value := range values {
		if value == "" || seen[value] {
			continue
		}
		seen[value] = true
		result = append(result, value)
	}
	return result
}

func (s *Store) manifestForPocketItem(pocketID string, item PocketItem, loadID string) Manifest {
	source := strings.TrimSpace(item.Source)
	if source == "" {
		source = strings.TrimSpace(item.Name)
	}
	manifest, found := s.catalog.GetByServiceID(source)
	if !found {
		manifest = Manifest{ServiceID: source}
	}
	manifest.ID = loadID
	manifest.ItemID = item.ID
	if item.Kind == PocketItemWorker && manifest.WorkerID == "" {
		manifest.WorkerID = workerIdentityForPocket(pocketID, item.ID)
	}
	if manifest.ServiceID == "" {
		manifest.ServiceID = item.ID
	}
	if item.Name != "" {
		manifest.Name = item.Name
	}
	if manifest.Name == "" {
		manifest.Name = item.ID
	}
	if manifest.Category == "" {
		manifest.Category = string(item.Kind)
	}
	if manifest.Hosts == nil {
		manifest.Hosts = map[HostKind]HostTarget{}
	}
	if item.Organizer != "" {
		manifest.Hosts[s.host] = HostTarget{Enabled: true, Driver: &Driver{Kind: DriverRemoteControl, Reason: "managed by organizer Item " + item.Organizer}}
	} else if item.Kind == PocketItemContainer {
		// A distributed composition is portable intent. Its direct container
		// fields are authoritative over an optional registry service with the
		// same source ID, so every selected Computer receives the same OCI
		// contract rather than a machine-local registry default.
		manifest.Hosts[s.host] = HostTarget{Enabled: true, Driver: driverForPocketItem(item)}
	} else if _, ok := manifest.Hosts[s.host]; !ok {
		manifest.Hosts[s.host] = HostTarget{Enabled: true, Driver: driverForPocketItem(item)}
	}
	return manifest
}

func workerIdentityForPocket(pocketID, itemID string) string {
	return "worker:process/" + runtimeIdentifierSegment(pocketID) + "/" + runtimeIdentifierSegment(itemID)
}

func itemDesiredStatus(item PocketItem) LoadStatus {
	switch LoadStatus(strings.ToLower(strings.TrimSpace(item.DesiredStatus))) {
	case StatusRunning:
		return StatusRunning
	default:
		return StatusStopped
	}
}

func driverForPocketItem(item PocketItem) *Driver {
	configuration := item.Configuration
	stringValue := func(key string) string {
		if value, ok := configuration[key].(string); ok {
			return strings.TrimSpace(value)
		}
		return ""
	}
	stringSliceValue := func(key string) []string {
		value, ok := configuration[key].([]any)
		if !ok {
			if strings, ok := configuration[key].([]string); ok {
				return append([]string(nil), strings...)
			}
			return nil
		}
		result := make([]string, 0, len(value))
		for _, entry := range value {
			if text, ok := entry.(string); ok && strings.TrimSpace(text) != "" {
				result = append(result, text)
			}
		}
		return result
	}
	base := &Driver{}
	if item.Uses.Link != nil {
		return &Driver{Kind: DriverLinkContext, Commands: append([]string(nil), item.Uses.Link.Capabilities...), TargetPackage: item.Uses.Link.PackageID}
	}
	switch item.Kind {
	case PocketItemContainer:
		base.Kind = DriverOCI
		base.Image = item.Image
		if base.Image == "" {
			base.Image = stringValue("image")
		}
		base.Build = cloneImageBuildSpec(item.Build)
		base.PullPolicy = item.PullPolicy
		base.Platform = item.Platform
		base.Args = append([]string(nil), item.Command...)
		base.Environment = cloneStringMap(item.Environment)
		base.Secrets = cloneSecretReferences(item.Secrets)
		base.Volumes = append([]VolumeSpec(nil), item.Volumes...)
		base.Networks = append([]string(nil), item.Networks...)
		base.Resources = item.Resources
		base.Devices = append([]DeviceSpec(nil), item.Devices...)
		base.ContainerHealth = cloneContainerHealthSpec(item.Health)
		base.User = item.User
		base.WorkingDir = item.WorkingDir
		base.ReadOnly = item.ReadOnly
		base.RunArgs = append([]string(nil), item.RunArgs...)
		// Pocket Item replication already creates one Load per ordinal. Giving
		// each generated OCI application the Item's replica count would multiply
		// replicas on every selected Computer.
		base.Replicas = 1
		base.Engine = cloneEnginePlacement(item.Extension.Engine)
		base.Endpoints = cloneEndpointSpecs(item.Extension.Endpoints)
	case PocketItemVirtualizer:
		provider := strings.TrimSpace(item.Provider)
		if provider == "" {
			provider = stringValue("provider")
		}
		if provider == "" {
			provider = strings.TrimSpace(item.Runner)
		}
		provider = strings.ToLower(provider)
		configuredDriver := strings.TrimSpace(item.Driver)
		if configuredDriver == "" {
			configuredDriver = stringValue("driver")
		}
		if item.Plugin != nil || configuredDriver == string(DriverDeployCommand) {
			base.Kind = DriverDeployCommand
			base.Provider = provider
			base.Component = item.Component
			if item.Plugin != nil && strings.TrimSpace(item.Plugin.Source) != "" {
				base.Component = strings.TrimSpace(item.Plugin.Source)
				base.PluginVersion = strings.TrimSpace(item.Plugin.Version)
			}
			if base.Component == "" {
				base.Component = stringValue("component")
			}
			base.Project = stringValue("project")
			base.Command = stringValue("command")
			base.Args = stringSliceValue("args")
			base.RemoveCommand = stringValue("removeCommand")
			base.RemoveArgs = stringSliceValue("removeArgs")
			base.CWD = stringValue("cwd")
			if base.CWD == "" {
				base.CWD = "."
			}
			break
		}
		base.Kind = DriverVirtualMachine
		switch strings.ToLower(strings.TrimSpace(item.Runner)) {
		case string(HypervisorQEMU):
			base.Hypervisor = HypervisorQEMU
		case string(HypervisorLima):
			base.Hypervisor = HypervisorLima
		case string(HypervisorUTM):
			base.Hypervisor = HypervisorUTM
		default:
			base.Hypervisor = HypervisorVirtualization
		}
	case PocketItemWorker:
		base.Kind = DriverProcess
		base.Command = stringValue("command")
		base.Args = stringSliceValue("args")
		if base.Command == "" && len(item.Command) > 0 {
			base.Command = item.Command[0]
			base.Args = append([]string(nil), item.Command[1:]...)
		}
		base.CWD = item.CWD
		base.Environment = cloneStringMap(item.Environment)
		base.Provider = item.Provider
		base.Component = item.Component
		if item.Plugin != nil {
			base.Package = strings.TrimSpace(item.Plugin.Source)
			base.PluginVersion = strings.TrimSpace(item.Plugin.Version)
		}
	default:
		base.Kind = DriverScriptedLoad
	}
	return base
}

func (s *Store) GetPocketView(pocketID string) (PocketView, bool) {
	for _, view := range s.ListPocketViews("") {
		if view.PocketID == pocketID {
			return view, true
		}
	}
	return PocketView{}, false
}

func (s *Store) loadPocketContext(loadID string) (string, PocketItem, bool) {
	if pocketID, item, found := s.loadPocketItemContext(loadID); found {
		return pocketID, item, true
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	for pocketID, record := range s.pockets {
		if !containsPocketString(record.LoadIDs, loadID) {
			continue
		}
		return pocketID, PocketItem{ID: loadID, Kind: PocketItemWorker, LoadIDs: []string{loadID}}, true
	}
	return "", PocketItem{}, false
}

// loadPocketItemContext returns only an explicit Pocket Item association. It
// deliberately excludes the implicit singleton Pocket created for a legacy
// standalone Load, which has no portable Item intent to replicate.
func (s *Store) loadPocketItemContext(loadID string) (string, PocketItem, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	for pocketID, record := range s.pockets {
		for _, item := range record.Items {
			if containsPocketString(item.LoadIDs, loadID) {
				return pocketID, item, true
			}
		}
	}
	return "", PocketItem{}, false
}
