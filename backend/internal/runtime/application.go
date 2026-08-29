package runtime

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	packagekernel "github.com/akive/xallet/backend/kernel"
	packageprotocol "github.com/akive/xallet/backend/protocol"
	"github.com/google/uuid"
)

var (
	ErrPocketNotFound      = errors.New("pocket not found")
	applicationNamePattern = regexp.MustCompile(`^[a-z0-9][a-z0-9.-]*$`)
)

type PocketSpec struct {
	Schema    string                      `json:"$schema,omitempty"`
	Name      string                      `json:"name"`
	Extension PocketExtension             `json:"x-xallet,omitempty"`
	Networks  map[string]NetworkSpec      `json:"networks,omitempty"`
	Volumes   map[string]PocketVolumeSpec `json:"volumes,omitempty"`
	Items     map[string]PocketItem       `json:"items"`
}

type PocketExtension struct {
	Mode      string              `json:"mode,omitempty"`
	Domain    string              `json:"domain,omitempty"`
	Rollout   PocketRolloutPolicy `json:"rollout,omitempty"`
	Placement struct {
		Strategy string `json:"strategy,omitempty"`
	} `json:"placement,omitempty"`
}

// PocketRolloutPolicy controls replacement updates for a running Pocket.
// Xallet currently supports health-gated rolling replacement. The progress
// deadline bounds the complete replacement operation, including readiness
// checks, so a changed Pocket cannot remain in an unbounded starting state.
type PocketRolloutPolicy struct {
	Strategy                string `json:"strategy,omitempty"`
	ProgressDeadlineSeconds int    `json:"progressDeadlineSeconds,omitempty"`
	MaxSurge                *int   `json:"maxSurge,omitempty"`
	MaxUnavailable          *int   `json:"maxUnavailable,omitempty"`
}

const (
	DefaultPocketRolloutStrategy        = "rolling"
	DefaultPocketRolloutDeadlineSeconds = 300
	MaxPocketRolloutDeadlineSeconds     = 86400
	MaxPocketRolloutReplicas            = 100
)

type Dependency struct {
	Condition string `json:"condition,omitempty"`
}

// StartupPolicy configures how long a container Item is allowed to take before it is
// considered ready. A zero DeadlineSeconds falls back to the health-derived
// wait limit. Condition accepts "service_started" or "service_healthy".
type StartupPolicy struct {
	Condition       string `json:"condition,omitempty"`
	DeadlineSeconds int    `json:"deadlineSeconds,omitempty"`
}

type PocketItemExtension struct {
	Engine    EnginePlacement         `json:"engine"`
	Pocket    string                  `json:"pocket,omitempty"`
	Endpoints map[string]EndpointSpec `json:"endpoints,omitempty"`
}

type EnginePlacement struct {
	Pin     EngineID   `json:"pin,omitempty"`
	Prefer  []EngineID `json:"prefer,omitempty"`
	Avoid   []EngineID `json:"avoid,omitempty"`
	Require []string   `json:"require,omitempty"`
}

type EndpointSpec struct {
	Capability string `json:"capability,omitempty"`
	Target     int    `json:"target"`
	Published  int    `json:"published,omitempty"`
	Protocol   string `json:"protocol"`
	Visibility string `json:"visibility,omitempty"`
}

type ImageBuildSpec struct {
	Context  string            `json:"context"`
	File     string            `json:"file,omitempty"`
	Target   string            `json:"target,omitempty"`
	Args     map[string]string `json:"args,omitempty"`
	Platform string            `json:"platform,omitempty"`
}

type SecretReference struct {
	Environment string `json:"environment,omitempty"`
	File        string `json:"file,omitempty"`
	Required    bool   `json:"required,omitempty"`
	Purpose     string `json:"purpose,omitempty"`
}

type ResourceSpec struct {
	CPUs      string   `json:"cpus,omitempty"`
	Memory    string   `json:"memory,omitempty"`
	PIDsLimit int      `json:"pidsLimit,omitempty"`
	GPUs      []string `json:"gpus,omitempty"`
}

type DeviceSpec struct {
	Source      string `json:"source"`
	Target      string `json:"target,omitempty"`
	Permissions string `json:"permissions,omitempty"`
}

type ContainerHealthSpec struct {
	Command            []string `json:"command"`
	IntervalSeconds    int      `json:"intervalSeconds,omitempty"`
	TimeoutSeconds     int      `json:"timeoutSeconds,omitempty"`
	Retries            int      `json:"retries,omitempty"`
	StartPeriodSeconds int      `json:"startPeriodSeconds,omitempty"`
}

type NetworkSpec struct {
	Driver   string            `json:"driver,omitempty"`
	Internal bool              `json:"internal,omitempty"`
	Scope    string            `json:"scope,omitempty"`
	Labels   map[string]string `json:"labels,omitempty"`
}

type VolumeSpec struct {
	Source    string `json:"source"`
	Target    string `json:"target"`
	Type      string `json:"type,omitempty"`
	ReadOnly  bool   `json:"readOnly,omitempty"`
	Lifecycle string `json:"lifecycle,omitempty"`
}

// PocketVolumeSpec declares logical storage consumed through XSI. The map key
// in PocketSpec.Volumes is its manifest-facing ID; Xallet assigns the durable
// runtime UUID when the Pocket is saved. External storage retains provider
// ownership and is never treated as Xallet-owned bytes.
type PocketVolumeSpec struct {
	Driver    string `json:"driver,omitempty"`
	Scope     string `json:"scope,omitempty"`
	Provider  string `json:"provider,omitempty"`
	Reference string `json:"reference,omitempty"`
	Transfer  string `json:"transfer,omitempty"`
	Access    string `json:"access,omitempty"`
	Lifecycle string `json:"lifecycle,omitempty"`
}

type PocketVolumeMount struct {
	Volume   string `json:"volume"`
	Target   string `json:"target"`
	ReadOnly bool   `json:"readOnly,omitempty"`
}

type PocketPlan struct {
	PocketID    string          `json:"pocketId"`
	Name        string          `json:"name"`
	Domain      string          `json:"domain"`
	Items       []PlannedItem   `json:"items"`
	Pockets     []PlannedPocket `json:"pockets,omitempty"`
	Volumes     []PlannedVolume `json:"volumes,omitempty"`
	Routes      []PlannedRoute  `json:"routes,omitempty"`
	Warnings    []string        `json:"warnings"`
	Fingerprint string          `json:"fingerprint"`
	CreatedAt   time.Time       `json:"createdAt"`
}

type PlannedVolume struct {
	ID        string               `json:"id"`
	Driver    string               `json:"driver"`
	Scope     string               `json:"scope"`
	Provider  string               `json:"provider,omitempty"`
	Reference string               `json:"reference,omitempty"`
	Transfer  string               `json:"transfer,omitempty"`
	Access    string               `json:"access"`
	Lifecycle string               `json:"lifecycle"`
	Mounts    []PlannedVolumeMount `json:"mounts,omitempty"`
}

type PlannedVolumeMount struct {
	ServiceID string   `json:"serviceId"`
	EngineID  EngineID `json:"engineId"`
	Target    string   `json:"target"`
	ReadOnly  bool     `json:"readOnly,omitempty"`
	Replicas  int      `json:"replicas"`
}

