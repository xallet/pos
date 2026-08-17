package runtime

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"
)

type PocketItemKind string

const (
	PocketItemLayer       PocketItemKind = "layer"
	PocketItemContainer   PocketItemKind = "container"
	PocketItemVirtualizer PocketItemKind = "virtualizer"
	PocketItemOrganizer   PocketItemKind = "organizer"
)

type PocketItemMaterialization string

const (
	PocketItemMaterializesLoad  PocketItemMaterialization = "load"
	PocketItemMaterializesState PocketItemMaterialization = "state"
)

type PocketPackageStatus string

const (
	PocketPackageUnknown          PocketPackageStatus = "unknown"
	PocketPackageInstalled        PocketPackageStatus = "installed"
	PocketPackageApprovalRequired PocketPackageStatus = "approval-required"
	PocketPackageFailed           PocketPackageStatus = "failed"
)

// PocketSetup contains host preparation intent. Managers install and observe
// packages; Items remain only directly schedulable runtimes.
type PocketSetup struct {
	Managers      []PocketManager               `json:"managers,omitempty"`
	ManagerStates map[string]PocketManagerState `json:"managerStates,omitempty"`
}

// PocketComposition contains Pocket-level container topology. It is not a
// separate application resource: container Items in the enclosing Pocket are
// compiled through the managed OCI controller as one composition.
type PocketComposition struct {
	Mode      string                      `json:"mode,omitempty"`
	Domain    string                      `json:"domain,omitempty"`
	Placement PocketPlacement             `json:"placement,omitempty"`
	Networks  map[string]NetworkSpec      `json:"networks,omitempty"`
	Volumes   map[string]PocketVolumeSpec `json:"volumes,omitempty"`
}

// PocketCore is a named foundation provided by a Pocket to its Items. Core
// entries describe desired environment capabilities; they are not Items and
// do not themselves become Loads. Providers may materialize supporting Loads
// (for example an OCI display surface) while satisfying a Core entry.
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
	Access    string         `json:"access,omitempty"`
	Lifecycle string         `json:"lifecycle,omitempty"`
	Placement string         `json:"placement,omitempty"`
	Viewer    string         `json:"viewer,omitempty"`
}

