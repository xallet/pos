package runtime

import (
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"
)

type observationPackagePolicy struct {
	Trust  PackageTrust
	Active bool
}

type observationSourceDecision struct {
	Detailed bool
	External bool
}

type externalRuntimeObservationPayload struct {
	Packages      []HostRuntimePackage      `json:"packages,omitempty"`
	Workers       []HostRuntimeWorker       `json:"workers,omitempty"`
	Containers    []HostRuntimeContainer    `json:"containers,omitempty"`
	Packets       []HostRuntimePacket       `json:"packets,omitempty"`
	Installations []HostRuntimeInstallation `json:"installations,omitempty"`
	Relations     []HostRuntimeRelation     `json:"relations,omitempty"`
}

type observationSourceRecords struct {
	packages      []HostRuntimePackage
	workers       []HostRuntimeWorker
	containers    []HostRuntimeContainer
	packets       []HostRuntimePacket
	installations []HostRuntimeInstallation
	relations     []HostRuntimeRelation
}

// SetObservationPackagePolicies gives the kernel the registry trust and
// active-composition view needed to evaluate detailed observation grants.
// Development composition keeps local observer Packages useful; an explicit
// composition admits only its selected Packages.
func (c *ControlPlane) SetObservationPackagePolicies(composition RuntimeComposition, manifests []PluginManifest) {
	if c == nil {
		return
	}
	policies := make(map[string]observationPackagePolicy, len(manifests))
	activeManifests := make(map[string]PluginManifest, len(manifests))
	for _, manifest := range manifests {
		id := strings.ToLower(strings.TrimSpace(manifest.ID))
		if id == "" {
			continue
		}
		policies[id] = observationPackagePolicy{Trust: manifest.EffectiveTrust(), Active: true}
		activeManifests[id] = clonePluginManifest(manifest)
	}
	c.observationPolicyMu.Lock()
	c.observationPolicies = policies
	c.observationManifests = activeManifests
	c.observationComposition = composition.Configured
	c.observationPolicyMu.Unlock()
}

// activeCompositionPackageObservations projects the selected Package set into
// the local Computer graph. These are kernel-owned facts about what is active
// on this Xallet node, not a provider's claim about arbitrary host software.
// Keeping them as ordinary Packages gives placement and graph consumers one
// vocabulary for selected and observed software.
func (c *ControlPlane) activeCompositionPackageObservations(observedAt time.Time) []HostRuntimePackage {
	if c == nil {
		return nil
	}
	c.observationPolicyMu.RLock()
	if !c.observationComposition {
		c.observationPolicyMu.RUnlock()
		return nil
	}
	manifests := make([]PluginManifest, 0, len(c.observationManifests))
	for _, manifest := range c.observationManifests {
		manifests = append(manifests, clonePluginManifest(manifest))
	}
	c.observationPolicyMu.RUnlock()
	sort.Slice(manifests, func(i, j int) bool {
		return strings.ToLower(strings.TrimSpace(manifests[i].ID)) < strings.ToLower(strings.TrimSpace(manifests[j].ID))
	})

	packages := make([]HostRuntimePackage, 0, len(manifests))
	for _, manifest := range manifests {
		id := strings.TrimSpace(manifest.ID)
		roles := manifest.EffectiveRoles()
		if id == "" || len(roles) == 0 {
			continue
		}
		capabilities := append([]string(nil), manifest.Capabilities...)
		capabilities = append(capabilities, manifest.Provides...)
		for _, role := range roles {
			for _, capability := range manifest.Capabilities {
				capability = strings.TrimSpace(capability)
				if capability == "" || strings.Contains(capability, ".") {
					continue
				}
				capabilities = append(capabilities, string(role)+"."+capability)
			}
		}
		packages = append(packages, HostRuntimePackage{
			Schema:              "xallet.runtime.package.v1",
			ID:                  id,
			Name:                manifest.Name,
			Roles:               roles,
			SourceKind:          "composition",
			Version:             manifest.Version,
			Capabilities:        uniqueSortedStrings(capabilities),
			Ownership:           "managed",
			Status:              "active",
			ObservedByPackageID: id,
			ObservedAt:          observedAt,
		})
	}
	return packages
}

