package runtime

import (
	"context"
	"errors"
	"fmt"
	"strings"

	packagekernel "github.com/akive/xallet/backend/kernel"
	packageprotocol "github.com/akive/xallet/backend/protocol"
	pluginprotocol "github.com/akive/xallet/backend/protocol/plugin"
	workerprotocol "github.com/akive/xallet/backend/protocol/worker"
)

var ErrWorkerAuthorizationRequired = errors.New("Worker execution is not authorized")

var ErrWorkerBuilderUnavailable = errors.New("required Builder Package is unavailable")

func (s *Supervisor) workerPlacementIsRemote(load Manifest) bool {
	if s == nil || s.store == nil {
		return false
	}
	control := s.store.ControlPlane()
	if control == nil {
		return false
	}
	placement, err := control.GetLoadPlacement(load.ID)
	if err != nil {
		return false
	}
	identity, err := s.store.LocalIdentity()
	return err == nil && placement.TargetNodeID != "" && placement.TargetNodeID != identity.NodeID
}

// reconcileWorkerPackage keeps a Worker Package action behind the same
// desired/observed state boundary as the older process driver. The Worker
// Package owns execution; xalletd retains lifecycle state and identity.
func (s *Supervisor) reconcileWorkerPackage(ctx context.Context, load Manifest, driver *Driver, state State) {
	if s.workerPlacementIsRemote(load) {
		if state.Status == StatusRunning || state.Status == StatusStarting {
			_, _ = s.stopWorkerPackage(ctx, load, driver)
		}
		if state.DesiredStatus == StatusRunning {
			s.store.SetStatus(load.ID, StatusBlocked, "Worker is placed on another Computer; dispatch the placement explicitly")
		}
		return
	}
	decision, err := packagekernel.ReconcileWorker(s.workerReconciliationInput(load, state, state.Status == StatusRunning))
	if err != nil {
		s.store.SetStatus(load.ID, StatusFailed, "invalid Worker recovery state")
		return
	}
	switch decision.Action {
	case packagekernel.WorkerReconcileStop:
		if state.Status == StatusRunning || state.Status == StatusStarting {
			_, _ = s.stopWorkerPackage(ctx, load, driver)
		}
		return
	case packagekernel.WorkerReconcileWait:
		return
	case packagekernel.WorkerReconcileFail:
		// The Kernel has made the terminal recovery decision. Quarantine is a
		// host-owned state transition; the Worker Package is not invoked.
		s.store.Quarantine(load.ID, decision.Message)
		return
	}
	if state.Reconcile.Quarantined {
		return
	}
	if state.Status == StatusRunning {
		result, err := s.invokeWorkerPackage(ctx, load, driver, pluginprotocol.OperationObserve)
		if err != nil {
			if errors.Is(err, ErrWorkerAuthorizationRequired) {
				s.store.SetStatus(load.ID, StatusApprovalRequired, err.Error())
				return
			}
			_, _ = s.stopWorkerPackage(ctx, load, driver)
			s.scheduleRestart(load, "Worker observation failed")
			return
		}
		if result.Status != "" && !workerResultReady(result) {
			_, _ = s.stopWorkerPackage(ctx, load, driver)
			s.scheduleRestart(load, "Worker is not ready")
		}
		return
	}
	if decision.Action != packagekernel.WorkerReconcileStart && decision.Action != packagekernel.WorkerReconcileRestart {
		return
	}
	_, _ = s.startWorkerPackage(ctx, load, driver)
}

func (s *Supervisor) startWorkerPackage(ctx context.Context, load Manifest, driver *Driver) (State, error) {
	return s.startWorkerPackageWithAuthorization(ctx, load, driver, nil)
}