type PlannedRoute struct {
	Network       string   `json:"network"`
	FromService   string   `json:"fromService"`
	ToService     string   `json:"toService"`
	Endpoint      string   `json:"endpoint"`
	Protocol      string   `json:"protocol"`
	Visibility    string   `json:"visibility"`
	Hostname      string   `json:"hostname"`
	URL           string   `json:"url"`
	RequestedPort int      `json:"requestedPort,omitempty"`
	GatewayPort   int      `json:"gatewayPort,omitempty"`
	BackendPorts  []int    `json:"backendPorts,omitempty"`
	Environment   string   `json:"environment"`
	FromEngineID  EngineID `json:"fromEngineId"`
	ToEngineID    EngineID `json:"toEngineId"`
}

type PlannedPocket struct {
	PocketID string   `json:"pocketId"`
	EngineID EngineID `json:"engineId"`
	ItemIDs  []string `json:"itemIds"`
}

type PlannedItem struct {
	ItemID       string                        `json:"itemId"`
	PocketID     string                        `json:"pocketId"`
	Replicas     int                           `json:"replicas"`
	EngineID     EngineID                      `json:"engineId"`
	Reason       string                        `json:"reason"`
	Image        string                        `json:"image"`
	Platform     string                        `json:"platform,omitempty"`
	Capabilities []string                      `json:"capabilities"`
	Endpoints    []PlannedEndpoint             `json:"endpoints"`
	Resolution   packagekernel.ResolutionTrail `json:"resolution,omitempty"`
}

type PlannedEndpoint struct {
	Name       string `json:"name"`
	Target     int    `json:"target"`
	Published  int    `json:"published,omitempty"`
	Protocol   string `json:"protocol"`
	Visibility string `json:"visibility"`
	Hostname   string `json:"hostname"`
}

type PocketRuntimeRecord struct {
	ID             string                    `json:"id"`
	Revision       int                       `json:"revision"`
	Spec           PocketSpec                `json:"spec"`
	Plan           PocketPlan                `json:"plan"`
	Status         PocketStatus              `json:"status"`
	Desired        PocketStatus              `json:"desiredStatus"`
	Loads          []Load                    `json:"loads"`
	Networks       []PocketNetworkRecord     `json:"networks,omitempty"`
	Volumes        []PocketVolumeRecord      `json:"volumes,omitempty"`
	LastError      string                    `json:"lastError,omitempty"`
	DisplaySession *OCIDisplaySessionRuntime `json:"displaySession,omitempty"`
	CreatedAt      time.Time                 `json:"createdAt"`
	UpdatedAt      time.Time                 `json:"updatedAt"`
}

type PocketStatus string

const (
	PocketPlanned  PocketStatus = "planned"
	PocketStarting PocketStatus = "starting"
	PocketRunning  PocketStatus = "running"
	PocketStopping PocketStatus = "stopping"
	PocketStopped  PocketStatus = "stopped"
	PocketFailed   PocketStatus = "failed"
)

type PocketPlanner struct{}

// PocketEngineCandidate is the observed execution foundation offered to the
// kernel for a Pocket Item. EngineInventory contains provider facts used for
// eligibility filtering; Resolution contains only the safe Package/Node
// projection that the kernel is allowed to select.
type PocketEngineCandidate struct {
	Inventory  EngineInventory
	Resolution packagekernel.ResolutionCandidate
}

func (PocketPlanner) Plan(spec PocketSpec, inventories []EngineInventory) (PocketPlan, error) {
	candidates := make([]PocketEngineCandidate, 0, len(inventories))
	for _, inventory := range inventories {
		candidates = append(candidates, pocketEngineCandidate(inventory, ""))
	}
	return (PocketPlanner{}).PlanWithCandidates(spec, candidates)
}

// PlanWithCandidates keeps runtime-specific eligibility checks in the
// runtime, then delegates the final Package/Node capability choice to the
// neutral kernel resolver. The returned PocketPlan is derived state; the
// portable PocketSpec remains free of the selected Computer.
func (PocketPlanner) PlanWithCandidates(spec PocketSpec, candidates []PocketEngineCandidate) (PocketPlan, error) {
	if err := validatePocketSpec(spec); err != nil {
		return PocketPlan{}, err
	}

	available := make(map[EngineID]EngineInventory, len(candidates))
	byEngine := make(map[EngineID]PocketEngineCandidate, len(candidates))
	for _, candidate := range candidates {
		if !candidate.Inventory.Available {
			continue
		}
		inventory := cloneEngineInventory(candidate.Inventory)
		available[inventory.EngineID] = inventory
		candidate.Inventory = inventory
		candidate.Resolution = normalizePocketResolutionCandidate(candidate.Resolution, inventory)
		byEngine[inventory.EngineID] = candidate
	}
	if len(available) == 0 {
		return PocketPlan{}, errors.New("no container engines are available")
	}

	domain := strings.TrimSpace(spec.Extension.Domain)
	if domain == "" {
		domain = spec.Name + ".xt"
	}
	serviceIDs := sortedItemIDs(spec.Items)
	planned := make([]PlannedItem, 0, len(serviceIDs))
	pocketAssignments := make(map[string]string, len(serviceIDs))
	for _, serviceID := range serviceIDs {
		service := spec.Items[serviceID]
		placementService := service
		placementService.Extension.Engine.Require = append([]string(nil), service.Extension.Engine.Require...)
		for _, mount := range service.Mounts {
			volume := normalizePocketVolumeSpec(spec.Volumes[mount.Volume])
			if volume.Driver == "engine-local" {
				placementService.Extension.Engine.Require = append(placementService.Extension.Engine.Require, "volume.named")
			} else {
				placementService.Extension.Engine.Require = append(placementService.Extension.Engine.Require, "volume.bind")
			}
			if volume.Lifecycle == "application" {
				placementService.Extension.Engine.Require = append(placementService.Extension.Engine.Require, "volume.lifecycle")
			}
		}
		eligible, err := eligibleEngineCandidates(placementService, available)
		if err != nil {
			return PocketPlan{}, fmt.Errorf("service %s: %w", serviceID, err)
		}
		ordered, reason := orderEngineCandidates(placementService.Extension.Engine, eligible)
		if placementService.Extension.Engine.Pin != "" {
			reason = "engine pinned by application"
		}
		resolutionCandidates := make([]packagekernel.ResolutionCandidate, 0, len(ordered))
		byResolution := make(map[string]EngineInventory, len(ordered))
		for index, inventory := range ordered {
			candidate, found := byEngine[inventory.EngineID]
			if !found {
				return PocketPlan{}, fmt.Errorf("service %s: engine %s has no Package candidate", serviceID, inventory.EngineID)
			}
			resolvedCandidate := candidate.Resolution
			resolvedCandidate.Priority = len(ordered) - index
			resolutionCandidates = append(resolutionCandidates, resolvedCandidate)
			byResolution[loadPlacementResolutionKey(resolvedCandidate.PackageID, resolvedCandidate.NodeID)] = inventory
		}
		request := packagekernel.CapabilityResolutionRequest{
			ID: "pocket:" + spec.Name + ":" + serviceID, Capability: "container.create",
		}
		if placementService.Extension.Engine.Pin != "" {
			pinned := byEngine[placementService.Extension.Engine.Pin]
			request.PackageID = pinned.Resolution.PackageID
		}
		resolution, err := packagekernel.ResolveCapability(request, resolutionCandidates)
		if err != nil {
			return PocketPlan{}, fmt.Errorf("service %s: resolve container.create: %w", serviceID, err)
		}
		if resolution.Status != packagekernel.ResolutionResolved {
			return PocketPlan{}, fmt.Errorf("service %s: kernel could not resolve container.create", serviceID)
		}
		inventory, found := byResolution[loadPlacementResolutionKey(resolution.SelectedPackageID, resolution.SelectedNodeID)]
		if !found {
			return PocketPlan{}, fmt.Errorf("service %s: kernel selected an unknown Package candidate", serviceID)
		}
		endpoints := plannedEndpoints(serviceID, domain, service.Extension.Endpoints)
		planned = append(planned, PlannedItem{
			ItemID:       serviceID,
			Replicas:     effectiveReplicas(service),
			EngineID:     inventory.EngineID,
			Reason:       reason,
			Image:        service.Image,
			Platform:     service.Platform,
			Capabilities: append([]string(nil), service.Extension.Engine.Require...),
			Endpoints:    endpoints,
			Resolution:   resolution,
		})
	}
	pockets, err := planPocketGroups(spec, planned)
	if err != nil {
		return PocketPlan{}, err
	}
	for _, pocket := range pockets {
		for _, serviceID := range pocket.ItemIDs {
			pocketAssignments[serviceID] = pocket.PocketID
		}
	}
	for index := range planned {
		planned[index].PocketID = pocketAssignments[planned[index].ItemID]
	}
	if err := validatePlannedVolumeScopes(spec, planned); err != nil {
		return PocketPlan{}, err
	}
	volumes, err := planPocketVolumes(spec, planned)
	if err != nil {
		return PocketPlan{}, err
	}
	routes, err := planPocketRoutes(spec, planned, domain)
	if err != nil {
		return PocketPlan{}, err
	}

	plan := PocketPlan{
		PocketID:  spec.Name,
		Name:      spec.Name,
		Domain:    domain,
		Items:     planned,
		Pockets:   pockets,
		Volumes:   volumes,
		Routes:    routes,
		Warnings:  []string{},
		CreatedAt: time.Now().UTC(),
	}
	fingerprint, err := planFingerprint(plan)
	if err != nil {
		return PocketPlan{}, err
	}
	plan.Fingerprint = fingerprint
	return plan, nil
}

