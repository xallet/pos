package runtime

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	packagekernel "github.com/akive/xallet/backend/kernel"
	packageprotocol "github.com/akive/xallet/backend/protocol"
	activationprotocol "github.com/akive/xallet/backend/protocol/activation"
	hostprotocol "github.com/akive/xallet/backend/protocol/host"
	pluginprotocol "github.com/akive/xallet/backend/protocol/plugin"
)

type packageActivationProvider struct {
	manifest    PluginManifest
	invoker     PluginInvoker
	observation activationprotocol.Observation
}

type pocketActivationResult struct {
	Attempted        bool
	Ready            bool
	RequiresApproval bool
	Message          string
}

// ensurePocketContainerRuntimeReady gives an installed Manager Package one
// opportunity to make a missing OCI runtime ready. Provider names, commands,
// and platform details remain in declarative Package definitions and their
// process; the kernel sees only capabilities, a normalized observation, and
// a bounded activation plan.
func (s *Supervisor) ensurePocketContainerRuntimeReady(ctx context.Context, pocket PocketRecord, spec PocketSpec) pocketActivationResult {
	engineID, item, needed := missingPocketEngine(spec, pocket.Items, s.engineInventory(ctx))
	if !needed {
		return pocketActivationResult{}
	}
	identity, err := s.store.LocalIdentity()
	if err != nil {
		return pocketActivationResult{Attempted: true, Message: "local Computer identity is unavailable"}
	}
	var providers []packageActivationProvider
	for _, candidate := range pocketActivationEngineCandidates(spec, item.ID, engineID) {
		candidateProviders := s.packageActivationProviders(ctx, identity.NodeID, candidate, pocket.PocketID, item.ID)
		if len(candidateProviders) == 0 {
			continue
		}
		engineID = candidate
		providers = candidateProviders
		break
	}
	if len(providers) == 0 {
		return pocketActivationResult{}
	}
	provider := providers[0]
	if provider.observation.Ready {
		if operation := s.findPackageActivationOperation(provider.manifest.ID, pocket.PocketID, item.ID); operation != nil {
			s.finishPackageActivationOperation(operation, OperationCompleted, "provider runtime service became ready; no activation action was needed", map[string]any{
				"packageId": provider.manifest.ID, "runtimeId": engineID, "ready": true,
			})
		}
		s.refreshRuntimeInventoryAfterActivation(ctx)
		return pocketActivationResult{Attempted: true, Ready: true, Message: provider.observation.Message}
	}

	activationID := packageActivationLoadID(pocket.PocketID, item.ID, provider.manifest.ID)
	operation := s.packageActivationOperation(provider.manifest.ID, pocket.PocketID, item.ID)
	plan, err := s.planPackageActivation(ctx, provider, identity.NodeID, engineID, pocket, item, activationID)
	if err != nil {
		s.finishPackageActivationOperation(operation, OperationBlocked, "provider activation could not be planned", nil)
		return pocketActivationResult{Attempted: true, Message: "provider activation could not be planned"}
	}
	if operation != nil && operation.Status == OperationRunning {
		timeoutSeconds := plan.TimeoutSec
		if timeoutSeconds <= 0 {
			timeoutSeconds = 90
		}
		if s.now().Sub(operation.UpdatedAt) < time.Duration(timeoutSeconds)*time.Second {
			return pocketActivationResult{Attempted: true, Message: "provider runtime service is still starting"}
		}
		s.finishPackageActivationOperation(operation, OperationFailed, "provider runtime service did not become ready before the activation deadline", nil)
		operation = s.packageActivationOperation(provider.manifest.ID, pocket.PocketID, item.ID)
	}

	approvalID := strings.TrimSpace(item.Approval)
	decision := packageprotocol.AuthorizationDecisionRecord{
		Protocol: packageprotocol.AuthorizationProtocolVersion, RequestID: activationID,
		Decision: packageprotocol.AuthorizationPending, Reason: "starting an installed environment Manager requires approval",
	}
	if approvalID != "" {
		decision.Decision = packageprotocol.AuthorizationApproved
		decision.ApprovalID = approvalID
		decision.Reason = "Pocket approval reference supplied by the kernel host"
	}
	workerID := "worker:activation:" + safePackageActivationID(provider.manifest.ID) + ":" + identity.NodeID
	capabilities := uniqueSortedStrings([]string{
		"runtime.oci", "runtime.oci." + string(engineID), string(hostprotocol.CapabilityProcessSpawn),
	})
	admission, err := packagekernel.AdmitExecution(
		packagekernel.ExecutionAdmissionRequest{
			ID: activationID, Capability: "manager.apply", Action: pluginprotocol.OperationApply,
			PackageID: provider.manifest.ID, NodeID: identity.NodeID, WorkerID: workerID,
			PocketID: pocket.PocketID, ItemID: item.ID, ApprovalID: approvalID,
			CapabilityContext: capabilities,
		},
		[]packagekernel.ResolutionCandidate{packageResolutionCandidate(provider.invoker, provider.manifest.ID, identity.NodeID, pluginprotocol.OperationApply, packageprotocol.RoleManager)},
		decision,
	)
	if err != nil || admission.Resolution.Status != packagekernel.ResolutionResolved {
		s.finishPackageActivationOperation(operation, OperationBlocked, "provider activation admission failed", nil)
		return pocketActivationResult{Attempted: true, Message: "provider activation admission failed"}
	}
	s.recordExecutionAdmission("MANAGER_ACTIVATION", activationID, pluginprotocol.OperationApply, "manager.apply", admission)
	if !admission.Allowed {
		message := "starting " + activationProviderName(provider.manifest) + " requires approval"
		s.finishPackageActivationOperation(operation, OperationRequiresApproval, message, map[string]any{
			"packageId": provider.manifest.ID, "runtimeId": engineID, "pocketId": pocket.PocketID, "itemId": item.ID,
		})
		return pocketActivationResult{Attempted: true, RequiresApproval: true, Message: message}
	}

	s.finishPackageActivationOperation(operation, OperationRunning, "starting provider runtime service", nil)
	load := Manifest{ID: activationID, ItemID: item.ID, ServiceID: provider.manifest.ID}
	hostDecisions, err := s.enforcePackageHostCapabilities(
		ctx, load, provider.manifest.ID, admission.Authorization,
		[]string{string(hostprotocol.CapabilityProcessSpawn)}, &plan.Process,
	)
	if err != nil {
		s.finishPackageActivationOperation(operation, OperationBlocked, err.Error(), nil)
		return pocketActivationResult{Attempted: true, Message: err.Error()}
	}
	input := activationprotocol.Request{
		Protocol: activationprotocol.Version, RequestID: activationID,
		Operation: activationprotocol.OperationActivate, Capability: "runtime.oci", RuntimeID: string(engineID),
	}
	payload, err := json.Marshal(input)
	if err != nil {
		s.finishPackageActivationOperation(operation, OperationFailed, "provider activation request could not be encoded", nil)
		return pocketActivationResult{Attempted: true, Message: "provider activation request could not be encoded"}
	}
	result, err := provider.invoker.Invoke(ctx, PluginInvocation{
		Operation: pluginprotocol.OperationApply, Kind: pluginprotocol.KindManager,
		Load: load, PocketID: pocket.PocketID, ItemID: item.ID, PackageID: provider.manifest.ID,
		NodeID: identity.NodeID, WorkerID: workerID, ApprovalID: approvalID,
		CapabilityContext: capabilities, Authorization: &admission.Authorization,
		HostDecisions: hostDecisions, Intent: payload,
	})
	if err != nil {
		s.finishPackageActivationOperation(operation, OperationFailed, "provider runtime service could not be started", nil)
		return pocketActivationResult{Attempted: true, Message: "provider runtime service could not be started"}
	}
	response, err := decodePackageActivationResponse(input, result)
	if err != nil {
		s.finishPackageActivationOperation(operation, OperationFailed, "provider returned an invalid activation observation", nil)
		return pocketActivationResult{Attempted: true, Message: "provider returned an invalid activation observation"}
	}
	if !response.Observation.Ready {
		message := firstNonEmpty(response.Observation.Message, "provider runtime service did not become ready")
		if response.Observation.Status == activationprotocol.StatusActivating {
			s.finishPackageActivationOperation(operation, OperationRunning, message, map[string]any{"packageId": provider.manifest.ID, "runtimeId": engineID})
			return pocketActivationResult{Attempted: true, Message: message}
		}
		s.finishPackageActivationOperation(operation, OperationFailed, message, map[string]any{"packageId": provider.manifest.ID, "runtimeId": engineID})
		return pocketActivationResult{Attempted: true, Message: message}
	}
	s.refreshRuntimeInventoryAfterActivation(ctx)
	s.finishPackageActivationOperation(operation, OperationCompleted, response.Observation.Message, map[string]any{
		"packageId": provider.manifest.ID, "runtimeId": engineID, "ready": true,
	})
	return pocketActivationResult{Attempted: true, Ready: true, Message: response.Observation.Message}
}

