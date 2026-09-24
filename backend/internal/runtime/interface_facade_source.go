package runtime

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	httpinterface "github.com/akive/xallet/backend/interfaces/http"
	interfaceprotocol "github.com/akive/xallet/backend/protocol/interface"
	pluginprotocol "github.com/akive/xallet/backend/protocol/plugin"
)

// handleInterfaceFacadeRequest is the host side of the external Interface
// Package boundary. It dispatches only named public facade methods; the
// package never receives a Server, Store, provider, or engine handle.
func (s *Server) handleInterfaceFacadeRequest(ctx context.Context, request pluginprotocol.Request) pluginprotocol.Response {
	if request.Operation != pluginprotocol.OperationInterfaceFacadeCall || request.Surface != pluginprotocol.SurfaceInterface {
		return pluginprotocol.ErrorResponse(request, errors.New("invalid Interface facade operation"))
	}
	var call interfaceprotocol.FacadeCall
	if err := json.Unmarshal(request.Intent, &call); err != nil {
		return pluginprotocol.ErrorResponse(request, fmt.Errorf("decode Interface facade call: %w", err))
	}
	if err := call.Validate(); err != nil {
		return pluginprotocol.ErrorResponse(request, err)
	}
	if !strings.EqualFold(call.InterfaceID, request.PackageID) || !strings.EqualFold(call.InterfaceID, request.Plugin) {
		return pluginprotocol.ErrorResponse(request, errors.New("Interface facade identity does not match Package request"))
	}
	if !s.authorizedInterfaceFacadePackage(request.PackageID, request.Plugin, call.Method) {
		return pluginprotocol.ErrorResponse(request, errors.New("Interface Package is not active or is not granted this facade method"))
	}
	if call.Deadline.IsZero() && !request.Deadline.IsZero() {
		call.Deadline = request.Deadline
	}
	if !call.Deadline.IsZero() {
		if deadline, ok := ctx.Deadline(); !ok || call.Deadline.Before(deadline) {
			var cancel context.CancelFunc
			ctx, cancel = context.WithDeadline(ctx, call.Deadline)
			defer cancel()
		}
	}
	payload, err := s.dispatchInterfaceFacadeCall(ctx, call)
	if err != nil {
		encoded, encodeErr := json.Marshal(interfaceprotocol.ErrorFacadeResponse(call, err))
		if encodeErr != nil {
			return pluginprotocol.ErrorResponse(request, encodeErr)
		}
		return pluginprotocol.NewResponse(request, pluginprotocol.Result{Payload: encoded})
	}
	response, err := json.Marshal(interfaceprotocol.NewFacadeResponse(call, payload))
	if err != nil {
		return pluginprotocol.ErrorResponse(request, err)
	}
	return pluginprotocol.NewResponse(request, pluginprotocol.Result{Payload: response})
}

func (s *Server) authorizedInterfaceFacadePackage(packageID, pluginID, method string) bool {
	packageID = strings.TrimSpace(packageID)
	pluginID = strings.TrimSpace(pluginID)
	if packageID == "" || !strings.EqualFold(packageID, pluginID) || s == nil {
		return false
	}
	if s.authorizedInterfaceFacadeExtension(packageID, method) {
		return true
	}
	if s.supervisor == nil || s.supervisor.plugins == nil {
		return false
	}
	manifestFound := false
	for _, manifest := range s.activePluginManifests() {
		if !strings.EqualFold(strings.TrimSpace(manifest.ID), packageID) {
			continue
		}
		manifestFound = true
		return containsPluginKind(manifest.Kinds, pluginprotocol.KindInterface)
	}
	if manifestFound {
		return false
	}
	plugin, found := s.supervisor.plugins.Get(packageID)
	if !found || plugin == nil {
		return false
	}
	descriptor := plugin.Descriptor()
	return containsPluginKind(descriptor.Kinds, pluginprotocol.KindInterface)
}