func pocketEngineCandidate(inventory EngineInventory, nodeID string) PocketEngineCandidate {
	packageID := ociPackageID(inventory.EngineID)
	capabilities := append([]string{"container.create", "oci.containers", "runtime.oci." + string(inventory.EngineID)}, inventory.Capabilities...)
	return PocketEngineCandidate{
		Inventory: inventory,
		Resolution: packagekernel.ResolutionCandidate{
			PackageID: packageID, PackageRoles: []packageprotocol.Role{packageprotocol.RoleManager, packageprotocol.RoleBuilder},
			NodeID: nodeID, ManagerPackageID: packageID, BuilderPackageID: packageID,
			Capabilities: uniqueSortedStrings(capabilities), Status: "available", Health: enginePlacementHealth(inventory), Trust: "local",
		},
	}
}

func pocketEngineCandidatesFromRuntime(inventories []EngineInventory, nodeID string, packages []HostRuntimePackage) []PocketEngineCandidate {
	packageByEngine := make(map[EngineID]HostRuntimePackage, len(packages))
	for _, pkg := range packages {
		if pkg.RuntimeID == "" {
			continue
		}
		if _, exists := packageByEngine[pkg.RuntimeID]; !exists {
			packageByEngine[pkg.RuntimeID] = pkg
		}
	}
	candidates := make([]PocketEngineCandidate, 0, len(inventories))
	for _, inventory := range inventories {
		candidate := pocketEngineCandidate(inventory, nodeID)
		if observed, found := packageByEngine[inventory.EngineID]; found {
			resolution := candidate.Resolution
			resolution.PackageRoles = packageProtocolRoles(observed.Roles)
			if len(resolution.PackageRoles) == 0 {
				resolution.PackageRoles = []packageprotocol.Role{packageprotocol.RoleManager, packageprotocol.RoleBuilder}
			}
			resolution.Capabilities = uniqueSortedStrings(append(resolution.Capabilities, observed.Capabilities...))
			if strings.TrimSpace(observed.Status) != "" {
				resolution.Status = observed.Status
			}
			if strings.TrimSpace(observed.Ownership) != "" {
				resolution.Trust = observed.Ownership
			}
			candidate.Resolution = resolution
		}
		candidates = append(candidates, candidate)
	}
	return candidates
}

func packageProtocolRoles(roles []PackageRole) []packageprotocol.Role {
	converted := make([]packageprotocol.Role, 0, len(roles))
	for _, role := range roles {
		switch role {
		case PackageRoleOrganizer:
			converted = append(converted, packageprotocol.RoleOrganizer)
		case PackageRoleManager:
			converted = append(converted, packageprotocol.RoleManager)
		case PackageRoleBuilder:
			converted = append(converted, packageprotocol.RoleBuilder)
		case PackageRoleWorker:
			converted = append(converted, packageprotocol.RoleWorker)
		}
	}
	return converted
}

func normalizePocketResolutionCandidate(candidate packagekernel.ResolutionCandidate, inventory EngineInventory) packagekernel.ResolutionCandidate {
	if strings.TrimSpace(candidate.PackageID) == "" {
		candidate = pocketEngineCandidate(inventory, candidate.NodeID).Resolution
	}
	if strings.TrimSpace(candidate.ManagerPackageID) == "" || strings.HasPrefix(candidate.ManagerPackageID, "package:oci/") {
		candidate.ManagerPackageID = candidate.PackageID
	}
	if strings.TrimSpace(candidate.BuilderPackageID) == "" || strings.HasPrefix(candidate.BuilderPackageID, "package:oci/") {
		candidate.BuilderPackageID = candidate.PackageID
	}
	capabilities := append([]string{"container.create", "oci.containers", "runtime.oci." + string(inventory.EngineID)}, inventory.Capabilities...)
	candidate.Capabilities = uniqueSortedStrings(append(capabilities, candidate.Capabilities...))
	if strings.TrimSpace(candidate.Status) == "" {
		candidate.Status = "available"
	}
	if strings.TrimSpace(candidate.Health) == "" {
		candidate.Health = enginePlacementHealth(inventory)
	}
	return candidate
}