func (c *ControlPlane) observationDecision(packageID, nodeID string) (observationSourceDecision, error) {
	packageID = strings.TrimSpace(packageID)
	c.observationPolicyMu.RLock()
	policy, selected := c.observationPolicies[strings.ToLower(packageID)]
	explicit := c.observationComposition
	c.observationPolicyMu.RUnlock()
	if !selected {
		if explicit {
			return observationSourceDecision{External: true}, nil
		}
		return observationSourceDecision{Detailed: true}, nil
	}
	switch policy.Trust {
	case PackageTrustUntrusted:
		return observationSourceDecision{External: true}, nil
	case PackageTrustTrusted:
		// Before an Entity exists there is no owner who can issue a durable
		// observation grant. A trusted Package selected by the local composition
		// may still provide the privacy-safe Computer inventory that makes
		// observation-only mode useful. Untrusted Packages remain quarantined.
		if _, err := c.GetEntity(); errors.Is(err, ErrControlPlaneNotConfigured) {
			return observationSourceDecision{Detailed: true}, nil
		} else if err != nil {
			return observationSourceDecision{}, err
		}
		grant, found, err := c.GetObservationGrant(packageID, nodeID)
		if err != nil {
			return observationSourceDecision{}, err
		}
		return observationSourceDecision{Detailed: found && grant.Enabled && grant.AllowDetails}, nil
	default:
		return observationSourceDecision{Detailed: true}, nil
	}
}

// filterRuntimeObservation enforces Package provenance at the kernel's final
// ingress. Observer callbacks can remain narrow and provider-neutral, while
// no caller can bypass the trust/grant policy by constructing an inventory.
func (c *ControlPlane) filterRuntimeObservation(value *HostRuntimeInventory) error {
	if value == nil {
		return nil
	}
	normalizeRuntimeObservationProvenance(value)
	groups := map[string]*observationSourceRecords{}
	groupFor := func(source string) *observationSourceRecords {
		source = strings.TrimSpace(source)
		if source == "" {
			source = localRuntimePackageID
		}
		if groups[source] == nil {
			groups[source] = &observationSourceRecords{}
		}
		return groups[source]
	}
	for _, item := range value.Packages {
		groupFor(item.ObservedByPackageID).packages = append(groupFor(item.ObservedByPackageID).packages, item)
	}
	for _, item := range value.Workers {
		groupFor(item.ObservedByPackageID).workers = append(groupFor(item.ObservedByPackageID).workers, item)
	}
	for _, item := range value.Containers {
		groupFor(item.ObservedByPackageID).containers = append(groupFor(item.ObservedByPackageID).containers, item)
	}
	for _, item := range value.Packets {
		groupFor(item.ObservedByPackageID).packets = append(groupFor(item.ObservedByPackageID).packets, item)
	}
	for _, item := range value.Installations {
		groupFor(item.ObservedByPackageID).installations = append(groupFor(item.ObservedByPackageID).installations, item)
	}
	for _, item := range value.Relations {
		groupFor(item.ObservedByPackageID).relations = append(groupFor(item.ObservedByPackageID).relations, item)
	}

	decisions := make(map[string]observationSourceDecision, len(groups))
	for source, records := range groups {
		decision, err := c.observationDecision(source, value.NodeID)
		if err != nil {
			return fmt.Errorf("evaluate observation Package %s: %w", source, err)
		}
		decisions[source] = decision
		if decision.External && value.EntityID != "" {
			if err := c.recordExternalRuntimeObservation(value.EntityID, value.NodeID, source, records, value.ObservedAt); err != nil {
				return err
			}
		}
	}

	value.Packages = filterObservedPackages(value.Packages, decisions)
	value.Workers = filterObservedWorkers(value.Workers, decisions)
	value.Containers = filterObservedContainers(value.Containers, decisions)
	value.Packets = filterObservedPackets(value.Packets, decisions)
	value.Installations = filterObservedInstallations(value.Installations, decisions)
	value.Relations = filterObservedRelations(value.Relations, decisions)
	pruneRuntimeObservationGraph(value)
	return nil
}