func (s *Supervisor) packageActivationProviders(ctx context.Context, nodeID string, engineID EngineID, pocketID, itemID string) []packageActivationProvider {
	if s == nil || s.plugins == nil {
		return nil
	}
	s.packageSelectionMu.RLock()
	manifests := pluginManifestMapValues(s.activePluginManifests)
	s.packageSelectionMu.RUnlock()
	capability := "runtime.oci." + string(engineID)
	providers := make([]packageActivationProvider, 0)
	for _, manifest := range manifests {
		if !packagePlatformCompatible(manifest.Platforms) || !manifestProvides(manifest, "package.activation") || !manifestProvides(manifest, capability) || !packageRolePresent(manifest.EffectiveRoles(), PackageRoleManager) {
			continue
		}
		plugin, found := s.plugins.GetVersion(manifest.ID, manifest.Version)
		invoker, ok := plugin.(PluginInvoker)
		if !found || !ok {
			continue
		}
		activationID := packageActivationLoadID(pocketID, itemID, manifest.ID)
		input := activationprotocol.Request{
			Protocol: activationprotocol.Version, RequestID: activationID,
			Operation: activationprotocol.OperationObserve, Capability: "runtime.oci", RuntimeID: string(engineID),
		}
		payload, err := json.Marshal(input)
		if err != nil {
			continue
		}
		invocation, err := admitPackageInvocation(PluginInvocation{
			Operation: pluginprotocol.OperationObserve, Kind: pluginprotocol.KindManager,
			Load:     Manifest{ID: activationID, ItemID: itemID, ServiceID: manifest.ID},
			PocketID: pocketID, ItemID: itemID, PackageID: manifest.ID, NodeID: nodeID,
			CapabilityContext: []string{"runtime.oci", capability}, Intent: payload,
		}, invoker, packageprotocol.RoleManager)
		if err != nil {
			continue
		}
		result, err := invoker.Invoke(ctx, invocation)
		if err != nil {
			continue
		}
		response, err := decodePackageActivationResponse(input, result)
		if err != nil || !response.Observation.Installed {
			continue
		}
		providers = append(providers, packageActivationProvider{manifest: manifest, invoker: invoker, observation: response.Observation})
	}
	sort.Slice(providers, func(i, j int) bool {
		if providers[i].observation.Ready != providers[j].observation.Ready {
			return providers[i].observation.Ready
		}
		if providers[i].observation.Priority != providers[j].observation.Priority {
			return providers[i].observation.Priority > providers[j].observation.Priority
		}
		return providers[i].manifest.ID < providers[j].manifest.ID
	})
	return providers
}