func planPocketGroups(spec PocketSpec, planned []PlannedItem) ([]PlannedPocket, error) {
	type pocketGroup struct {
		name     string
		members  []string
		engineID EngineID
		explicit bool
	}

	groups := map[string]*pocketGroup{}
	for _, service := range planned {
		serviceSpec := spec.Items[service.ItemID]
		requested := strings.TrimSpace(serviceSpec.Extension.Pocket)
		groupID := "svc:" + service.ItemID
		pocketName := service.ItemID
		if requested != "" {
			if !applicationNamePattern.MatchString(requested) {
				return nil, fmt.Errorf("service %s pocket %q must match ^[a-z0-9][a-z0-9.-]*$", service.ItemID, requested)
			}
			groupID = "pocket:" + requested
			pocketName = requested
		}
		entry := groups[groupID]
		if entry == nil {
			groups[groupID] = &pocketGroup{name: pocketName, engineID: service.EngineID}
			entry = groups[groupID]
		}
		if service.EngineID != entry.engineID {
			return nil, fmt.Errorf("services in pocket %s must use the same engine: %s uses %s, %s uses %s", groupID, entry.members[0], entry.engineID, service.ItemID, service.EngineID)
		}
		entry.members = append(entry.members, service.ItemID)
		if requested != "" {
			entry.explicit = true
		}
	}

	pocketIDs := make([]string, 0, len(groups))
	for pocketID := range groups {
		pocketIDs = append(pocketIDs, pocketID)
	}
	sort.Strings(pocketIDs)

	pockets := make([]PlannedPocket, 0, len(groups))
	for _, pocketID := range pocketIDs {
		group := groups[pocketID]
		serviceIDs := append([]string(nil), group.members...)
		if len(serviceIDs) > 1 {
			explicit := group.explicit
			for _, serviceID := range serviceIDs {
				if explicit {
					if effectiveReplicas(spec.Items[serviceID]) != 1 {
						return nil, fmt.Errorf("service %s and other services share pocket %s; explicit pocket groups only support replica 1 today", serviceID, group.name)
					}
				}
			}
		}
		sort.Strings(serviceIDs)
		pockets = append(pockets, PlannedPocket{
			PocketID: plannedPocketID(spec.Name, pocketID),
			EngineID: group.engineID,
			ItemIDs:  serviceIDs,
		})
	}
	return pockets, nil
}

func plannedPocketID(applicationID, groupID string) string {
	seed := "xallet:pocket/" + applicationID + "/" + groupID
	return uuid.NewSHA1(uuid.NameSpaceURL, []byte(seed)).String()
}

func planPocketRoutes(spec PocketSpec, planned []PlannedItem, domain string) ([]PlannedRoute, error) {
	engines := make(map[string]EngineID, len(planned))
	for _, service := range planned {
		engines[service.ItemID] = service.EngineID
	}
	routes := []PlannedRoute{}
	for networkName, network := range spec.Networks {
		members := []string{}
		memberEngines := map[EngineID]bool{}
		for _, serviceID := range sortedItemIDs(spec.Items) {
			if applicationContainsString(spec.Items[serviceID].Networks, networkName) {
				members = append(members, serviceID)
				memberEngines[engines[serviceID]] = true
			}
		}
		if len(memberEngines) < 2 {
			continue
		}
		if network.Scope != "xallet" {
			return nil, fmt.Errorf("network %s spans multiple engines but is engine-local; set networks.%s.scope to xallet and publish the endpoints that cross the boundary", networkName, networkName)
		}
		if network.Internal {
			return nil, fmt.Errorf("xallet network %s cannot be internal until the host gateway provides an isolated listener", networkName)
		}
		for _, consumerID := range members {
			consumerEngine := engines[consumerID]
			if !supportsXTServiceHosts(consumerEngine) {
				return nil, fmt.Errorf("network %s service %s: engine %s does not have verified .xt service-name routing", networkName, consumerID, consumerEngine)
			}
			for _, producerID := range members {
				producerEngine := engines[producerID]
				if consumerID == producerID || consumerEngine == producerEngine {
					continue
				}
				endpointNames := make([]string, 0, len(spec.Items[producerID].Extension.Endpoints))
				for endpointName := range spec.Items[producerID].Extension.Endpoints {
					endpointNames = append(endpointNames, endpointName)
				}
				sort.Strings(endpointNames)
				for _, endpointName := range endpointNames {
					endpoint := spec.Items[producerID].Extension.Endpoints[endpointName]
					if endpoint.Visibility == "private" {
						continue
					}
					if endpoint.Protocol == "udp" {
						return nil, fmt.Errorf("network %s endpoint %s.%s: cross-engine UDP routing is not supported", networkName, producerID, endpointName)
					}
					hostname := producerID + "." + domain
					visibility := endpoint.Visibility
					if visibility == "" {
						visibility = "application"
					}
					url := fmt.Sprintf("%s://%s", endpoint.Protocol, hostname)
					if endpoint.Published > 0 {
						url += ":" + strconv.Itoa(endpoint.Published)
					}
					routes = append(routes, PlannedRoute{
						Network: networkName, FromService: consumerID, ToService: producerID,
						Endpoint: endpointName, Protocol: endpoint.Protocol,
						Visibility:    visibility,
						Hostname:      hostname,
						URL:           url,
						RequestedPort: endpoint.Published,
						Environment:   routeEnvironmentName(producerID, endpointName),
						FromEngineID:  consumerEngine, ToEngineID: producerEngine,
					})
				}
			}
		}
	}
	sort.Slice(routes, func(i, j int) bool {
		left := routes[i].Network + "\x00" + routes[i].FromService + "\x00" + routes[i].ToService + "\x00" + routes[i].Endpoint
		right := routes[j].Network + "\x00" + routes[j].FromService + "\x00" + routes[j].ToService + "\x00" + routes[j].Endpoint
		return left < right
	})
	return routes, nil
}

func supportsXTServiceHosts(engineID EngineID) bool {
	switch engineID {
	case EngineDocker, EnginePodman:
		return true
	default:
		return false
	}
}

func routeEnvironmentName(serviceID, endpointName string) string {
	normalize := func(value string) string {
		return strings.ToUpper(strings.NewReplacer("-", "_", ".", "_").Replace(value))
	}
	return "XALLET_SERVICE_" + normalize(serviceID) + "_" + normalize(endpointName) + "_URL"
}

func applicationContainsString(values []string, wanted string) bool {
	for _, value := range values {
		if value == wanted {
			return true
		}
	}
	return false
}

func validatePlannedVolumeScopes(spec PocketSpec, planned []PlannedItem) error {
	engines := make(map[string]EngineID, len(planned))
	for _, service := range planned {
		engines[service.ItemID] = service.EngineID
	}
	type namedVolumeUse struct {
		serviceID string
		engineID  EngineID
	}
	uses := map[string]namedVolumeUse{}
	for _, serviceID := range sortedItemIDs(spec.Items) {
		for _, volume := range spec.Items[serviceID].Volumes {
			if volume.Type == "bind" || volume.Type == "xallet" {
				continue
			}
			engineID := engines[serviceID]
			if previous, ok := uses[volume.Source]; ok && previous.engineID != engineID {
				return fmt.Errorf(
					"named volume %s cannot be shared by service %s on %s and service %s on %s; named volumes are engine-local, so use a bind volume for a same-host shared path",
					volume.Source, previous.serviceID, previous.engineID, serviceID, engineID,
				)
			}
			uses[volume.Source] = namedVolumeUse{serviceID: serviceID, engineID: engineID}
		}
	}
	return nil
}

