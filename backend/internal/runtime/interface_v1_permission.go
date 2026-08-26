package runtime

import (
	"errors"
	"sort"
	"strings"

	httpinterface "github.com/akive/xallet/backend/interfaces/http"
)

type v1PermissionInput struct {
	Kind          string         `json:"kind"`
	Name          string         `json:"name"`
	AccountLinkID string         `json:"accountLinkId,omitempty"`
	EventTypes    []string       `json:"eventTypes,omitempty"`
	AllowedFields []string       `json:"allowedFields,omitempty"`
	ServiceID     string         `json:"serviceId,omitempty"`
	LoadID        string         `json:"loadId,omitempty"`
	PocketID      string         `json:"pocketId,omitempty"`
	Actions       []string       `json:"actions,omitempty"`
	Approval      ApprovalPolicy `json:"approval,omitempty"`
	Enabled       *bool          `json:"enabled,omitempty"`
}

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

func (s *Server) v1Permissions(control *ControlPlane) ([]V1Permission, error) {
	grants, err := control.ListGrants()
	if err != nil {
		return nil, err
	}
	pocketGrants, err := control.ListPocketGrants()
	if err != nil {
		return nil, err
	}
	approvals, err := control.ListPocketApprovals()
	if err != nil {
		return nil, err
	}
	values := make([]V1Permission, 0, len(grants)+len(pocketGrants)+len(approvals))
	for _, grant := range grants {
		values = append(values, V1Permission{ID: "grant:" + grant.ID, Kind: "policy", Name: grant.Name, Status: permissionStatus(grant.Enabled), Subject: "connection:account:" + grant.AccountLinkID, Actions: append([]string(nil), grant.EventTypes...), Approval: string(grant.Approval), UpdatedAt: grant.UpdatedAt})
	}
	for _, grant := range pocketGrants {
		values = append(values, V1Permission{ID: "pocket-grant:" + grant.ID, Kind: "policy", Name: grant.Name, Status: permissionStatus(grant.Enabled), Subject: permissionSubject(grant), Actions: append([]string(nil), grant.Actions...), Approval: string(grant.Approval), UpdatedAt: grant.UpdatedAt})
	}
	for _, approval := range approvals {
		values = append(values, v1PermissionFromApproval(approval))
	}
	sort.Slice(values, func(i, j int) bool { return values[i].UpdatedAt.After(values[j].UpdatedAt) })
	return values, nil
}

func (s *Server) v1Permission(control *ControlPlane, id string) (V1Permission, error) {
	values, err := s.v1Permissions(control)
	if err != nil {
		return V1Permission{}, err
	}
	for _, value := range values {
		if value.ID == id {
			return value, nil
		}
	}
	return V1Permission{}, ErrRoutingResourceNotFound
}

func (s *Server) v1CreatePermission(control *ControlPlane, input v1PermissionInput) (V1Permission, error) {
	switch input.Kind {
	case "account":
		value, err := control.UpsertGrant(GrantInput{Name: input.Name, AccountLinkID: input.AccountLinkID, EventTypes: input.EventTypes, AllowedFields: input.AllowedFields, Approval: input.Approval, Enabled: input.Enabled})
		if err != nil {
			return V1Permission{}, err
		}
		return V1Permission{ID: "grant:" + value.ID, Kind: "policy", Name: value.Name, Status: permissionStatus(value.Enabled), Subject: "connection:account:" + value.AccountLinkID, Actions: value.EventTypes, Approval: string(value.Approval), UpdatedAt: value.UpdatedAt}, nil
	case "pocket":
		value, err := control.UpsertPocketGrant(PocketGrantInput{Name: input.Name, ServiceID: input.ServiceID, LoadID: input.LoadID, PocketID: input.PocketID, Actions: input.Actions, Approval: input.Approval, Enabled: input.Enabled})
		if err != nil {
			return V1Permission{}, err
		}
		return V1Permission{ID: "pocket-grant:" + value.ID, Kind: "policy", Name: value.Name, Status: permissionStatus(value.Enabled), Subject: permissionSubject(value), Actions: value.Actions, Approval: string(value.Approval), UpdatedAt: value.UpdatedAt}, nil
	default:
		return V1Permission{}, errors.New("permission kind must be account or pocket")
	}
}