func (s *Supervisor) startWorkerPackageWithAuthorization(
	ctx context.Context,
	load Manifest,
	driver *Driver,
	authorizationOverride *packageprotocol.AuthorizationContext,
) (State, error) {
	if err := s.ensureWorkerBuilderRequirements(load); err != nil {
		return s.store.SetStatus(load.ID, StatusBlocked, err.Error()), err
	}
	s.store.SetStatus(load.ID, StatusStarting, "starting Worker Package")
	result, err := s.invokeWorkerPackageWithAuthorization(ctx, load, driver, pluginprotocol.OperationApply, authorizationOverride)
	if err != nil {
		if errors.Is(err, ErrWorkerAuthorizationRequired) {
			return s.store.SetStatus(load.ID, StatusApprovalRequired, err.Error()), err
		}
		if errors.Is(err, ErrHostCapabilityBrokerUnavailable) || errors.Is(err, ErrHostCapabilityDenied) {
			return s.store.SetStatus(load.ID, StatusBlocked, err.Error()), err
		}
		state := s.scheduleRestart(load, "Worker Package failed: "+err.Error())
		return state, err
	}
	message := strings.TrimSpace(result.Message)
	if message == "" {
		message = "Worker Package completed"
	}
	if workerResultRunning(result) {
		s.store.ResetRestart(load.ID)
		return s.store.SetStatus(load.ID, StatusRunning, message), nil
	}
	// A one-shot Worker action is complete, so it must not be repeated by the
	// next reconciliation pass. Long-running Worker Packages return running.
	s.store.SetDesiredStatus(load.ID, StatusStopped)
	s.store.ResetRestart(load.ID)
	return s.store.SetStatus(load.ID, StatusStopped, message), nil
}

func (s *Supervisor) ensureWorkerBuilderRequirements(load Manifest) error {
	_, err := s.workerBuilderPackageID(load)
	return err
}

// workerBuilderPackageID resolves the exact Builder Package that satisfies a
// Worker Load. Admission must carry this identity forward; checking that some
// Builder exists is not enough for a composable Worker boundary.
func (s *Supervisor) workerBuilderPackageID(load Manifest) (string, error) {
	requirements, err := builderRequirementsForCapabilities(load.Capabilities)
	if err != nil {
		return "", fmt.Errorf("%w: %v", ErrWorkerBuilderUnavailable, err)
	}
	if len(requirements) == 0 || s == nil || s.store == nil {
		return "", nil
	}
	control := s.store.ControlPlane()
	if control == nil {
		return "", nil
	}
	state, err := control.BuilderRequirementsRuntime(requirements)
	if err != nil {
		return "", fmt.Errorf("%w: %v", ErrWorkerBuilderUnavailable, err)
	}
	if state.Status != "ready" {
		message := strings.TrimSpace(state.Message)
		if message == "" {
			message = "required Builder Package is unavailable"
		}
		return "", fmt.Errorf("%w: %s", ErrWorkerBuilderUnavailable, message)
	}
	if state.Selected == nil || strings.TrimSpace(state.Selected.PackageID) == "" {
		return "", fmt.Errorf("%w: Builder resolution returned no selected Package", ErrWorkerBuilderUnavailable)
	}
	return state.Selected.PackageID, nil
}

func (s *Supervisor) stopWorkerPackage(ctx context.Context, load Manifest, driver *Driver) (State, error) {
	result, err := s.invokeWorkerPackage(ctx, load, driver, pluginprotocol.OperationRemove)
	if err != nil {
		return s.store.SetStatus(load.ID, StatusFailed, err.Error()), err
	}
	message := strings.TrimSpace(result.Message)
	if message == "" {
		message = "Worker Package stopped"
	}
	return s.store.SetStatus(load.ID, StatusStopped, message), nil
}

func (s *Supervisor) invokeWorkerPackage(ctx context.Context, load Manifest, driver *Driver, operation string) (pluginprotocol.Result, error) {
	return s.invokeWorkerPackageWithAuthorization(ctx, load, driver, operation, nil)
}

func (s *Supervisor) invokeWorkerPackageWithAuthorization(
	ctx context.Context,
	load Manifest,
	driver *Driver,
	operation string,
	authorizationOverride *packageprotocol.AuthorizationContext,
) (pluginprotocol.Result, error) {
	return s.invokeWorkerPackageWithAuthorizationAndCheckpoint(ctx, load, driver, operation, authorizationOverride, nil)
}

