package runtime

import (
	"errors"
	"fmt"
	"slices"

	"github.com/akive/xallet/backend/internal/display"
)

type DisplaySurfaceAuthorizationError struct{ Err error }

func (e *DisplaySurfaceAuthorizationError) Error() string {
	return "display surface authorization denied: " + e.Err.Error()
}

func (e *DisplaySurfaceAuthorizationError) Unwrap() error { return e.Err }

func (s *Server) authorizeDisplaySurfaceAccess(surfaceID, grantID, capability string) error {
	control := s.store.ControlPlane()
	if control == nil {
		return nil
	}
	if grantID == "" {
		return &DisplaySurfaceAuthorizationError{Err: errors.New("a display access grant is required")}
	}
	entityID, err := control.entityID()
	if err != nil {
		return &DisplaySurfaceAuthorizationError{Err: err}
	}
	grants, err := control.ListGrants()
	if err != nil {
		return &DisplaySurfaceAuthorizationError{Err: err}
	}
	for _, grant := range grants {
		if grant.ID != grantID || grant.EntityID != entityID {
			continue
		}
		if !grant.Enabled {
			return &DisplaySurfaceAuthorizationError{Err: fmt.Errorf("display grant %s is disabled", grantID)}
		}
		if !slices.Contains(grant.EventTypes, capability) {
			return &DisplaySurfaceAuthorizationError{Err: fmt.Errorf("display grant %s does not authorize %s", grantID, capability)}
		}
		if grant.Approval != ApprovalAutomatic {
			return &DisplaySurfaceAuthorizationError{Err: fmt.Errorf("display grant %s requires explicit approval", grantID)}
		}
		control.audit(entityID, "DISPLAY_SURFACE_ACCESS", surfaceID, map[string]any{
			"capability": capability, "grantId": grantID,
		})
		return nil
	}
	return &DisplaySurfaceAuthorizationError{Err: fmt.Errorf("display grant %s was not found", grantID)}
}

func displaySurfaceGrant(access display.AccessGrantReferences, capability string) string {
	switch capability {
	case display.DisplayGrantView:
		return access.View
	case display.DisplayGrantInput:
		return access.Input
	case display.DisplayGrantCapture:
		return access.Capture
	case display.DisplayGrantRecording:
		return access.Recording
	default:
		return ""
	}
}
