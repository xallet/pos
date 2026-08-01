package runtime

import (
	"errors"
	"fmt"
	"slices"

	"github.com/akive/xallet/backend/internal/display"
)

type DisplayAudioAuthorizationError struct{ Err error }

func (e *DisplayAudioAuthorizationError) Error() string {
	return "display audio authorization denied: " + e.Err.Error()
}

func (e *DisplayAudioAuthorizationError) Unwrap() error { return e.Err }

func (c *ControlPlane) authorizeDisplayGrant(grantID, capability string) (Grant, error) {
	if c == nil {
		return Grant{}, errors.New("display audio authorization is unavailable")
	}
	entityID, err := c.entityID()
	if err != nil {
		return Grant{}, err
	}
	grants, err := c.ListGrants()
	if err != nil {
		return Grant{}, err
	}
	for _, grant := range grants {
		if grant.ID != grantID || grant.EntityID != entityID {
			continue
		}
		if !grant.Enabled {
			return Grant{}, fmt.Errorf("display audio grant %s is disabled", grantID)
		}
		if !slices.Contains(grant.EventTypes, capability) {
			return Grant{}, fmt.Errorf("display audio grant %s does not authorize %s", grantID, capability)
		}
		if grant.Approval != ApprovalAutomatic {
			return Grant{}, fmt.Errorf("display audio grant %s requires explicit approval", grantID)
		}
		return grant, nil
	}
	return Grant{}, fmt.Errorf("display audio grant %s was not found", grantID)
}

func (s *Server) authorizeDisplayAudio(spec OCIDisplaySessionSpec) error {
	audio := spec.Surface.Audio
	if !audio.Enabled() {
		return nil
	}
	control := s.store.ControlPlane()
	checks := []struct {
		enabled    bool
		grantID    string
		capability string
	}{
		{audio.Playback, audio.Grants.Playback, display.AudioGrantPlayback},
		{audio.Microphone, audio.Grants.Microphone, display.AudioGrantMicrophone},
		{audio.SystemCapture, audio.Grants.SystemCapture, display.AudioGrantSystemCapture},
	}
	for _, check := range checks {
		if !check.enabled {
			continue
		}
		if _, err := control.authorizeDisplayGrant(check.grantID, check.capability); err != nil {
			return &DisplayAudioAuthorizationError{Err: err}
		}
	}
	entityID, err := control.entityID()
	if err != nil {
		return err
	}
	control.audit(entityID, "DISPLAY_AUDIO_AUTHORIZED", spec.ID, map[string]any{
		"playback": audio.Playback, "microphone": audio.Microphone,
		"systemCapture":        audio.SystemCapture,
		"playbackGrantId":      audio.Grants.Playback,
		"microphoneGrantId":    audio.Grants.Microphone,
		"systemCaptureGrantId": audio.Grants.SystemCapture,
	})
	return nil
}

func (s *Server) auditDisplayAudioStopped(runtimeSpec *OCIDisplaySessionRuntime) {
	if runtimeSpec == nil || !runtimeSpec.Spec.Surface.Audio.Enabled() {
		return
	}
	control := s.store.ControlPlane()
	if control == nil {
		return
	}
	entityID, err := control.entityID()
	if err == nil {
		control.audit(entityID, "DISPLAY_AUDIO_STOPPED", runtimeSpec.Spec.ID, nil)
	}
}