func (s *Supervisor) invokeWorkerPackageWithAuthorizationAndCheckpoint(
	ctx context.Context,
	load Manifest,
	driver *Driver,
	operation string,
	authorizationOverride *packageprotocol.AuthorizationContext,
	checkpoint *packageprotocol.WorkerCheckpoint,
) (pluginprotocol.Result, error) {
	if s.plugins == nil {
		return pluginprotocol.Result{}, fmt.Errorf("Worker Package %q is not installed", driver.Package)
	}
	worker, found := s.resolveExecutionPlugin(driver.Package, "", driver.PluginVersion, PackageRoleWorker)
	if !found || worker == nil {
		return pluginprotocol.Result{}, fmt.Errorf("Worker Package %q is not installed", driver.Package)
	}
	invoker, ok := worker.(PluginInvoker)
	if !ok {
		return pluginprotocol.Result{}, fmt.Errorf("Worker Package %q does not support lifecycle invocations", driver.Package)
	}
	if !containsPluginKind(worker.Descriptor().Kinds, pluginprotocol.KindWorker) {
		return pluginprotocol.Result{}, errors.New("selected Package is not a Worker Package")
	}
	builderPackageID, builderErr := s.workerBuilderPackageID(load)
	if builderErr != nil && operation != pluginprotocol.OperationRemove {
		return pluginprotocol.Result{}, builderErr
	}
	pocketID, item, _ := s.store.loadPocketContext(load.ID)
	approvalID := strings.TrimSpace(item.Approval)
	identity, identityErr := s.store.LocalIdentity()
	if identityErr != nil {
		return pluginprotocol.Result{}, identityErr
	}
	workerID := strings.TrimSpace(load.WorkerID)
	if workerID == "" {
		workerID = s.store.WorkerIDForLoad(load.ID)
	}
	workerCapability := "worker." + strings.TrimSpace(operation)
	hostCapabilities := workerHostCapabilities(worker.Descriptor(), operation)
	authorizationRequestID := load.ID + ":" + operation
	authorizationRequest := packageprotocol.AuthorizationRequest{
		Protocol:  packageprotocol.AuthorizationProtocolVersion,
		RequestID: authorizationRequestID,
		Action:    operation, Capability: workerCapability,
		PackageID: driver.Package, NodeID: identity.NodeID,
		WorkerID: workerID, BuilderPackageID: builderPackageID,
		PocketID: pocketID, ItemID: load.ItemID, ApprovalID: approvalID,
		CapabilityContext: uniqueSortedStrings(append(append([]string(nil), load.Capabilities...), hostCapabilities...)),
	}
	decision := packageprotocol.AuthorizationDecisionRecord{
		Protocol:  packageprotocol.AuthorizationProtocolVersion,
		RequestID: authorizationRequest.RequestID,
		Decision:  packageprotocol.AuthorizationNotRequired,
		Reason:    "Worker observation or removal does not require a new approval",
	}
	if operation == pluginprotocol.OperationApply || operation == pluginprotocol.OperationUpdate {
		if approvalID == "" {
			decision.Decision = packageprotocol.AuthorizationPending
			decision.Reason = "Worker execution requires an approval"
		} else {
			decision.Decision = packageprotocol.AuthorizationApproved
			decision.Reason = "approval reference supplied by the kernel host"
		}
	}
	decisionForAdmission := decision
	if authorizationOverride != nil {
		if err := authorizationOverride.Validate(); err != nil {
			return pluginprotocol.Result{}, err
		}
		if authorizationOverride.Action != authorizationRequest.Action ||
			authorizationOverride.Capability != authorizationRequest.Capability ||
			authorizationOverride.PackageID != authorizationRequest.PackageID ||
			(authorizationOverride.NodeID != "" && authorizationOverride.NodeID != authorizationRequest.NodeID) ||
			(authorizationOverride.BuilderPackageID != "" && authorizationOverride.BuilderPackageID != authorizationRequest.BuilderPackageID) {
			return pluginprotocol.Result{}, errors.New("Worker authorization does not match the resolved Package action")
		}
		approvalID = strings.TrimSpace(authorizationOverride.ApprovalID)
		decisionForAdmission = packageprotocol.AuthorizationDecisionRecord{
			Protocol:   packageprotocol.AuthorizationProtocolVersion,
			RequestID:  authorizationRequestID,
			Decision:   authorizationOverride.Decision,
			GrantID:    authorizationOverride.GrantID,
			ApprovalID: authorizationOverride.ApprovalID,
			Reason:     authorizationOverride.Reason,
			ExpiresAt:  authorizationOverride.ExpiresAt,
		}
	}
	resolutionCandidate := workerResolutionCandidate(worker, driver.Package, identity.NodeID, operation, builderPackageID)
	// An explicit composition is represented in the Computer Package graph.
	// When the selected Worker is present there, use that graph record as the
	// kernel candidate so invocation cannot silently drift from the observed
	// Package/version on this Computer. Development mode keeps the descriptor
	// candidate for bootstrapping before an inventory has been published.
	if control := s.store.ControlPlane(); control != nil {
		if inventory, inventoryErr := control.GetHostRuntimeInventory(identity.NodeID); inventoryErr == nil {
			for _, observed := range inventory.Packages {
				if !strings.EqualFold(strings.TrimSpace(observed.ID), strings.TrimSpace(driver.Package)) || observed.SourceKind != "composition" {
					continue
				}
				resolutionCandidate = workerGraphResolutionCandidate(observed, identity.NodeID, builderPackageID)
				break
			}
		}
	}
	admission, admissionErr := packagekernel.AdmitExecution(
		packagekernel.ExecutionAdmissionRequest{
			ID: authorizationRequestID, Capability: workerCapability, Action: operation,
			PackageID: driver.Package, NodeID: identity.NodeID, WorkerID: workerID,
			BuilderPackageID: builderPackageID,
			PocketID:         pocketID, ItemID: load.ItemID, ApprovalID: approvalID,
			CapabilityContext: append([]string(nil), authorizationRequest.CapabilityContext...),
		},
		[]packagekernel.ResolutionCandidate{resolutionCandidate},
		decisionForAdmission,
	)
	if admissionErr != nil {
		return pluginprotocol.Result{}, admissionErr
	}
	if admission.Resolution.Status != packagekernel.ResolutionResolved {
		s.recordExecutionAdmission("WORKER", load.ID, operation, workerCapability, admission)
		return pluginprotocol.Result{}, fmt.Errorf("Worker Package %q cannot satisfy %s", driver.Package, workerCapability)
	}
	authorization := admission.Authorization
	s.recordExecutionAdmission("WORKER", load.ID, operation, workerCapability, admission)
	if (operation == pluginprotocol.OperationApply || operation == pluginprotocol.OperationUpdate) && !admission.Allowed {
		return pluginprotocol.Result{}, ErrWorkerAuthorizationRequired
	}
	hostDecisions, err := s.enforceWorkerHostCapabilities(ctx, load, driver, driver.Package, authorization, hostCapabilities)
	if err != nil {
		return pluginprotocol.Result{}, err
	}
	// Keep the selected Builder attached to the durable Worker projection. A
	// subsequent Computer inventory can then explain the active composition
	// from state, even after the Package request has completed.
	s.store.SetBuilderPackageID(load.ID, authorization.BuilderPackageID)
	result, invokeErr := invoker.Invoke(ctx, PluginInvocation{
		Operation: operation, Kind: pluginprotocol.KindWorker, Load: load, Driver: driver,
		PocketID: pocketID, ItemID: load.ItemID, PackageID: driver.Package, TargetPackageID: driver.TargetPackage, NodeID: authorization.NodeID,
		WorkerID: authorization.WorkerID, BuilderPackageID: authorization.BuilderPackageID, ApprovalID: approvalID,
		CapabilityContext: append([]string(nil), authorization.CapabilityContext...), Authorization: &authorization,
		HostDecisions: hostDecisions,
		Checkpoint:    checkpoint,
	})
	s.publishWorkerEvents(load, result)
	return result, invokeErr
}