func filterObservedPackages(values []HostRuntimePackage, decisions map[string]observationSourceDecision) []HostRuntimePackage {
	result := make([]HostRuntimePackage, 0, len(values))
	for _, value := range values {
		decision := decisions[value.ObservedByPackageID]
		if !decision.External {
			result = append(result, value)
		}
	}
	return result
}

func filterObservedWorkers(values []HostRuntimeWorker, decisions map[string]observationSourceDecision) []HostRuntimeWorker {
	result := make([]HostRuntimeWorker, 0, len(values))
	for _, value := range values {
		decision := decisions[value.ObservedByPackageID]
		if !decision.External && decision.Detailed {
			result = append(result, value)
		}
	}
	return result
}

func filterObservedContainers(values []HostRuntimeContainer, decisions map[string]observationSourceDecision) []HostRuntimeContainer {
	result := make([]HostRuntimeContainer, 0, len(values))
	for _, value := range values {
		decision := decisions[value.ObservedByPackageID]
		if !decision.External && decision.Detailed {
			result = append(result, value)
		}
	}
	return result
}

func filterObservedPackets(values []HostRuntimePacket, decisions map[string]observationSourceDecision) []HostRuntimePacket {
	result := make([]HostRuntimePacket, 0, len(values))
	for _, value := range values {
		decision := decisions[value.ObservedByPackageID]
		if !decision.External {
			result = append(result, value)
		}
	}
	return result
}

func filterObservedInstallations(values []HostRuntimeInstallation, decisions map[string]observationSourceDecision) []HostRuntimeInstallation {
	result := make([]HostRuntimeInstallation, 0, len(values))
	for _, value := range values {
		decision := decisions[value.ObservedByPackageID]
		if !decision.External && decision.Detailed {
			result = append(result, value)
		}
	}
	return result
}

func filterObservedRelations(values []HostRuntimeRelation, decisions map[string]observationSourceDecision) []HostRuntimeRelation {
	result := make([]HostRuntimeRelation, 0, len(values))
	for _, value := range values {
		decision := decisions[value.ObservedByPackageID]
		if !decision.External && decision.Detailed {
			result = append(result, value)
		}
	}
	return result
}

func pruneRuntimeObservationGraph(value *HostRuntimeInventory) {
	packages := map[string]bool{}
	workers := map[string]bool{}
	containers := map[string]bool{}
	installations := map[string]bool{}
	packets := map[string]bool{}
	for _, item := range value.Packages {
		packages[item.ID] = true
	}
	for _, item := range value.Containers {
		if packages[item.ManagerPackageID] {
			containers[item.ID] = true
		}
	}
	for _, item := range value.Workers {
		if packages[item.PackageID] && (item.ContainerID == "" || containers[item.ContainerID]) {
			workers[item.ID] = true
		}
	}
	for _, item := range value.Installations {
		if packages[item.PackageID] {
			installations[item.ID] = true
		}
	}
	for _, item := range value.Packets {
		packets[item.ID] = true
	}
	keptWorkers := value.Workers[:0]
	for _, item := range value.Workers {
		if workers[item.ID] {
			keptWorkers = append(keptWorkers, item)
		}
	}
	value.Workers = keptWorkers
	keptContainers := value.Containers[:0]
	for _, item := range value.Containers {
		if containers[item.ID] {
			keptContainers = append(keptContainers, item)
		}
	}
	value.Containers = keptContainers
	keptInstallations := value.Installations[:0]
	for _, item := range value.Installations {
		if installations[item.ID] {
			keptInstallations = append(keptInstallations, item)
		}
	}
	value.Installations = keptInstallations
	keptRelations := value.Relations[:0]
	for _, item := range value.Relations {
		if packages[item.From] || packages[item.To] || workers[item.From] || workers[item.To] || containers[item.From] || containers[item.To] || packets[item.From] || packets[item.To] || installations[item.From] || installations[item.To] {
			keptRelations = append(keptRelations, item)
		}
	}
	value.Relations = keptRelations
}

