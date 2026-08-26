package runtime

import (
	"errors"

	httpinterface "github.com/akive/xallet/backend/interfaces/http"
)

// V1Permissions exposes permission policy projections to the HTTP Interface
// Package without passing it the ControlPlane or kernel records.
func (f serverInterfaceFacade) V1Permissions() ([]httpinterface.V1Permission, error) {
	control, ok := f.server.routing()
	if !ok {
		return nil, errors.New("xallet control plane is unavailable")
	}
	return f.server.v1Permissions(control)
}

func (f serverInterfaceFacade) V1Permission(id string) (httpinterface.V1Permission, bool, error) {
	control, ok := f.server.routing()
	if !ok {
		return httpinterface.V1Permission{}, false, errors.New("xallet control plane is unavailable")
	}
	value, err := f.server.v1Permission(control, id)
	if errors.Is(err, ErrRoutingResourceNotFound) {
		return httpinterface.V1Permission{}, false, nil
	}
	if err != nil {
		return httpinterface.V1Permission{}, false, err
	}
	return value, true, nil
}

func (f serverInterfaceFacade) V1CreatePermission(input httpinterface.V1PermissionInput) (httpinterface.V1Permission, error) {
	control, ok := f.server.routing()
	if !ok {
		return httpinterface.V1Permission{}, errors.New("xallet control plane is unavailable")
	}
	return f.server.v1CreatePermission(control, v1PermissionInputFromInterface(input))
}

func (f serverInterfaceFacade) V1UpdatePermission(id string, input httpinterface.V1PermissionInput) (httpinterface.V1Permission, bool, error) {
	control, ok := f.server.routing()
	if !ok {
		return httpinterface.V1Permission{}, false, errors.New("xallet control plane is unavailable")
	}
	value, err := f.server.v1UpdatePermission(control, id, v1PermissionInputFromInterface(input))
	if errors.Is(err, ErrRoutingResourceNotFound) {
		return httpinterface.V1Permission{}, false, nil
	}
	if err != nil {
		return httpinterface.V1Permission{}, false, err
	}
	return value, true, nil
}

func v1PermissionInputFromInterface(input httpinterface.V1PermissionInput) v1PermissionInput {
	return v1PermissionInput{
		Kind: input.Kind, Name: input.Name, AccountLinkID: input.AccountLinkID,
		EventTypes: append([]string(nil), input.EventTypes...), AllowedFields: append([]string(nil), input.AllowedFields...),
		ServiceID: input.ServiceID, LoadID: input.LoadID, PocketID: input.PocketID,
		Actions: append([]string(nil), input.Actions...), Approval: ApprovalPolicy(input.Approval), Enabled: input.Enabled,
	}
}