// authorizedInterfaceFacadeExtension admits only an active API-interface
// extension that explicitly declares its private typed-facade callback. A
// process gaining the endpoint alone never creates this authority.
func (s *Server) authorizedInterfaceFacadeExtension(implementationID, method string) bool {
	if s == nil || s.extensionHost == nil {
		return false
	}
	for _, selection := range s.activeExtensionSelections {
		if !strings.EqualFold(selection.ImplementationID, implementationID) {
			continue
		}
		manifest, found := s.catalog.Extension(selection.ImplementationID)
		if !found {
			continue
		}
		for _, contribution := range manifest.Contributions {
			if contribution.ID != selection.ContributionID || contribution.Point != "api-interface" || !containsStringFold(contribution.HostOperations, facadeHostOperation(method)) {
				continue
			}
			if _, active := s.extensionHost.RuntimeFor(selection.ImplementationID, selection.ContributionID); active {
				return true
			}
		}
	}
	return false
}

func facadeHostOperation(method string) string {
	family, _, _ := strings.Cut(strings.TrimSpace(method), ".")
	if family == "" {
		return ""
	}
	return "interface.facade." + family
}

type facadeLookup struct {
	Found bool `json:"found"`
	Value any  `json:"value,omitempty"`
}

type facadeActionResult struct {
	Status int `json:"status,omitempty"`
	Value  any `json:"value,omitempty"`
}

type facadeIDInput struct {
	ID    string          `json:"id"`
	Input json.RawMessage `json:"input,omitempty"`
}

func decodeFacadePayload(payload json.RawMessage, target any) error {
	if target == nil || len(payload) == 0 || string(payload) == "null" {
		return nil
	}
	if err := json.Unmarshal(payload, target); err != nil {
		return fmt.Errorf("decode Interface facade payload: %w", err)
	}
	return nil
}

func encodeFacadePayload(value any) ([]byte, error) {
	payload, err := json.Marshal(value)
	if err != nil {
		return nil, fmt.Errorf("encode Interface facade payload: %w", err)
	}
	if len(payload) > interfaceprotocol.MaxBodyBytes {
		return nil, fmt.Errorf("Interface facade payload exceeds %d bytes", interfaceprotocol.MaxBodyBytes)
	}
	return payload, nil
}