func (c *ControlPlane) ListExternalRuntimeObservations() ([]ExternalRuntimeObservation, error) {
	return c.externalObservationRepository().ListExternalRuntimeObservations()
}

func observationRecordID(nodeID, packageID string) string {
	digest := sha256.Sum256([]byte(nodeID + "\x00" + packageID))
	return "external-observation:" + hex.EncodeToString(digest[:])
}

func (c *ControlPlane) GetObservationGrant(packageID, nodeID string) (ObservationGrant, bool, error) {
	entityID, err := c.entityID()
	if err != nil {
		return ObservationGrant{}, false, err
	}
	value, err := c.observationGrantRepository().FindObservationGrant(entityID, strings.TrimSpace(packageID), strings.TrimSpace(nodeID))
	if errors.Is(err, sql.ErrNoRows) {
		return ObservationGrant{}, false, nil
	}
	if err != nil {
		return ObservationGrant{}, false, err
	}
	return value, true, nil
}

func (c *ControlPlane) UpsertObservationGrant(input ObservationGrantInput) (ObservationGrant, error) {
	entityID, err := c.entityID()
	if err != nil {
		return ObservationGrant{}, err
	}
	input.PackageID = strings.TrimSpace(input.PackageID)
	input.NodeID = strings.TrimSpace(input.NodeID)
	if input.PackageID == "" {
		return ObservationGrant{}, errors.New("packageId is required")
	}
	if input.NodeID != "" {
		node, found := c.store.GetNode(input.NodeID)
		if !found || node.EntityID != entityID || !isRuntimePeer(node) {
			return ObservationGrant{}, errors.New("observation grant node must be a host Node in the Entity")
		}
	}
	if input.ID == "" {
		if existing, findErr := c.observationGrantRepository().FindObservationGrant(entityID, input.PackageID, input.NodeID); findErr == nil {
			input.ID = existing.ID
		} else if !errors.Is(findErr, sql.ErrNoRows) {
			return ObservationGrant{}, findErr
		}
	}
	if input.ID == "" {
		input.ID = routingID("observation-grant")
	}
	allowDetails, enabled := true, true
	if input.AllowDetails != nil {
		allowDetails = *input.AllowDetails
	}
	if input.Enabled != nil {
		enabled = *input.Enabled
	}
	now := c.now()
	value := ObservationGrant{ID: input.ID, EntityID: entityID, PackageID: input.PackageID, NodeID: input.NodeID, AllowDetails: allowDetails, Enabled: enabled, CreatedAt: now, UpdatedAt: now}
	if existing, getErr := c.observationGrantRepository().GetObservationGrant(input.ID); getErr == nil {
		value.CreatedAt = existing.CreatedAt
	} else if !errors.Is(getErr, sql.ErrNoRows) {
		return ObservationGrant{}, getErr
	}
	if err = c.observationGrantRepository().PutObservationGrant(value); err != nil {
		return ObservationGrant{}, err
	}
	c.audit(entityID, "OBSERVATION_GRANT_UPDATED", input.ID, map[string]any{"packageId": input.PackageID, "nodeId": input.NodeID, "enabled": enabled})
	return c.observationGrantRepository().GetObservationGrant(input.ID)
}

func (c *ControlPlane) ListObservationGrants() ([]ObservationGrant, error) {
	entityID, err := c.entityID()
	if err != nil {
		return nil, err
	}
	return c.observationGrantRepository().ListObservationGrants(entityID)
}

func (c *ControlPlane) recordExternalRuntimeObservation(entityID, nodeID, packageID string, records *observationSourceRecords, observedAt time.Time) error {
	payload, err := json.Marshal(externalRuntimeObservationPayload{
		Packages: records.packages, Workers: records.workers, Containers: records.containers,
		Packets: records.packets, Installations: records.installations, Relations: records.relations,
	})
	if err != nil {
		return err
	}
	now := c.now()
	return c.externalObservationRepository().PutExternalRuntimeObservation(ExternalRuntimeObservation{ID: observationRecordID(nodeID, packageID), EntityID: entityID, NodeID: nodeID, SourcePackageID: packageID, Payload: payload, ObservedAt: observedAt, UpdatedAt: now})
}