func workerResolutionCandidate(worker Plugin, packageID, nodeID, operation, builderPackageID string) packagekernel.ResolutionCandidate {
	candidate := packageResolutionCandidate(worker, packageID, nodeID, operation, packageprotocol.RoleWorker)
	candidate.BuilderPackageID = builderPackageID
	return candidate
}

func workerGraphResolutionCandidate(pkg HostRuntimePackage, nodeID, builderPackageID string) packagekernel.ResolutionCandidate {
	roles := make([]packageprotocol.Role, 0, len(pkg.Roles))
	for _, role := range pkg.Roles {
		roles = append(roles, packageprotocol.Role(role))
	}
	status := strings.TrimSpace(pkg.Status)
	if status == "" {
		status = "available"
	}
	return packagekernel.ResolutionCandidate{
		PackageID: pkg.ID, PackageRoles: roles, NodeID: nodeID,
		BuilderPackageID: builderPackageID,
		Capabilities:     append([]string(nil), pkg.Capabilities...),
		Status:           status, Health: "healthy", Trust: "local",
	}
}

// publishWorkerEvents is the kernel-side half of the Worker event boundary.
// The Package emits only typed work facts; xalletd supplies placement and
// durable Entity context before persisting them.
func (s *Supervisor) publishWorkerEvents(load Manifest, result pluginprotocol.Result) {
	if s == nil || s.store == nil || len(result.Events) == 0 {
		return
	}
	control := s.store.ControlPlane()
	if control == nil {
		return
	}
	identity, err := s.store.LocalIdentity()
	if err != nil {
		return
	}
	workerID := strings.TrimSpace(load.WorkerID)
	if workerID == "" {
		workerID = s.store.WorkerIDForLoad(load.ID)
	}
	events := make([]workerprotocol.Event, 0, len(result.Events))
	for _, event := range result.Events {
		if event.LoadID == "" {
			event.LoadID = load.ID
		}
		if event.WorkerID == "" {
			event.WorkerID = workerID
		}
		events = append(events, event)
	}
	_ = control.PublishWorkerEvents(identity.NodeID, events)
}