func (s *Supervisor) planPackageActivation(ctx context.Context, provider packageActivationProvider, nodeID string, engineID EngineID, pocket PocketRecord, item PocketItem, activationID string) (activationprotocol.Plan, error) {
	input := activationprotocol.Request{
		Protocol: activationprotocol.Version, RequestID: activationID,
		Operation: activationprotocol.OperationPlan, Capability: "runtime.oci", RuntimeID: string(engineID),
	}
	payload, err := json.Marshal(input)
	if err != nil {
		return activationprotocol.Plan{}, err
	}
	invocation, err := admitPackageInvocation(PluginInvocation{
		Operation: pluginprotocol.OperationPlan, Kind: pluginprotocol.KindManager,
		Load:     Manifest{ID: activationID, ItemID: item.ID, ServiceID: provider.manifest.ID},
		PocketID: pocket.PocketID, ItemID: item.ID, PackageID: provider.manifest.ID, NodeID: nodeID,
		CapabilityContext: []string{"runtime.oci", "runtime.oci." + string(engineID)}, Intent: payload,
	}, provider.invoker, packageprotocol.RoleManager)
	if err != nil {
		return activationprotocol.Plan{}, err
	}
	result, err := provider.invoker.Invoke(ctx, invocation)
	if err != nil {
		return activationprotocol.Plan{}, err
	}
	response, err := decodePackageActivationResponse(input, result)
	if err != nil {
		return activationprotocol.Plan{}, err
	}
	if response.Plan == nil {
		return activationprotocol.Plan{}, errors.New("Package activation provider returned no plan")
	}
	return *response.Plan, nil
}

