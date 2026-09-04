package runtime

import (
	"context"
	"encoding/json"
	"time"

	httpinterface "github.com/akive/xallet/backend/interfaces/http"
)

type V1Connection = httpinterface.V1Connection
type V1Permission = httpinterface.V1Permission
type V1Capability = httpinterface.V1Capability
type V1CapabilityReason = httpinterface.V1CapabilityReason
type V1ResolutionStep = httpinterface.V1ResolutionStep
type V1CapabilityResolution = httpinterface.V1CapabilityResolution
type V1CapabilityExplanation = httpinterface.V1CapabilityExplanation
type V1ComputerDetail = httpinterface.V1ComputerDetail
type V1ComputerPackage = httpinterface.V1ComputerPackage
type V1ComputerPackets = httpinterface.V1ComputerPackets
type V1PacketCollection = httpinterface.V1PacketCollection
type V1Packet = httpinterface.V1Packet
type V1VolumePacketSummary = httpinterface.V1VolumePacketSummary
type V1NetworkPacketSummary = httpinterface.V1NetworkPacketSummary
type V1PeripheralPacketSummary = httpinterface.V1PeripheralPacketSummary
type V1SoftwarePackage = httpinterface.V1SoftwarePackage
type V1Installation = httpinterface.V1Installation
type V1SoftwareWorker = httpinterface.V1SoftwareWorker
type V1SoftwareContainer = httpinterface.V1SoftwareContainer
type V1SoftwareRelation = httpinterface.V1SoftwareRelation
type V1CompositionView = httpinterface.V1CompositionView
type V1CompositionPackageReference = httpinterface.V1CompositionPackageReference
type V1CompositionPackage = httpinterface.V1CompositionPackage
type V1Activity = httpinterface.V1Activity
type V1Operation = httpinterface.V1Operation

// The HTTP Interface Package owns V1 dispatch. Runtime keeps only the
// projection and execution helpers consumed by its public facade.

func (s *Server) runV1LoadOperation(operationID string, request httpinterface.V1ActionInput, load Manifest) {
	control, ok := s.routing()
	if !ok {
		return
	}
	_, _ = control.UpdateOperation(operationID, OperationRunning, "reconciling Load action", nil)
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Minute)
	defer cancel()
	var result any
	var err error
	switch request.Action {
	case "start":
		result, err = s.supervisor.Start(ctx, load)
	case "stop":
		result, err = s.supervisor.Stop(ctx, load)
	case "restart":
		result, err = s.supervisor.Restart(ctx, load)
	case "scale":
		var input LoadReplicaScaleInput
		_ = json.Unmarshal(request.Input, &input)
		driver, driverErr := s.supervisor.driverFor(load)
		if driverErr != nil {
			err = driverErr
		} else {
			var approval *LoadApproval
			result, approval, err = s.scaleLoadAcrossHosts(ctx, control, load, driver, input)
			if err == nil && approval != nil {
				_, _ = control.UpdateOperation(operationID, OperationRequiresApproval, "scale-down requires approval to stop one or more remote replica Loads", map[string]any{
					"replicaSet": result,
					"approval":   approval,
				})
				return
			}
		}
	case "failover":
		current, currentErr := control.GetLoadPlacement(load.ID)
		if currentErr != nil {
			err = currentErr
			break
		}
		if err = control.ValidateLoadFailover(current); err != nil {
			break
		}
		driver, driverErr := s.supervisor.driverFor(load)
		if driverErr != nil {
			err = driverErr
			break
		}
		result, err = control.PlanLoadPlacement(load, driver, LoadPlacementInput{ExcludeNodeID: current.TargetNodeID})
	}
	if err != nil {
		_, _ = control.UpdateOperation(operationID, OperationFailed, err.Error(), nil)
		return
	}
	if request.Action == "failover" {
		state, _ := s.store.Get(load.ID)
		if state.DesiredStatus == StatusRunning {
			_, _ = control.UpdateOperation(operationID, OperationRequiresApproval, "failover placement is planned; restoring a running Load needs an authorized action", map[string]any{"placement": result})
			return
		}
	}
	_, _ = control.UpdateOperation(operationID, OperationCompleted, "Load action completed", map[string]any{"result": result})
}