func validatePocketSpec(spec PocketSpec) error {
	if !applicationNamePattern.MatchString(spec.Name) {
		return errors.New("name must match ^[a-z0-9][a-z0-9.-]*$")
	}
	if len(spec.Items) == 0 {
		return errors.New("at least one service is required")
	}
	if err := validatePocketVolumeSpecs(spec); err != nil {
		return err
	}
	mode := spec.Extension.Mode
	if mode != "" && mode != "strict" && mode != "loose" {
		return errors.New("x-xallet.mode must be strict or loose")
	}
	strategy := spec.Extension.Placement.Strategy
	if strategy != "" && strategy != "prefer-local" {
		return errors.New("x-xallet.placement.strategy must be prefer-local")
	}
	if strategy := spec.Extension.Rollout.Strategy; strategy != "" && strategy != DefaultPocketRolloutStrategy {
		return fmt.Errorf("x-xallet.rollout.strategy must be %s", DefaultPocketRolloutStrategy)
	}
	if deadline := spec.Extension.Rollout.ProgressDeadlineSeconds; deadline < 0 || deadline > MaxPocketRolloutDeadlineSeconds {
		return fmt.Errorf("x-xallet.rollout.progressDeadlineSeconds must be between 0 and %d", MaxPocketRolloutDeadlineSeconds)
	}
	if value := spec.Extension.Rollout.MaxSurge; value != nil && (*value < 0 || *value > MaxPocketRolloutReplicas) {
		return fmt.Errorf("x-xallet.rollout.maxSurge must be between 0 and %d", MaxPocketRolloutReplicas)
	}
	if value := spec.Extension.Rollout.MaxUnavailable; value != nil && (*value < 0 || *value > MaxPocketRolloutReplicas) {
		return fmt.Errorf("x-xallet.rollout.maxUnavailable must be between 0 and %d", MaxPocketRolloutReplicas)
	}
	if domain := strings.TrimSpace(spec.Extension.Domain); domain != "" &&
		(!applicationNamePattern.MatchString(domain) || !strings.HasSuffix(domain, ".xt")) {
		return errors.New("x-xallet.domain must be a lowercase .xt domain")
	}
	for networkName, network := range spec.Networks {
		if network.Scope != "" && network.Scope != "engine-local" && network.Scope != "xallet" {
			return fmt.Errorf("network %s scope must be engine-local or xallet", networkName)
		}
	}
	publishedPorts := map[string]string{}
	for serviceID, service := range spec.Items {
		if !applicationNamePattern.MatchString(serviceID) {
			return fmt.Errorf("service %s has an invalid id", serviceID)
		}
		if strings.TrimSpace(service.Image) == "" {
			return fmt.Errorf("service %s requires image", serviceID)
		}
		if service.Build != nil && strings.TrimSpace(service.Build.Context) == "" {
			return fmt.Errorf("service %s build requires context", serviceID)
		}
		if service.Build != nil && strings.TrimSpace(service.Build.File) == "" {
			return fmt.Errorf("service %s build must explicitly name its Containerfile with build.file", serviceID)
		}
		if service.Replicas < 0 || service.Replicas > 100 {
			return fmt.Errorf("service %s replicas must be between 0 and 100", serviceID)
		}
		if service.Resources.CPUs != "" {
			if _, valid := parseResourceCPUCount(service.Resources.CPUs); !valid {
				return fmt.Errorf("service %s resource cpus must be a positive number", serviceID)
			}
		}
		if service.Resources.Memory != "" {
			if _, valid := parseResourceMemoryBytes(service.Resources.Memory); !valid {
				return fmt.Errorf("service %s resource memory must be a positive byte size", serviceID)
			}
		}
		if service.Resources.PIDsLimit < 0 {
			return fmt.Errorf("service %s resource pidsLimit must not be negative", serviceID)
		}
		for secretName, secret := range service.Secrets {
			if strings.TrimSpace(secretName) == "" {
				return fmt.Errorf("service %s has an empty secret environment key", serviceID)
			}
			if (secret.Environment == "") == (secret.File == "") {
				return fmt.Errorf("service %s secret %s must set exactly one of environment or file", serviceID, secretName)
			}
		}
		for key := range service.Environment {
			if strings.HasPrefix(strings.ToUpper(key), "XALLET_SERVICE_") {
				return fmt.Errorf("service %s environment key %s is reserved for Xallet endpoint routing", serviceID, key)
			}
		}
		for _, network := range service.Networks {
			if _, ok := spec.Networks[network]; !ok {
				return fmt.Errorf("service %s references unknown network %s", serviceID, network)
			}
		}
		for index, device := range service.Devices {
			if strings.TrimSpace(device.Source) == "" {
				return fmt.Errorf("service %s device %d requires source", serviceID, index)
			}
			if device.Permissions != "" && !regexp.MustCompile(`^[rwm]+$`).MatchString(device.Permissions) {
				return fmt.Errorf("service %s device %d permissions must contain only r, w, or m", serviceID, index)
			}
		}
		if service.Health != nil && len(service.Health.Command) == 0 {
			return fmt.Errorf("service %s health command is required", serviceID)
		}
		placement := service.Extension.Engine
		if placement.Pin != "" && len(placement.Prefer) > 0 {
			return fmt.Errorf("service %s engine pin and prefer are mutually exclusive", serviceID)
		}
		if err := validateEngineIDs(placement); err != nil {
			return fmt.Errorf("service %s: %w", serviceID, err)
		}
		for dependency, policy := range service.DependsOn {
			if dependency == serviceID {
				return fmt.Errorf("service %s cannot depend on itself", serviceID)
			}
			if _, ok := spec.Items[dependency]; !ok {
				return fmt.Errorf("service %s depends on unknown service %s", serviceID, dependency)
			}
			switch policy.Condition {
			case "", "service_started", "service_healthy":
			default:
				return fmt.Errorf("service %s dependency %s has invalid condition", serviceID, dependency)
			}
		}
		for endpointName, endpoint := range service.Extension.Endpoints {
			if !applicationNamePattern.MatchString(endpointName) {
				return fmt.Errorf("service %s endpoint %s has an invalid name", serviceID, endpointName)
			}
			if endpoint.Target < 1 || endpoint.Target > 65535 {
				return fmt.Errorf("service %s endpoint %s target must be between 1 and 65535", serviceID, endpointName)
			}
			if endpoint.Published < 0 || endpoint.Published > 65535 {
				return fmt.Errorf("service %s endpoint %s published port must be between 1 and 65535", serviceID, endpointName)
			}
			if effectiveReplicas(service) > 1 && endpoint.Published > 0 && !itemUsesXalletNetwork(spec, service) {
				return fmt.Errorf("service %s cannot publish a fixed host port with multiple replicas; use an application network or ingress", serviceID)
			}
			if endpoint.Published > 0 {
				transport := "tcp"
				if endpoint.Protocol == "udp" {
					transport = "udp"
				}
				key := fmt.Sprintf("%s/%d", transport, endpoint.Published)
				if previous, ok := publishedPorts[key]; ok {
					return fmt.Errorf("service %s endpoint %s conflicts with %s on published %s", serviceID, endpointName, previous, key)
				}
				publishedPorts[key] = serviceID + "." + endpointName
			}
			switch endpoint.Protocol {
			case "http", "ws", "tcp", "udp":
			default:
				return fmt.Errorf("service %s endpoint %s protocol must be http, ws, tcp, or udp", serviceID, endpointName)
			}
			switch endpoint.Visibility {
			case "", "private", "application", "host", "entity":
			default:
				return fmt.Errorf("service %s endpoint %s has invalid visibility", serviceID, endpointName)
			}
		}
		if service.PullPolicy != "" && service.PullPolicy != "always" && service.PullPolicy != "never" {
			return fmt.Errorf("service %s pull policy must be always or never", serviceID)
		}
		mountTargets := map[string]bool{}
		for index, volume := range service.Volumes {
			if strings.TrimSpace(volume.Source) == "" || strings.TrimSpace(volume.Target) == "" {
				return fmt.Errorf("service %s volume %d requires source and target", serviceID, index)
			}
			if volume.Type != "" && volume.Type != "named" && volume.Type != "bind" && volume.Type != "xallet" {
				return fmt.Errorf("service %s volume %d type must be named, bind, or xallet", serviceID, index)
			}
			if volume.Type == "xallet" && !applicationNamePattern.MatchString(volume.Source) {
				return fmt.Errorf("service %s volume %d xallet source must be a stable id", serviceID, index)
			}
			if volume.Lifecycle != "" && volume.Lifecycle != "retain" && volume.Lifecycle != "application" {
				return fmt.Errorf("service %s volume %d lifecycle must be retain or application", serviceID, index)
			}
			if mountTargets[volume.Target] {
				return fmt.Errorf("service %s has more than one mount at %s", serviceID, volume.Target)
			}
			mountTargets[volume.Target] = true
		}
		for index, mount := range service.Mounts {
			if strings.TrimSpace(mount.Volume) == "" || strings.TrimSpace(mount.Target) == "" {
				return fmt.Errorf("service %s mount %d requires volume and target", serviceID, index)
			}
			if _, ok := spec.Volumes[mount.Volume]; !ok {
				return fmt.Errorf("service %s mount %d references unknown volume %s", serviceID, index, mount.Volume)
			}
			if mountTargets[mount.Target] {
				return fmt.Errorf("service %s has more than one mount at %s", serviceID, mount.Target)
			}
			mountTargets[mount.Target] = true
		}
	}
	if _, err := pocketItemOrder(spec); err != nil {
		return err
	}
	return nil
}