// PocketItemUses names the Core capabilities an Item consumes. The runtime
// lowers network and storage uses to the OCI planner's existing network and
// logical-volume contracts; display remains a typed attachment intent.
type PocketItemUses struct {
	Network string                    `json:"network,omitempty"`
	Storage []PocketStorageAttachment `json:"storage,omitempty"`
	Display string                    `json:"display,omitempty"`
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

type PocketManager struct {
	ID       string          `json:"id"`
	Packages []PocketPackage `json:"packages,omitempty"`
}

type PocketManagerStateStatus string

const (
	PocketManagerStateUnknown          PocketManagerStateStatus = "unknown"
	PocketManagerStateReady            PocketManagerStateStatus = "ready"
	PocketManagerStateApprovalRequired PocketManagerStateStatus = "approval-required"
	PocketManagerStateFailed           PocketManagerStateStatus = "failed"
)

// PocketManagerState is the manager's observation of host preparation. It is
// state, not a Load: the manager checks package readiness and reports whether
// the setup is usable for the Pocket's runtime Items.
type PocketManagerState struct {
	Status         PocketManagerStateStatus `json:"status"`
	Message        string                   `json:"message,omitempty"`
	PackageCount   int                      `json:"packageCount,omitempty"`
	InstalledCount int                      `json:"installedCount,omitempty"`
	PendingCount   int                      `json:"pendingCount,omitempty"`
	FailedCount    int                      `json:"failedCount,omitempty"`
	ObservedAt     time.Time                `json:"observedAt,omitempty"`
}

// PocketPackageInstall is an explicit host command recipe. It is used by the
// shell manager to bootstrap a package manager or other prerequisite that has
// no native package-manager install operation yet.
type PocketPackageInstall struct {
	Command string   `json:"command"`
	Args    []string `json:"args,omitempty"`
}

type PocketPackage struct {
	ID         string                `json:"id"`
	Name       string                `json:"name"`
	Binary     string                `json:"binary,omitempty"`
	Install    *PocketPackageInstall `json:"install,omitempty"`
	Approval   string                `json:"approval,omitempty"`
	Status     PocketPackageStatus   `json:"status,omitempty"`
	Message    string                `json:"message,omitempty"`
	ObservedAt time.Time             `json:"observedAt,omitempty"`
}

// UnmarshalJSON accepts the concise YAML/JSON form ("ffmpeg") as well as
// the expanded package object used when selecting a binary or approval mode.
func (p *PocketPackage) UnmarshalJSON(data []byte) error {
	var name string
	if err := json.Unmarshal(data, &name); err == nil {
		p.ID = name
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

// PocketOrganizerState is the durable observation of a Pocket organizer. It
// is not a Load because an organizer is a control-plane integration, not a
// layer, container, or virtualizer it creates.
type PocketOrganizerState struct {
	Status         LoadStatus                    `json:"status,omitempty"`
	Message        string                        `json:"message,omitempty"`
	NativeID       string                        `json:"nativeId,omitempty"`
	Endpoint       string                        `json:"endpoint,omitempty"`
	Fingerprint    string                        `json:"fingerprint,omitempty"`
	ApprovalID     string                        `json:"approvalId,omitempty"`
	ApprovalAction string                        `json:"approvalAction,omitempty"`
	ApprovalStatus PocketOrganizerApprovalStatus `json:"approvalStatus,omitempty"`
	Observation    PocketOrganizerObservation    `json:"observation,omitempty"`
	ObservedAt     time.Time                     `json:"observedAt,omitempty"`
	UpdatedAt      time.Time                     `json:"updatedAt,omitempty"`
}

type PocketItem struct {
	ID              string                    `json:"id"`
	Kind            PocketItemKind            `json:"kind"`
	Materialization PocketItemMaterialization `json:"materialization,omitempty"`
	Name            string                    `json:"name,omitempty"`
	Source          string                    `json:"source,omitempty"`
	Runner          string                    `json:"runner,omitempty"`
	Provider        string                    `json:"provider,omitempty"`
	Component       string                    `json:"component,omitempty"`
	Plugin          *PluginReference          `json:"plugin,omitempty"`
	Organizer       string                    `json:"organizer,omitempty"`
	Project         string                    `json:"project,omitempty"`
	CWD             string                    `json:"cwd,omitempty"`
	Approval        string                    `json:"approval,omitempty"`
	OrganizerState  *PocketOrganizerState     `json:"organizerState,omitempty"`
	DesiredStatus   string                    `json:"desiredStatus,omitempty"`
	LoadIDs         []string                  `json:"loadIds,omitempty"`
	Configuration   map[string]any            `json:"configuration,omitempty"`
	Uses            PocketItemUses            `json:"uses,omitempty"`
	Connects        []PocketItemConnection    `json:"connects,omitempty"`

	// Container Item fields. They are populated when a Pocket Item represents
	// a container composition member; layers and virtualizers use the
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
	Kind          PocketItemKind         `json:"kind"`
	Name          string                 `json:"name,omitempty"`
	Source        string                 `json:"source,omitempty"`
	Runner        string                 `json:"runner,omitempty"`
	Provider      string                 `json:"provider,omitempty"`
	Component     string                 `json:"component,omitempty"`
	Plugin        *PluginReference       `json:"plugin,omitempty"`
	Organizer     string                 `json:"organizer,omitempty"`
	Project       string                 `json:"project,omitempty"`
	CWD           string                 `json:"cwd,omitempty"`
	Approval      string                 `json:"approval,omitempty"`
	Replicas      int                    `json:"replicas,omitempty"`
	DesiredStatus string                 `json:"desiredStatus,omitempty"`
	Configuration map[string]any         `json:"configuration,omitempty"`
	Uses          PocketItemUses         `json:"uses,omitempty"`
	Connects      []PocketItemConnection `json:"connects,omitempty"`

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
	Setup         *PocketSetup       `json:"setup,omitempty"`
	Composition   *PocketComposition `json:"composition,omitempty"`
	Core          []PocketCore       `json:"core,omitempty"`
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
	LoadID         string          `json:"loadId"`
	ID             string          `json:"id,omitempty"`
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
	PocketID      string             `json:"pocketId"`
	ApplicationID string             `json:"applicationId,omitempty"`
	Name          string             `json:"name,omitempty"`
	Setup         PocketSetup        `json:"setup,omitempty"`
	Composition   *PocketComposition `json:"composition,omitempty"`
	Core          []PocketCore       `json:"core,omitempty"`
	Items         []PocketItem       `json:"items,omitempty"`
	LoadIDs       []string           `json:"loadIds"`
}

// Pocket is the canonical user-defined execution intent. It may contain
// declared Items and the live Loads materialized from those Items.
type Pocket struct {
	PocketID      string             `json:"pocketId"`
	ApplicationID string             `json:"applicationId,omitempty"`
	Name          string             `json:"name,omitempty"`
	Setup         PocketSetup        `json:"setup,omitempty"`
	Composition   *PocketComposition `json:"composition,omitempty"`
	Core          []PocketCore       `json:"core,omitempty"`
	Items         []PocketItem       `json:"items"`
	Loads         []Load             `json:"loads"`
}

type PocketView struct {
	PocketID      string             `json:"pocketId"`
	ApplicationID string             `json:"applicationId,omitempty"`
	Name          string             `json:"name,omitempty"`
	Setup         PocketSetup        `json:"setup,omitempty"`
	Composition   *PocketComposition `json:"composition,omitempty"`
	Core          []PocketCore       `json:"core,omitempty"`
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
		Setup:         clonePocketSetup(record.Setup),
		Composition:   clonePocketComposition(record.Composition),
		Core:          clonePocketCore(record.Core),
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
		view := PocketView{PocketID: record.PocketID, ApplicationID: record.ApplicationID, Name: record.Name, Setup: clonePocketSetup(record.Setup), Composition: clonePocketComposition(record.Composition), Core: clonePocketCore(record.Core), Items: clonePocketItems(record.Items), Loads: []Load{}}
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
		cloned[index].Connects = clonePocketItemConnections(item.Connects)
		if item.OrganizerState != nil {
			state := clonePocketOrganizerState(*item.OrganizerState)
			cloned[index].OrganizerState = &state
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

func clonePocketCore(core []PocketCore) []PocketCore {
	return append([]PocketCore(nil), core...)
}

func clonePocketItemUses(uses PocketItemUses) PocketItemUses {
	uses.Storage = append([]PocketStorageAttachment(nil), uses.Storage...)
	return uses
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

func clonePocketSetup(setup PocketSetup) PocketSetup {
	clonedSetup := PocketSetup{Managers: []PocketManager{}, ManagerStates: map[string]PocketManagerState{}}
	if setup.ManagerStates != nil {
		for id, state := range setup.ManagerStates {
			clonedSetup.ManagerStates[id] = state
		}
	}
	if setup.Managers == nil {
		return clonedSetup
	}
	cloned := clonedSetup
	cloned.Managers = make([]PocketManager, len(setup.Managers))
	for index, manager := range setup.Managers {
		cloned.Managers[index] = manager
		cloned.Managers[index].Packages = make([]PocketPackage, len(manager.Packages))
		for packageIndex, pkg := range manager.Packages {
			cloned.Managers[index].Packages[packageIndex] = pkg
			if pkg.Install != nil {
				install := *pkg.Install
				install.Args = append([]string(nil), pkg.Install.Args...)
				cloned.Managers[index].Packages[packageIndex].Install = &install
			}
		}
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
	state.Observation.NativeIDs = append([]string(nil), state.Observation.NativeIDs...)
	return state
}

func loadObservationFromState(pocketID string, item PocketItem, state State) LoadObservation {
	return LoadObservation{
		LoadID:         state.LoadID,
		PocketID:       pocketID,
		ItemID:         item.ID,
		Kind:           item.Kind,
		ServiceID:      state.ServiceID,
		NodeID:         string(state.Host),
		DesiredStatus:  state.DesiredStatus,
		Status:         state.Status,
		Message:        state.Message,
		Health:         state.Health,
		InstanceCount:  loadInstanceCount(state),
		Process:        state.Process,
		VirtualMachine: state.VirtualMachine,
		ObservedAt:     state.UpdatedAt,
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
	kind := PocketItemLayer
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
			kind = PocketItemLayer
		}
		break
	}
	return PocketItem{ID: manifest.ServiceID, Kind: kind, Materialization: PocketItemMaterializesLoad, Name: manifest.Name, Source: manifest.ServiceID, LoadIDs: []string{loadID}, DesiredStatus: string(StatusStopped)}
}

func normalizePocketItems(items []PocketItemInput, core []PocketCore) ([]PocketItem, error) {
	coreByID := make(map[string]PocketCore, len(core))
	for _, value := range core {
		coreByID[value.ID] = value
	}
	result := make([]PocketItem, 0, len(items))
	seen := map[string]bool{}
	for _, input := range items {
		id := strings.TrimSpace(input.ID)
		if id == "" {
			id = "item-" + uuid.NewString()
		}
		if seen[id] {
			return nil, errors.New("pocket item ids must be unique")
		}
		seen[id] = true
		if input.Kind == "" {
			return nil, errors.New("pocket item kind is required")
		}
		switch input.Kind {
		case PocketItemLayer, PocketItemContainer, PocketItemVirtualizer, PocketItemOrganizer:
		default:
			return nil, errors.New("pocket items must be layers, containers, virtualizers, or organizers")
		}
		provider := strings.ToLower(strings.TrimSpace(input.Provider))
		component := strings.TrimSpace(input.Component)
		project := strings.TrimSpace(input.Project)
		cwd := strings.TrimSpace(input.CWD)
		approval := strings.ToLower(strings.TrimSpace(input.Approval))
		if input.Kind == PocketItemOrganizer {
			if input.Plugin == nil || strings.TrimSpace(input.Plugin.Source) == "" {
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
			ID: id, Kind: input.Kind, Materialization: pocketItemMaterialization(input.Kind), Name: input.Name, Source: input.Source, Runner: input.Runner,
			Provider: provider, Component: component, Plugin: clonePluginReference(input.Plugin),
			Organizer: strings.TrimSpace(input.Organizer), Project: project, CWD: cwd, Approval: approval,
			Replicas: input.Replicas, DesiredStatus: desiredStatus, Configuration: clonePocketConfiguration(input.Configuration), Uses: uses, Connects: clonePocketItemConnections(input.Connects),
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
		case PocketCoreStorage:
			if value.Class == "" {
				value.Class = "local-durable"
			}
			if value.Class != "local-durable" && value.Class != "engine-local" {
				return nil, fmt.Errorf("pocket storage core %q class must be local-durable or engine-local", value.ID)
			}
			if value.Lifecycle == "" {
				value.Lifecycle = "retain"
			}
			if value.Lifecycle != "retain" && value.Lifecycle != "application" {
				return nil, fmt.Errorf("pocket storage core %q lifecycle must be retain or application", value.ID)
			}
		case PocketCoreDisplay:
			if value.Placement == "" {
				return nil, fmt.Errorf("pocket display core %q placement is required", value.ID)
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
	input.Storage = append([]PocketStorageAttachment(nil), input.Storage...)
	return input, nil
}

func pocketItemMaterialization(kind PocketItemKind) PocketItemMaterialization {
	if kind == PocketItemOrganizer {
		return PocketItemMaterializesState
	}
	return PocketItemMaterializesLoad
}

func normalizePocketSetup(input *PocketSetup) (PocketSetup, error) {
	if input == nil {
		return PocketSetup{ManagerStates: map[string]PocketManagerState{}}, nil
	}
	setup := clonePocketSetup(*input)
	setup.ManagerStates = map[string]PocketManagerState{}
	seenManagers := map[string]bool{}
	for managerIndex := range setup.Managers {
		manager := &setup.Managers[managerIndex]
		manager.ID = strings.ToLower(strings.TrimSpace(manager.ID))
		if manager.ID == "" {
			return PocketSetup{}, errors.New("pocket setup manager id is required")
		}
		if seenManagers[manager.ID] {
			return PocketSetup{}, errors.New("pocket setup manager ids must be unique")
		}
		seenManagers[manager.ID] = true
		seenPackages := map[string]bool{}
		for packageIndex := range manager.Packages {
			pkg := &manager.Packages[packageIndex]
			pkg.Name = strings.TrimSpace(pkg.Name)
			pkg.ID = strings.TrimSpace(pkg.ID)
			if pkg.Name == "" {
				pkg.Name = pkg.ID
			}
			if pkg.ID == "" {
				pkg.ID = pkg.Name
			}
			if pkg.Name == "" {
				return PocketSetup{}, errors.New("pocket setup package name is required")
			}
			if seenPackages[pkg.ID] {
				return PocketSetup{}, errors.New("pocket setup package ids must be unique within a manager")
			}
			seenPackages[pkg.ID] = true
			pkg.Binary = strings.TrimSpace(pkg.Binary)
			if pkg.Binary == "" {
				pkg.Binary = pkg.Name
			}
			if pkg.Install != nil {
				pkg.Install.Command = strings.TrimSpace(pkg.Install.Command)
				if pkg.Install.Command == "" {
					return PocketSetup{}, errors.New("pocket setup package install command is required")
				}
				for argIndex := range pkg.Install.Args {
					pkg.Install.Args[argIndex] = strings.TrimSpace(pkg.Install.Args[argIndex])
				}
			}
			if manager.ID == "shell" && pkg.Install == nil {
				return PocketSetup{}, errors.New("shell manager packages require an install command")
			}
			pkg.Approval = strings.ToLower(strings.TrimSpace(pkg.Approval))
			switch pkg.Approval {
			case "", "required":
				pkg.Approval = "required"
			case "approved":
			default:
				return PocketSetup{}, errors.New("pocket setup package approval must be required or approved")
			}
			pkg.Status = PocketPackageUnknown
			pkg.Message = ""
			pkg.ObservedAt = time.Time{}
		}
	}
	return setup, nil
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
	composition.Placement.Strategy = strings.ToLower(strings.TrimSpace(composition.Placement.Strategy))
	switch composition.Placement.Strategy {
	case "", "prefer-local":
	default:
		return nil, errors.New("pocket composition placement strategy must be prefer-local")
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

func preservePocketSetupState(previous, next PocketSetup) PocketSetup {
	states := map[string]PocketPackage{}
	for _, manager := range previous.Managers {
		for _, pkg := range manager.Packages {
			states[manager.ID+"/"+pkg.ID] = pkg
		}
	}
	for managerIndex := range next.Managers {
		manager := &next.Managers[managerIndex]
		if state, ok := previous.ManagerStates[manager.ID]; ok {
			next.ManagerStates[manager.ID] = state
		}
		for packageIndex := range manager.Packages {
			pkg := &manager.Packages[packageIndex]
			if previousPackage, ok := states[manager.ID+"/"+pkg.ID]; ok {
				pkg.Status = previousPackage.Status
				pkg.Message = previousPackage.Message
				pkg.ObservedAt = previousPackage.ObservedAt
			}
		}
	}
	return next
}

func (s *Store) materializePocketItemsLocked(pocket *PocketRecord) error {
	if pocket.Composition != nil {
		// Composition Items are materialized together by the managed OCI
		// controller, preserving their dependency, network, and volume topology.
		return nil
	}
	activeLoadIDs := make([]string, 0, len(pocket.Items))
	for index := range pocket.Items {
		item := &pocket.Items[index]
		if item.Kind == PocketItemOrganizer {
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
			manifest := s.manifestForPocketItem(*item, loadID)
			state := newLoadState(s.host, manifest, time.Now().UTC())
			state.DesiredStatus = itemDesiredStatus(*item)
			state.Message = "materialized from pocket item"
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
	payload, _ := json.Marshal(copy)
	seed := fmt.Sprintf("xallet:pocket-load/v1/%s/%s/%d/%s", pocketID, item.ID, replica, payload)
	return uuid.NewSHA1(uuid.NameSpaceURL, []byte(seed)).String()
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

func (s *Store) manifestForPocketItem(item PocketItem, loadID string) Manifest {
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
	} else if _, ok := manifest.Hosts[s.host]; !ok {
		manifest.Hosts[s.host] = HostTarget{Enabled: true, Driver: driverForPocketItem(item)}
	}
	return manifest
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
	switch item.Kind {
	case PocketItemContainer:
		base.Kind = DriverOCI
		base.Image = stringValue("image")
	case PocketItemVirtualizer:
		provider := strings.TrimSpace(item.Provider)
		if provider == "" {
			provider = stringValue("provider")
		}
		if provider == "" {
			provider = strings.TrimSpace(item.Runner)
		}
		provider = strings.ToLower(provider)
		if item.Plugin != nil || provider == "cloudflare" || provider == "vercel" || provider == "generic" || stringValue("driver") == string(DriverDeployCommand) {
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
	case PocketItemLayer:
		base.Kind = DriverProcess
		base.Command = stringValue("command")
		base.Detached = true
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
	s.mu.RLock()
	defer s.mu.RUnlock()
	for pocketID, record := range s.pockets {
		if !containsPocketString(record.LoadIDs, loadID) {
			continue
		}
		for _, item := range record.Items {
			if containsPocketString(item.LoadIDs, loadID) {
				return pocketID, item, true
			}
		}
		return pocketID, PocketItem{ID: loadID, Kind: PocketItemLayer, LoadIDs: []string{loadID}}, true
	}
	return "", PocketItem{}, false
}