func decodePackageActivationResponse(request activationprotocol.Request, result pluginprotocol.Result) (activationprotocol.Response, error) {
	var response activationprotocol.Response
	if err := json.Unmarshal(result.Payload, &response); err != nil {
		return response, err
	}
	if err := response.Validate(request); err != nil {
		return response, err
	}
	return response, nil
}

func missingPocketEngine(spec PocketSpec, items []PocketItem, inventories []EngineInventory) (EngineID, PocketItem, bool) {
	available := map[EngineID]bool{}
	for _, inventory := range inventories {
		if engineReadyForPlacement(inventory) {
			available[inventory.EngineID] = true
		}
	}
	ids := sortedItemIDs(spec.Items)
	for _, id := range ids {
		candidate := spec.Items[id]
		if candidate.Extension.Engine.Pin != "" && !available[candidate.Extension.Engine.Pin] {
			return candidate.Extension.Engine.Pin, pocketItemByID(items, id), true
		}
	}
	if len(available) > 0 {
		return "", PocketItem{}, false
	}
	for _, id := range ids {
		candidate := spec.Items[id]
		for _, preferred := range candidate.Extension.Engine.Prefer {
			if !containsEngine(candidate.Extension.Engine.Avoid, preferred) {
				return preferred, pocketItemByID(items, id), true
			}
		}
	}
	if len(ids) == 0 {
		return "", PocketItem{}, false
	}
	item := pocketItemByID(items, ids[0])
	for _, engineID := range []EngineID{EngineDocker, EnginePodman, EngineAppleContainer} {
		if !containsEngine(spec.Items[ids[0]].Extension.Engine.Avoid, engineID) {
			return engineID, item, true
		}
	}
	return "", PocketItem{}, false
}

func pocketActivationEngineCandidates(spec PocketSpec, itemID string, first EngineID) []EngineID {
	item, found := spec.Items[itemID]
	if !found {
		return []EngineID{first}
	}
	if item.Extension.Engine.Pin != "" {
		return []EngineID{item.Extension.Engine.Pin}
	}
	ordered := make([]EngineID, 0, len(item.Extension.Engine.Prefer)+3)
	appendEngine := func(engineID EngineID) {
		if engineID == "" || containsEngine(item.Extension.Engine.Avoid, engineID) || containsEngine(ordered, engineID) {
			return
		}
		ordered = append(ordered, engineID)
	}
	appendEngine(first)
	for _, preferred := range item.Extension.Engine.Prefer {
		appendEngine(preferred)
	}
	for _, engineID := range []EngineID{EngineDocker, EnginePodman, EngineAppleContainer} {
		appendEngine(engineID)
	}
	return ordered
}