func itemUsesXalletNetwork(spec PocketSpec, service PocketItem) bool {
	for _, networkName := range service.Networks {
		if spec.Networks[networkName].Scope == "xallet" {
			return true
		}
	}
	return false
}

func validateEngineIDs(placement EnginePlacement) error {
	ids := append([]EngineID(nil), placement.Prefer...)
	ids = append(ids, placement.Avoid...)
	if placement.Pin != "" {
		ids = append(ids, placement.Pin)
	}
	for _, id := range ids {
		if !applicationNamePattern.MatchString(string(id)) {
			return fmt.Errorf("engine id %q must match ^[a-z0-9][a-z0-9.-]*$", id)
		}
	}
	return nil
}

func effectiveReplicas(service PocketItem) int {
	if service.Replicas <= 0 {
		return 1
	}
	return service.Replicas
}

func selectEngine(service PocketItem, available map[EngineID]EngineInventory) (EngineInventory, string, error) {
	placement := service.Extension.Engine
	candidates, err := eligibleEngineCandidates(service, available)
	if err != nil {
		return EngineInventory{}, "", err
	}
	ordered, reason := orderEngineCandidates(placement, candidates)
	if placement.Pin != "" {
		reason = "engine pinned by application"
	}
	return ordered[0], reason, nil
}

func eligibleEngineCandidates(service PocketItem, available map[EngineID]EngineInventory) ([]EngineInventory, error) {
	placement := service.Extension.Engine
	requirements, err := engineRequirements(service)
	if err != nil {
		return nil, err
	}

	if placement.Pin != "" {
		inventory, ok := available[placement.Pin]
		if !ok {
			return nil, fmt.Errorf("pinned engine %s is unavailable", placement.Pin)
		}
		if !engineReadyForPlacement(inventory) {
			return nil, fmt.Errorf(
				"pinned engine %s is %s",
				placement.Pin,
				enginePlacementHealth(inventory),
			)
		}
		if missing := missingCapabilities(inventory, requirements); len(missing) > 0 {
			return nil, fmt.Errorf(
				"pinned engine %s is missing capabilities: %s",
				placement.Pin,
				strings.Join(missing, ", "),
			)
		}
		return []EngineInventory{inventory}, nil
	}

	candidates := make([]EngineInventory, 0, len(available))
	for _, inventory := range available {
		if engineReadyForPlacement(inventory) && len(missingCapabilities(inventory, requirements)) == 0 {
			candidates = append(candidates, inventory)
		}
	}
	if len(candidates) > 0 {
		return candidates, nil
	}

	reasons := make([]string, 0, len(available))
	ids := make([]EngineID, 0, len(available))
	for id := range available {
		ids = append(ids, id)
	}
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
	for _, id := range ids {
		inventory := available[id]
		if !engineReadyForPlacement(inventory) {
			reasons = append(reasons, "engine "+string(id)+" is "+enginePlacementHealth(inventory))
			continue
		}
		if missing := missingCapabilities(inventory, requirements); len(missing) > 0 {
			reasons = append(reasons, "engine "+string(id)+" is missing capabilities: "+strings.Join(missing, ", "))
		}
	}
	if len(reasons) > 0 {
		return nil, fmt.Errorf("no healthy available engine satisfies the workload: %s", strings.Join(reasons, "; "))
	}
	return nil, fmt.Errorf(
		"no healthy available engine satisfies capabilities: %s",
		strings.Join(requirements, ", "),
	)
}

func engineRequirements(service PocketItem) ([]string, error) {
	placement := service.Extension.Engine
	requirements := append([]string(nil), placement.Require...)
	if service.Resources.CPUs != "" || service.Resources.Memory != "" || service.Resources.PIDsLimit > 0 {
		requirements = append(requirements, "resource.limits")
	}
	if len(service.Resources.GPUs) > 0 {
		requirements = append(requirements, "device.gpu")
	}
	if len(service.Devices) > 0 {
		requirements = append(requirements, "device.mount")
	}
	if len(service.Networks) > 0 {
		requirements = append(requirements, "network.user")
	}
	if service.Health != nil {
		requirements = append(requirements, "health.container")
	}
	for _, volume := range service.Volumes {
		if volume.Lifecycle == "application" {
			requirements = append(requirements, "volume.lifecycle")
			break
		}
	}
	if service.Platform != "" {
		platformRequirement, err := platformCapability(service.Platform)
		if err != nil {
			return nil, err
		}
		requirements = append(requirements, platformRequirement)
	}
	return requirements, nil
}