func (s *Server) dispatchInterfaceFacadeCall(ctx context.Context, call interfaceprotocol.FacadeCall) ([]byte, error) {
	facade := serverInterfaceFacade{server: s}
	switch call.Method {
	case "v1.composition":
		return encodeFacadePayload(facade.V1Composition())
	case "v1.status":
		value, err := facade.V1Status()
		return encodeFacadePayloadOrError(value, err)
	case "v1.activity":
		value, err := facade.V1Activity()
		return encodeFacadePayloadOrError(value, err)
	case "v1.capabilities":
		value, err := facade.V1Capabilities()
		return encodeFacadePayloadOrError(value, err)
	case "v1.capability-explanation":
		var input struct {
			ID string `json:"id"`
		}
		if err := decodeFacadePayload(call.Payload, &input); err != nil {
			return nil, err
		}
		value, found, err := facade.V1CapabilityExplanation(input.ID)
		return encodeFacadePayloadOrError(facadeLookup{Found: found, Value: value}, err)
	case "v1.operation":
		var input struct {
			ID string `json:"id"`
		}
		if err := decodeFacadePayload(call.Payload, &input); err != nil {
			return nil, err
		}
		value, found, err := facade.V1Operation(input.ID)
		return encodeFacadePayloadOrError(facadeLookup{Found: found, Value: value}, err)
	case "v1.connections":
		value, err := facade.V1Connections()
		return encodeFacadePayloadOrError(value, err)
	case "v1.connection":
		var input struct {
			ID string `json:"id"`
		}
		if err := decodeFacadePayload(call.Payload, &input); err != nil {
			return nil, err
		}
		value, found, err := facade.V1Connection(input.ID)
		return encodeFacadePayloadOrError(facadeLookup{Found: found, Value: value}, err)
	case "v1.create-connection":
		var input httpinterface.V1ConnectionInput
		if err := decodeFacadePayload(call.Payload, &input); err != nil {
			return nil, err
		}
		value, err := facade.V1CreateConnection(input)
		return encodeFacadePayloadOrError(value, err)
	case "v1.update-connection":
		var input facadeIDInput
		if err := decodeFacadePayload(call.Payload, &input); err != nil {
			return nil, err
		}
		var typed httpinterface.V1ConnectionInput
		if err := decodeFacadePayload(input.Input, &typed); err != nil {
			return nil, err
		}
		value, found, err := facade.V1UpdateConnection(input.ID, typed)
		return encodeFacadePayloadOrError(facadeLookup{Found: found, Value: value}, err)
	case "v1.connection-action":
		var input httpinterface.V1ActionInput
		if err := decodeFacadePayload(call.Payload, &input); err != nil {
			return nil, err
		}
		value, err := facade.V1ConnectionAction(input)
		return encodeFacadePayloadOrError(value, err)
	case "v1.pockets":
		var input struct {
			ServiceID string `json:"serviceId"`
		}
		if err := decodeFacadePayload(call.Payload, &input); err != nil {
			return nil, err
		}
		value, err := facade.V1Pockets(input.ServiceID)
		return encodeFacadePayloadOrError(value, err)
	case "v1.pocket":
		var input struct {
			ID string `json:"id"`
		}
		if err := decodeFacadePayload(call.Payload, &input); err != nil {
			return nil, err
		}
		value, found, err := facade.V1Pocket(input.ID)
		return encodeFacadePayloadOrError(facadeLookup{Found: found, Value: value}, err)
	case "v1.create-pocket":
		var input httpinterface.V1PocketInput
		if err := decodeFacadePayload(call.Payload, &input); err != nil {
			return nil, err
		}
		value, err := facade.V1CreatePocket(input)
		return encodeFacadePayloadOrError(value, err)
	case "v1.update-pocket":
		var input facadeIDInput
		if err := decodeFacadePayload(call.Payload, &input); err != nil {
			return nil, err
		}
		var typed httpinterface.V1PocketInput
		if err := decodeFacadePayload(input.Input, &typed); err != nil {
			return nil, err
		}
		value, found, err := facade.V1UpdatePocket(input.ID, typed)
		return encodeFacadePayloadOrError(facadeLookup{Found: found, Value: value}, err)
	case "v1.pocket-action":
		return s.dispatchAction(ctx, call, func(id string, input httpinterface.V1ActionInput) (any, error) {
			return facade.V1PocketAction(id, input)
		})
	case "v1.loads":
		value, err := facade.V1Loads()
		return encodeFacadePayloadOrError(value, err)
	case "v1.load":
		var input struct {
			ID string `json:"id"`
		}
		if err := decodeFacadePayload(call.Payload, &input); err != nil {
			return nil, err
		}
		value, found, err := facade.V1Load(input.ID)
		return encodeFacadePayloadOrError(facadeLookup{Found: found, Value: value}, err)
	case "v1.load-action":
		return s.dispatchAction(ctx, call, func(id string, input httpinterface.V1ActionInput) (any, error) {
			return facade.V1LoadAction(id, input)
		})
	case "v1.worker-handoffs":
		value, err := facade.V1WorkerHandoffs()
		return encodeFacadePayloadOrError(value, err)
	case "v1.worker-handoff":
		var input struct {
			ID string `json:"id"`
		}
		if err := decodeFacadePayload(call.Payload, &input); err != nil {
			return nil, err
		}
		value, found, err := facade.V1WorkerHandoff(input.ID)
		return encodeFacadePayloadOrError(facadeLookup{Found: found, Value: value}, err)
	case "v1.worker-handoff-action":
		var input facadeIDInput
		if err := decodeFacadePayload(call.Payload, &input); err != nil {
			return nil, err
		}
		var typed httpinterface.V1ActionInput
		if err := decodeFacadePayload(input.Input, &typed); err != nil {
			return nil, err
		}
		value, err := facade.V1WorkerHandoffAction(ctx, input.ID, typed)
		return encodeFacadePayloadOrError(value, err)
	case "v1.computers":
		value, err := facade.V1Computers()
		return encodeFacadePayloadOrError(value, err)
	case "v1.computer":
		var input struct {
			ID string `json:"id"`
		}
		if err := decodeFacadePayload(call.Payload, &input); err != nil {
			return nil, err
		}
		value, found, err := facade.V1Computer(input.ID)
		return encodeFacadePayloadOrError(facadeLookup{Found: found, Value: value}, err)
	case "v1.computer-action":
		return s.dispatchAction(ctx, call, func(id string, input httpinterface.V1ActionInput) (any, error) {
			return facade.V1ComputerAction(id, input)
		})
	case "v1.entity":
		value, err := facade.V1Entity()
		return encodeFacadePayloadOrError(value, err)
	case "v1.establish-entity":
		var input httpinterface.V1ProfileSetupInput
		if err := decodeFacadePayload(call.Payload, &input); err != nil {
			return nil, err
		}
		value, err := facade.V1EstablishEntity(ctx, input)
		return encodeFacadePayloadOrError(value, err)
	case "v1.recover-entity":
		var input httpinterface.V1EntityRecoveryInput
		if err := decodeFacadePayload(call.Payload, &input); err != nil {
			return nil, err
		}
		value, err := facade.V1RecoverEntity(ctx, input)
		return encodeFacadePayloadOrError(value, err)
	case "v1.entity-security":
		value, err := facade.V1EntitySecurity()
		return encodeFacadePayloadOrError(value, err)
	case "v1.entity-security-action":
		var input httpinterface.V1EntitySecurityActionInput
		if err := decodeFacadePayload(call.Payload, &input); err != nil {
			return nil, err
		}
		value, err := facade.V1EntitySecurityAction(input)
		return encodeFacadePayloadOrError(facadeActionResult{Status: value.Status, Value: value.Value}, err)
	case "v1.entity-authentication-action":
		var input httpinterface.V1EntitySecurityActionInput
		if err := decodeFacadePayload(call.Payload, &input); err != nil {
			return nil, err
		}
		value, err := facade.V1EntityAuthenticationAction(input)
		return encodeFacadePayloadOrError(facadeActionResult{Status: value.Status, Value: value.Value}, err)
	case "v1.permissions":
		value, err := facade.V1Permissions()
		return encodeFacadePayloadOrError(value, err)
	case "v1.permission":
		var input struct {
			ID string `json:"id"`
		}
		if err := decodeFacadePayload(call.Payload, &input); err != nil {
			return nil, err
		}
		value, found, err := facade.V1Permission(input.ID)
		return encodeFacadePayloadOrError(facadeLookup{Found: found, Value: value}, err)
	case "v1.create-permission":
		var input httpinterface.V1PermissionInput
		if err := decodeFacadePayload(call.Payload, &input); err != nil {
			return nil, err
		}
		value, err := facade.V1CreatePermission(input)
		return encodeFacadePayloadOrError(value, err)
	case "v1.update-permission":
		var input facadeIDInput
		if err := decodeFacadePayload(call.Payload, &input); err != nil {
			return nil, err
		}
		var typed httpinterface.V1PermissionInput
		if err := decodeFacadePayload(input.Input, &typed); err != nil {
			return nil, err
		}
		value, found, err := facade.V1UpdatePermission(input.ID, typed)
		return encodeFacadePayloadOrError(facadeLookup{Found: found, Value: value}, err)
	case "v1.permission-action":
		return s.dispatchAction(ctx, call, func(id string, input httpinterface.V1ActionInput) (any, error) {
			return facade.V1PermissionAction(id, input)
		})
	default:
		return nil, fmt.Errorf("unsupported Interface facade method %q", call.Method)
	}
}

func (s *Server) dispatchAction(ctx context.Context, call interfaceprotocol.FacadeCall, invoke func(string, httpinterface.V1ActionInput) (any, error)) ([]byte, error) {
	var input facadeIDInput
	if err := decodeFacadePayload(call.Payload, &input); err != nil {
		return nil, err
	}
	var typed httpinterface.V1ActionInput
	if err := decodeFacadePayload(input.Input, &typed); err != nil {
		return nil, err
	}
	value, err := invoke(input.ID, typed)
	return encodeFacadePayloadOrError(value, err)
}

func encodeFacadePayloadOrError(value any, err error) ([]byte, error) {
	if err != nil {
		return nil, err
	}
	return encodeFacadePayload(value)
}