func (s *Server) v1UpdatePermission(control *ControlPlane, id string, input v1PermissionInput) (V1Permission, error) {
	if strings.HasPrefix(id, "grant:") {
		grantID := strings.TrimPrefix(id, "grant:")
		values, err := control.ListGrants()
		if err != nil {
			return V1Permission{}, err
		}
		for _, value := range values {
			if value.ID != grantID {
				continue
			}
			if input.Name != "" {
				value.Name = input.Name
			}
			if input.AccountLinkID != "" {
				value.AccountLinkID = input.AccountLinkID
			}
			if len(input.EventTypes) > 0 {
				value.EventTypes = input.EventTypes
			}
			if len(input.AllowedFields) > 0 {
				value.AllowedFields = input.AllowedFields
			}
			if input.Approval != "" {
				value.Approval = input.Approval
			}
			enabled := input.Enabled
			if enabled == nil {
				current := value.Enabled
				enabled = &current
			}
			value, err = control.UpsertGrant(GrantInput{ID: value.ID, Name: value.Name, AccountLinkID: value.AccountLinkID, EventTypes: value.EventTypes, AllowedFields: value.AllowedFields, Approval: value.Approval, Enabled: enabled})
			if err != nil {
				return V1Permission{}, err
			}
			return V1Permission{ID: "grant:" + value.ID, Kind: "policy", Name: value.Name, Status: permissionStatus(value.Enabled), Subject: "connection:account:" + value.AccountLinkID, Actions: value.EventTypes, Approval: string(value.Approval), UpdatedAt: value.UpdatedAt}, nil
		}
	}
	if strings.HasPrefix(id, "pocket-grant:") {
		grantID := strings.TrimPrefix(id, "pocket-grant:")
		values, err := control.ListPocketGrants()
		if err != nil {
			return V1Permission{}, err
		}
		for _, value := range values {
			if value.ID != grantID {
				continue
			}
			if input.Name != "" {
				value.Name = input.Name
			}
			if len(input.Actions) > 0 {
				value.Actions = input.Actions
			}
			if input.Approval != "" {
				value.Approval = input.Approval
			}
			enabled := input.Enabled
			if enabled == nil {
				current := value.Enabled
				enabled = &current
			}
			value, err = control.UpsertPocketGrant(PocketGrantInput{ID: value.ID, Name: value.Name, ServiceID: value.ServiceID, LoadID: value.LoadID, PocketID: value.PocketID, TargetNodeID: value.TargetNodeID, Actions: value.Actions, Approval: value.Approval, Enabled: enabled})
			if err != nil {
				return V1Permission{}, err
			}
			return V1Permission{ID: "pocket-grant:" + value.ID, Kind: "policy", Name: value.Name, Status: permissionStatus(value.Enabled), Subject: permissionSubject(value), Actions: value.Actions, Approval: string(value.Approval), UpdatedAt: value.UpdatedAt}, nil
		}
	}
	return V1Permission{}, ErrRoutingResourceNotFound
}

func v1PermissionFromApproval(value PocketApproval) V1Permission {
	return V1Permission{ID: "approval:" + value.ID, Kind: "request", Name: value.Action, Status: string(value.Status), Subject: permissionSubject(LoadGrant{LoadID: value.LoadID, PocketID: value.PocketID, ServiceID: value.ServiceID}), Actions: []string{value.Action}, UpdatedAt: value.UpdatedAt}
}

func permissionStatus(enabled bool) string {
	if enabled {
		return "active"
	}
	return "disabled"
}

func permissionSubject(value LoadGrant) string {
	if value.PocketID != "" {
		return "pocket:" + value.PocketID
	}
	if value.LoadID != "" {
		return "load:" + value.LoadID
	}
	return "service:" + value.ServiceID
}