func orderEngineCandidates(placement EnginePlacement, candidates []EngineInventory) ([]EngineInventory, string) {
	byID := make(map[EngineID]EngineInventory, len(candidates))
	for _, candidate := range candidates {
		byID[candidate.EngineID] = candidate
	}
	for _, preferred := range placement.Prefer {
		if candidate, ok := byID[preferred]; ok && !containsEngine(placement.Avoid, preferred) {
			ordered := []EngineInventory{candidate}
			for _, other := range candidates {
				if other.EngineID != preferred {
					ordered = append(ordered, other)
				}
			}
			return ordered, "first available preferred engine"
		}
	}

	sort.Slice(candidates, func(i, j int) bool {
		leftAvoided := containsEngine(placement.Avoid, candidates[i].EngineID)
		rightAvoided := containsEngine(placement.Avoid, candidates[j].EngineID)
		if leftAvoided != rightAvoided {
			return !leftAvoided
		}
		return enginePriority(candidates[i].EngineID) < enginePriority(candidates[j].EngineID)
	})
	reason := "first compatible engine by default priority"
	if containsEngine(placement.Avoid, candidates[0].EngineID) {
		reason = "avoided engine selected because no compatible alternative is available"
	}
	return candidates, reason
}

// engineReadyForPlacement distinguishes a discoverable runtime from one that
// is safe to start new work on. A runtime can remain available for inspection
// while its health observation says that new placement should avoid it.
func engineReadyForPlacement(inventory EngineInventory) bool {
	return inventory.Available && enginePlacementHealth(inventory) == "healthy"
}

func enginePlacementHealth(inventory EngineInventory) string {
	health := strings.ToLower(strings.TrimSpace(inventory.Health))
	if health == "" {
		return "unknown"
	}
	return health
}

func platformCapability(platform string) (string, error) {
	parts := strings.Split(strings.ToLower(strings.TrimSpace(platform)), "/")
	if len(parts) < 2 || parts[0] == "" || parts[1] == "" {
		return "", fmt.Errorf("platform %q must use os/architecture syntax", platform)
	}
	return "platform." + parts[0] + "." + normalizeArchitecture(parts[1]), nil
}

func missingCapabilities(inventory EngineInventory, requirements []string) []string {
	capabilities := make(map[string]bool, len(inventory.Capabilities))
	for _, capability := range inventory.Capabilities {
		capabilities[capability] = true
	}
	missing := []string{}
	for _, requirement := range requirements {
		if !capabilities[requirement] {
			missing = append(missing, requirement)
		}
	}
	sort.Strings(missing)
	return missing
}

func plannedEndpoints(serviceID, domain string, endpoints map[string]EndpointSpec) []PlannedEndpoint {
	names := make([]string, 0, len(endpoints))
	for name := range endpoints {
		names = append(names, name)
	}
	sort.Strings(names)
	planned := make([]PlannedEndpoint, 0, len(names))
	for _, name := range names {
		endpoint := endpoints[name]
		visibility := endpoint.Visibility
		if visibility == "" {
			visibility = "application"
		}
		planned = append(planned, PlannedEndpoint{
			Name:       name,
			Target:     endpoint.Target,
			Published:  endpoint.Published,
			Protocol:   endpoint.Protocol,
			Visibility: visibility,
			Hostname:   serviceID + "." + domain,
		})
	}
	return planned
}