func pocketItemByID(items []PocketItem, id string) PocketItem {
	for _, item := range items {
		if item.ID == id {
			return item
		}
	}
	return PocketItem{ID: id}
}

func packageActivationLoadID(pocketID, itemID, providerID string) string {
	return "activation:" + safePackageActivationID(pocketID) + ":" + safePackageActivationID(itemID) + ":" + safePackageActivationID(providerID)
}

func safePackageActivationID(value string) string {
	value = strings.ToLower(strings.TrimSpace(value))
	return strings.Map(func(character rune) rune {
		switch {
		case character >= 'a' && character <= 'z', character >= '0' && character <= '9', character == '-', character == '_':
			return character
		default:
			return '-'
		}
	}, value)
}

func activationProviderName(manifest PluginManifest) string {
	return firstNonEmpty(manifest.Name, manifest.ID, "provider runtime")
}

func (s *Supervisor) refreshRuntimeInventoryAfterActivation(ctx context.Context) {
	if s == nil || s.store == nil {
		return
	}
	inventories := s.ProbeEngineInventory(ctx)
	if control := s.store.ControlPlane(); control != nil {
		_, _ = control.PublishLocalRuntimeInventoryContext(ctx, inventories)
	}
	s.lastComputerRefresh = s.now()
}

func (s *Supervisor) packageActivationOperation(packageID, pocketID, itemID string) *Operation {
	if s == nil || s.store == nil || s.store.ControlPlane() == nil {
		return nil
	}
	control := s.store.ControlPlane()
	subject := "pocket:" + pocketID + "/item:" + itemID + "/package:" + packageID
	if operation := s.findPackageActivationOperation(packageID, pocketID, itemID); operation != nil {
		return operation
	}
	operation, err := control.CreateOperation("package.activation", subject)
	if err != nil {
		return nil
	}
	return &operation
}

func (s *Supervisor) findPackageActivationOperation(packageID, pocketID, itemID string) *Operation {
	if s == nil || s.store == nil || s.store.ControlPlane() == nil {
		return nil
	}
	control := s.store.ControlPlane()
	subject := "pocket:" + pocketID + "/item:" + itemID + "/package:" + packageID
	if operations, err := control.ListOperations(100); err == nil {
		for index := range operations {
			operation := operations[index]
			if operation.Kind == "package.activation" && operation.Subject == subject &&
				(operation.Status == OperationAccepted || operation.Status == OperationRunning || operation.Status == OperationRequiresApproval) {
				return &operation
			}
		}
	}
	return nil
}

func (s *Supervisor) finishPackageActivationOperation(operation *Operation, status OperationStatus, message string, result map[string]any) {
	if operation == nil || s == nil || s.store == nil || s.store.ControlPlane() == nil {
		return
	}
	updated, err := s.store.ControlPlane().UpdateOperation(operation.ID, status, message, result)
	if err == nil {
		*operation = updated
	}
}

func (s *Supervisor) setPocketActivationState(pocket PocketRecord, result pocketActivationResult) {
	if !result.Attempted {
		return
	}
	status := StatusBlocked
	if result.RequiresApproval {
		status = StatusApprovalRequired
	}
	for _, item := range pocket.Items {
		if item.Kind != PocketItemContainer {
			continue
		}
		_, _ = s.store.SetPocketItemContainerRuntime(pocket.PocketID, item.ID, PocketContainerRuntime{
			Status: string(status), Message: result.Message,
		})
	}
}

func formatPackageActivationFailure(result pocketActivationResult, original error) string {
	if strings.TrimSpace(result.Message) != "" {
		return result.Message
	}
	return fmt.Sprintf("container execution is blocked: %v", original)
}