func (s *Supervisor) exportWorkerCheckpoint(
	ctx context.Context,
	load Manifest,
	driver *Driver,
	authorization *packageprotocol.AuthorizationContext,
) (*packageprotocol.WorkerCheckpoint, error) {
	result, err := s.invokeWorkerPackageWithAuthorizationAndCheckpoint(ctx, load, driver, pluginprotocol.OperationCheckpointExport, authorization, nil)
	if err != nil {
		return nil, err
	}
	if result.Checkpoint == nil {
		return nil, errors.New("Worker Package did not return a checkpoint")
	}
	if err := result.Checkpoint.Validate(); err != nil {
		return nil, err
	}
	return packageprotocol.CloneWorkerCheckpoint(result.Checkpoint), nil
}

func (s *Supervisor) importWorkerCheckpoint(
	ctx context.Context,
	load Manifest,
	driver *Driver,
	checkpoint *packageprotocol.WorkerCheckpoint,
	authorization *packageprotocol.AuthorizationContext,
) error {
	if checkpoint == nil {
		return errors.New("Worker checkpoint is required for import")
	}
	if err := checkpoint.Validate(); err != nil {
		return err
	}
	_, err := s.invokeWorkerPackageWithAuthorizationAndCheckpoint(ctx, load, driver, pluginprotocol.OperationCheckpointImport, authorization, checkpoint)
	return err
}

func workerResultRunning(result pluginprotocol.Result) bool {
	return strings.EqualFold(strings.TrimSpace(result.Status), string(StatusRunning)) || strings.EqualFold(strings.TrimSpace(result.Status), string(StatusStarting))
}

func workerResultReady(result pluginprotocol.Result) bool {
	status := strings.ToLower(strings.TrimSpace(result.Status))
	return status == "" || status == "ready" || status == "running" || status == "healthy" || status == "available"
}