func sortedItemIDs(services map[string]PocketItem) []string {
	ids := make([]string, 0, len(services))
	for id := range services {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	return ids
}

func containsEngine(values []EngineID, wanted EngineID) bool {
	for _, value := range values {
		if value == wanted {
			return true
		}
	}
	return false
}

func planFingerprint(plan PocketPlan) (string, error) {
	plan = resetApplicationRouteRuntime(plan)
	plan.Fingerprint = ""
	plan.CreatedAt = time.Time{}
	payload, err := json.Marshal(plan)
	if err != nil {
		return "", fmt.Errorf("encode application plan fingerprint: %w", err)
	}
	sum := sha256.Sum256(payload)
	return "sha256:" + hex.EncodeToString(sum[:]), nil
}

func resetApplicationRouteRuntime(plan PocketPlan) PocketPlan {
	plan.Routes = append([]PlannedRoute(nil), plan.Routes...)
	for index := range plan.Routes {
		plan.Routes[index].BackendPorts = nil
		plan.Routes[index].GatewayPort = 0
		plan.Routes[index].URL = fmt.Sprintf("%s://%s", plan.Routes[index].Protocol, plan.Routes[index].Hostname)
		if plan.Routes[index].RequestedPort > 0 {
			plan.Routes[index].URL += ":" + strconv.Itoa(plan.Routes[index].RequestedPort)
		}
	}
	return plan
}

func clonePocketRuntimeRecord(record PocketRuntimeRecord) PocketRuntimeRecord {
	payload, _ := json.Marshal(record)
	var cloned PocketRuntimeRecord
	_ = json.Unmarshal(payload, &cloned)
	return cloned
}

func (s *Store) SavePocket(spec PocketSpec, plan PocketPlan) (PocketRuntimeRecord, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := time.Now().UTC()
	record, exists := s.pocketRuntimes[spec.Name]
	if !exists {
		record = PocketRuntimeRecord{
			ID:        spec.Name,
			Revision:  1,
			Status:    PocketPlanned,
			Desired:   PocketStopped,
			Loads:     []Load{},
			CreatedAt: now,
		}
	} else {
		if err := validatePocketVolumeUpdate(record.Volumes, plan.Volumes); err != nil {
			return PocketRuntimeRecord{}, err
		}
		record.Revision++
		if record.Status == "" {
			record.Status = PocketPlanned
		}
		if record.Desired == "" {
			record.Desired = PocketStopped
		}
	}
	record.Spec = spec
	record.Plan = plan
	if err := s.ensureApplicationPocketsLocked(record.ID, spec.Name, plan.Pockets); err != nil {
		return PocketRuntimeRecord{}, err
	}
	record.Volumes = reconcilePocketVolumeRecords(record.ID, record.Volumes, plan.Volumes, now)
	record.Networks = reconcilePocketNetworkRecords(record.ID, record.Networks, spec, plan, now)
	// Recovery metadata is controller-owned. A generic application save must
	// not preserve or create display-session reconciliation behavior.
	record.DisplaySession = nil
	record.UpdatedAt = now
	s.pocketRuntimes[record.ID] = clonePocketRuntimeRecord(record)
	s.syncApplicationPocketsLocked(record)
	if err := s.persistLocked(); err != nil {
		return PocketRuntimeRecord{}, err
	}
	return clonePocketRuntimeRecord(record), nil
}

func (s *Store) ensureApplicationPocketsLocked(applicationID, name string, pockets []PlannedPocket) error {
	for _, planned := range pockets {
		if planned.PocketID != "" {
			s.ensurePocketLocked(planned.PocketID, applicationID, name)
		}
	}
	return nil
}

// pocketLoadID gives every planned service replica a stable Load UUID.
// The container engine's instance ID remains provider-owned and is stored on
// Load.LoadID only as a relationship to this canonical Load.
func pocketLoadID(applicationID, serviceID string, replica int) string {
	seed := fmt.Sprintf("xallet:application-load/%s/%s/%d", applicationID, serviceID, replica)
	return uuid.NewSHA1(uuid.NameSpaceURL, []byte(seed)).String()
}

func (s *Store) syncApplicationPocketsLocked(record PocketRuntimeRecord) {
	itemsByPocket := map[string][]PocketItem{}
	loadsByPocket := map[string][]string{}
	activeLoads := map[string]bool{}

	for _, planned := range record.Plan.Items {
		service, ok := record.Spec.Items[planned.ItemID]
		if !ok {
			continue
		}
		replicas := planned.Replicas
		if replicas <= 0 {
			replicas = effectiveReplicas(service)
		}
		if replicas <= 0 {
			replicas = 1
		}
		item := PocketItem{
			ID: planned.ItemID, Kind: PocketItemContainer, Name: planned.ItemID,
			Source: planned.ItemID, Runner: string(planned.EngineID),
			DesiredStatus: pocketItemDesiredStatus(record.Desired),
			Configuration: pocketItemConfiguration(record.ID, service, planned),
		}
		for replica := 1; replica <= replicas; replica++ {
			loadID := pocketLoadID(record.ID, planned.ItemID, replica)
			item.LoadIDs = append(item.LoadIDs, loadID)
			loadsByPocket[planned.PocketID] = append(loadsByPocket[planned.PocketID], loadID)
			activeLoads[loadID] = true
			manifest := pocketItemManifest(record, planned, service, loadID, s.host)
			s.manifests[loadID] = manifest
			state, exists := s.states[loadID]
			if !exists {
				state = newLoadState(s.host, manifest, time.Now().UTC())
			}
			state.LoadID = loadID
			state.ServiceID = planned.ItemID
			state.DesiredStatus = itemDesiredStatus(item)
			if state.Message == "" {
				state.Message = "application service Load declared"
			}
			state.UpdatedAt = time.Now().UTC()
			s.states[loadID] = state
		}
		itemsByPocket[planned.PocketID] = append(itemsByPocket[planned.PocketID], item)
	}

	for pocketID, pocket := range s.pockets {
		if pocket.ApplicationID != record.ID {
			continue
		}
		if pocket.Composition != nil {
			// A user-authored composition Pocket retains its declared Items.
			// Engine groups are controller internals and are bound back to this
			// Pocket by BindCompositionPocket after planning.
			continue
		}
		for _, previous := range pocket.Items {
			for _, loadID := range previous.LoadIDs {
				if !activeLoads[loadID] {
					s.retireLoadLocked(loadID, "application service removed; Load is being stopped")
				}
			}
		}
		pocket.Items = itemsByPocket[pocketID]
		pocket.LoadIDs = loadsByPocket[pocketID]
		s.pockets[pocketID] = pocket
	}
}

func pocketItemDesiredStatus(status PocketStatus) string {
	if status == PocketRunning {
		return string(StatusRunning)
	}
	return string(StatusStopped)
}

func pocketItemConfiguration(applicationID string, service PocketItem, planned PlannedItem) map[string]any {
	return map[string]any{
		"applicationId": applicationID,
		"image":         service.Image,
		"platform":      service.Platform,
		"command":       append([]string(nil), service.Command...),
	}
}

func pocketItemManifest(record PocketRuntimeRecord, planned PlannedItem, service PocketItem, loadID string, host HostKind) Manifest {
	placement := cloneEnginePlacement(service.Extension.Engine)
	placement.Pin = planned.EngineID
	driver := &Driver{
		Kind: DriverOCI, Image: service.Image, Build: cloneImageBuildSpec(service.Build),
		PullPolicy: service.PullPolicy, Platform: service.Platform, Args: append([]string(nil), service.Command...),
		Environment: cloneStringMap(service.Environment), Secrets: cloneSecretReferences(service.Secrets),
		Volumes: append([]VolumeSpec(nil), service.Volumes...), Networks: append([]string(nil), service.Networks...),
		Resources: service.Resources, Devices: append([]DeviceSpec(nil), service.Devices...),
		ContainerHealth: cloneContainerHealthSpec(service.Health), User: service.User, WorkingDir: service.WorkingDir,
		Detached: true, Engine: placement,
	}
	return Manifest{
		ID: loadID, ServiceID: planned.ItemID, ApplicationID: record.ID, ItemID: planned.ItemID,
		Name: planned.ItemID, Category: string(PocketItemContainer), Hosts: map[HostKind]HostTarget{
			host: {Enabled: true, Driver: driver},
		},
	}
}

func (s *Store) SetPocketRuntime(
	id string,
	status PocketStatus,
	instances []Load,
	lastError string,
) (PocketRuntimeRecord, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	record, ok := s.pocketRuntimes[id]
	if !ok {
		return PocketRuntimeRecord{}, ErrPocketNotFound
	}
	record.Status = status
	record.Loads = append([]Load(nil), instances...)
	record.LastError = lastError
	record.UpdatedAt = time.Now().UTC()
	s.pocketRuntimes[id] = clonePocketRuntimeRecord(record)
	if err := s.persistLocked(); err != nil {
		return PocketRuntimeRecord{}, err
	}
	return clonePocketRuntimeRecord(record), nil
}

func (s *Store) SetPocketPlan(id string, plan PocketPlan) (PocketRuntimeRecord, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	record, ok := s.pocketRuntimes[id]
	if !ok {
		return PocketRuntimeRecord{}, ErrPocketNotFound
	}
	record.Plan = plan
	record.UpdatedAt = time.Now().UTC()
	s.pocketRuntimes[id] = clonePocketRuntimeRecord(record)
	if err := s.persistLocked(); err != nil {
		return PocketRuntimeRecord{}, err
	}
	return clonePocketRuntimeRecord(record), nil
}

func (s *Store) SetPocketDesired(id string, desired PocketStatus) (PocketRuntimeRecord, error) {
	if desired != PocketRunning && desired != PocketStopped {
		return PocketRuntimeRecord{}, errors.New("application desired status must be running or stopped")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	record, ok := s.pocketRuntimes[id]
	if !ok {
		return PocketRuntimeRecord{}, ErrPocketNotFound
	}
	record.Desired = desired
	record.UpdatedAt = time.Now().UTC()
	s.pocketRuntimes[id] = clonePocketRuntimeRecord(record)
	s.syncApplicationPocketsLocked(record)
	if err := s.persistLocked(); err != nil {
		return PocketRuntimeRecord{}, err
	}
	return clonePocketRuntimeRecord(record), nil
}

func (s *Store) SetPocketDisplaySession(id string, value OCIDisplaySessionRuntime) (PocketRuntimeRecord, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	record, ok := s.pocketRuntimes[id]
	if !ok {
		return PocketRuntimeRecord{}, ErrPocketNotFound
	}
	cloned := value
	record.DisplaySession = &cloned
	record.UpdatedAt = time.Now().UTC()
	s.pocketRuntimes[id] = clonePocketRuntimeRecord(record)
	if err := s.persistLocked(); err != nil {
		return PocketRuntimeRecord{}, err
	}
	return clonePocketRuntimeRecord(record), nil
}

func (s *Store) ListPocketRuntimes() []PocketRuntimeRecord {
	s.mu.RLock()
	defer s.mu.RUnlock()
	records := make([]PocketRuntimeRecord, 0, len(s.pocketRuntimes))
	for _, record := range s.pocketRuntimes {
		records = append(records, clonePocketRuntimeRecord(record))
	}
	sort.Slice(records, func(i, j int) bool { return records[i].ID < records[j].ID })
	return records
}

func (s *Store) GetPocketRuntime(id string) (PocketRuntimeRecord, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	record, ok := s.pocketRuntimes[id]
	if !ok {
		return PocketRuntimeRecord{}, ErrPocketNotFound
	}
	return clonePocketRuntimeRecord(record), nil
}
