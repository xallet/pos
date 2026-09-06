package runtime

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"strings"

	httpinterface "github.com/akive/xallet/backend/interfaces/http"
	"github.com/akive/xallet/backend/internal/display"
)

// displayInterfaceSource is the kernel-side facade for the display Interface
// Package. It owns native display mechanics and authorization while the
// interface owns route parsing and request limits.
type displayInterfaceSource struct{ server *Server }

func (source displayInterfaceSource) ExecuteDisplay(ctx context.Context, request httpinterface.DisplayOperationRequest) (httpinterface.InterfaceResponse, error) {
	if source.server == nil {
		return httpinterface.InterfaceResponse{}, errors.New("display source unavailable")
	}
	switch request.Resource {
	case "capabilities":
		return displaySourceJSON(http.StatusOK, source.server.displayRecordingCapability(ctx))
	case "surfaces":
		return source.executeSurface(ctx, request)
	case "artifacts":
		return source.executeArtifact(request)
	case "viewers":
		return source.executeViewer(ctx, request)
	case "sessions":
		return source.executeSession(ctx, request)
	default:
		return displaySourceError(http.StatusNotFound, "display operation not found"), nil
	}
}

func (source displayInterfaceSource) executeSurface(ctx context.Context, request httpinterface.DisplayOperationRequest) (httpinterface.InterfaceResponse, error) {
	s := source.server
	switch request.Action {
	case "create":
		var spec display.SurfaceSpec
		if err := decodeDisplayPayload(request.Body, &spec); err != nil {
			return displaySourceError(http.StatusBadRequest, "invalid display surface request"), nil
		}
		s.surfaceMu.Lock()
		_, exists := s.surfaces[spec.ID]
		s.surfaceMu.Unlock()
		if exists {
			return displaySourceError(http.StatusConflict, "display surface already exists"), nil
		}
		handle, err := s.surfaceRuntime.Open(ctx, spec)
		if err != nil {
			return displaySourceError(http.StatusBadRequest, err.Error()), nil
		}
		s.surfaceMu.Lock()
		s.surfaces[handle.Surface.ID] = handle
		s.surfaceAccess[handle.Surface.ID] = spec.Access
		s.surfaceMu.Unlock()
		return displaySourceJSON(http.StatusCreated, handle.Surface)
	case "capture":
		s.surfaceMu.Lock()
		handle := s.surfaces[request.ID]
		access := s.surfaceAccess[request.ID]
		s.surfaceMu.Unlock()
		if handle == nil {
			return displaySourceError(http.StatusNotFound, "display surface not found"), nil
		}
		if !s.allowDisplayOperation(request.ID, "capture", 60) {
			return displaySourceError(http.StatusTooManyRequests, "display capture rate limit exceeded"), nil
		}
		if response := authorizeDisplaySource(s, request.ID, access, display.DisplayGrantCapture); response.Status != 0 {
			return response, nil
		}
		image, err := handle.Capture(ctx)
		if err != nil {
			return displaySourceError(http.StatusServiceUnavailable, err.Error()), nil
		}
		if request.Artifact {
			artifact, err := s.saveDisplayArtifact(request.ID, image, "image/png")
			if err != nil {
				return displaySourceError(http.StatusInternalServerError, err.Error()), nil
			}
			return displaySourceJSON(http.StatusCreated, artifact)
		}
		return httpinterface.InterfaceResponse{Payload: image, Status: http.StatusOK, ContentType: "image/png"}, nil
	case "input":
		s.surfaceMu.Lock()
		handle := s.surfaces[request.ID]
		access := s.surfaceAccess[request.ID]
		s.surfaceMu.Unlock()
		if handle == nil {
			return displaySourceError(http.StatusNotFound, "display surface not found"), nil
		}
		if !s.allowDisplayOperation(request.ID, "input", 120) {
			return displaySourceError(http.StatusTooManyRequests, "display input rate limit exceeded"), nil
		}
		if response := authorizeDisplaySource(s, request.ID, access, display.DisplayGrantInput); response.Status != 0 {
			return response, nil
		}
		var input NativeDisplayInput
		if err := decodeDisplayPayload(request.Body, &input); err != nil {
			return displaySourceError(http.StatusBadRequest, "invalid native display input"), nil
		}
		if err := handle.Input(ctx, input); err != nil {
			return displaySourceError(http.StatusBadRequest, err.Error()), nil
		}
		return httpinterface.InterfaceResponse{Status: http.StatusNoContent}, nil
	case "start-recording":
		var spec display.RecordingSpec
		if err := decodeDisplayPayload(request.Body, &spec); err != nil {
			return displaySourceError(http.StatusBadRequest, "invalid display recording request"), nil
		}
		recording, err := s.startDisplayRecording(ctx, request.ID, spec)
		if err != nil {
			var authErr *DisplaySurfaceAuthorizationError
			if errors.As(err, &authErr) {
				return displaySourceError(http.StatusForbidden, authErr.Error()), nil
			}
			var capabilityErr *displayRecordingCapabilityError
			if errors.As(err, &capabilityErr) {
				return displaySourceJSON(http.StatusFailedDependency, capabilityErr.Capability)
			}
			return displaySourceError(http.StatusBadRequest, err.Error()), nil
		}
		return displaySourceJSON(http.StatusCreated, recording)
	case "stop-recording":
		recording, err := s.stopDisplayRecording(ctx, request.SubID)
		if err != nil {
			return displaySourceError(http.StatusNotFound, err.Error()), nil
		}
		return displaySourceJSON(http.StatusOK, recording)
	case "delete":
		s.surfaceMu.Lock()
		handle := s.surfaces[request.ID]
		delete(s.surfaces, request.ID)
		delete(s.surfaceAccess, request.ID)
		s.surfaceMu.Unlock()
		if handle != nil {
			if err := handle.Close(ctx); err != nil {
				return displaySourceError(http.StatusInternalServerError, err.Error()), nil
			}
			return httpinterface.InterfaceResponse{Status: http.StatusNoContent}, nil
		}
		manifest, ok := s.store.GetRuntimeManifest(displaySurfaceLoadID(request.ID))
		if !ok || manifest.Category != "display-surface" {
			return displaySourceError(http.StatusNotFound, "display surface not found"), nil
		}
		if _, err := s.supervisor.Stop(ctx, manifest); err != nil && !errors.Is(err, ErrPocketNotFound) {
			return displaySourceError(http.StatusInternalServerError, err.Error()), nil
		}
		return httpinterface.InterfaceResponse{Status: http.StatusNoContent}, nil
	default:
		return displaySourceError(http.StatusNotFound, "display surface operation not found"), nil
	}
}

func (source displayInterfaceSource) executeArtifact(request httpinterface.DisplayOperationRequest) (httpinterface.InterfaceResponse, error) {
	s := source.server
	record, ok := s.displayArtifact(request.ID)
	if !ok {
		return displaySourceError(http.StatusNotFound, "display artifact not found"), nil
	}
	s.surfaceMu.Lock()
	access := s.surfaceAccess[record.SurfaceID]
	s.surfaceMu.Unlock()
	if response := authorizeDisplaySource(s, record.SurfaceID, access, display.DisplayGrantView); response.Status != 0 {
		return response, nil
	}
	if request.Action == "delete" {
		if err := s.deleteDisplayArtifact(request.ID); err != nil {
			return displaySourceError(http.StatusInternalServerError, err.Error()), nil
		}
		return httpinterface.InterfaceResponse{Status: http.StatusNoContent}, nil
	}
	payload, err := os.ReadFile(record.Path)
	if err != nil {
		return displaySourceError(http.StatusInternalServerError, err.Error()), nil
	}
	return httpinterface.InterfaceResponse{Payload: payload, Status: http.StatusOK, ContentType: record.MediaType}, nil
}

func (source displayInterfaceSource) executeViewer(ctx context.Context, request httpinterface.DisplayOperationRequest) (httpinterface.InterfaceResponse, error) {
	s := source.server
	switch request.Action {
	case "create":
		var spec display.ViewerSessionSpec
		if err := decodeDisplayPayload(request.Body, &spec); err != nil {
			return displaySourceError(http.StatusBadRequest, "invalid display viewer request"), nil
		}
		session, err := s.openDisplayViewer(ctx, spec)
		if err != nil {
			var authErr *DisplaySurfaceAuthorizationError
			if errors.As(err, &authErr) {
				return displaySourceError(http.StatusForbidden, authErr.Error()), nil
			}
			return displaySourceError(http.StatusBadRequest, err.Error()), nil
		}
		return displaySourceJSON(http.StatusCreated, session)
	case "get":
		s.viewerMu.Lock()
		session, ok := s.displayViewers[request.ID]
		s.viewerMu.Unlock()
		if !ok {
			return displaySourceError(http.StatusNotFound, "display viewer not found"), nil
		}
		session.AccessToken = ""
		return displaySourceJSON(http.StatusOK, session)
	case "delete":
		if err := s.closeDisplayViewer(request.ID); err != nil {
			return displaySourceError(http.StatusNotFound, err.Error()), nil
		}
		return httpinterface.InterfaceResponse{Status: http.StatusNoContent}, nil
	case "get-signaling", "send-signaling":
		if err := s.authorizeDisplayViewer(request.ID, request.ViewerToken, nowUTC()); err != nil {
			status := http.StatusUnauthorized
			if strings.Contains(err.Error(), "expired") {
				status = http.StatusGone
			}
			return displaySourceError(status, err.Error()), nil
		}
		if request.Action == "get-signaling" {
			return displaySourceJSON(http.StatusOK, map[string]any{"messages": s.dequeueWebRTCMessages(request.ID, 100)})
		}
		var message display.WebRTCSignalingMessage
		if err := decodeDisplayPayload(request.Body, &message); err != nil {
			return displaySourceError(http.StatusBadRequest, "invalid WebRTC signaling message"), nil
		}
		if message.SessionID == "" {
			message.SessionID = request.ID
		}
		if message.SessionID != request.ID {
			return displaySourceError(http.StatusBadRequest, "signaling message sessionId does not match the viewer"), nil
		}
		if message.Type == display.WebRTCHeartbeat {
			if err := s.refreshDisplayViewer(request.ID, request.ViewerToken, nowUTC()); err != nil {
				return displaySourceError(http.StatusUnauthorized, err.Error()), nil
			}
		}
		if err := s.enqueueWebRTCMessage(ctx, message); err != nil {
			return displaySourceError(http.StatusBadRequest, err.Error()), nil
		}
		return httpinterface.InterfaceResponse{Status: http.StatusAccepted}, nil
	default:
		return displaySourceError(http.StatusNotFound, "display viewer operation not found"), nil
	}
}

func (source displayInterfaceSource) executeSession(ctx context.Context, request httpinterface.DisplayOperationRequest) (httpinterface.InterfaceResponse, error) {
	s := source.server
	switch request.Action {
	case "create":
		var spec OCIDisplaySessionSpec
		if err := decodeDisplayPayload(request.Body, &spec); err != nil {
			return displaySourceError(http.StatusBadRequest, "invalid OCI display session request"), nil
		}
		if err := spec.validate(); err != nil {
			return displaySourceError(http.StatusBadRequest, err.Error()), nil
		}
		session, err := s.startOCIDisplaySession(ctx, spec)
		if err != nil {
			var authErr *DisplayAudioAuthorizationError
			if errors.As(err, &authErr) {
				return displaySourceError(http.StatusForbidden, authErr.Error()), nil
			}
			return displaySourceError(http.StatusServiceUnavailable, err.Error()), nil
		}
		return displaySourceJSON(http.StatusCreated, session)
	case "get":
		session, err := s.observeOCIDisplaySession(ctx, request.ID)
		if err != nil && session.ID == "" {
			return displaySourceError(http.StatusNotFound, err.Error()), nil
		}
		return displaySourceJSON(http.StatusOK, session)
	case "delete":
		if err := s.stopOCIDisplaySession(ctx, request.ID); err != nil {
			return displaySourceError(http.StatusInternalServerError, err.Error()), nil
		}
		return httpinterface.InterfaceResponse{Status: http.StatusNoContent}, nil
	default:
		return displaySourceError(http.StatusNotFound, "display session operation not found"), nil
	}
}

func authorizeDisplaySource(s *Server, surfaceID string, access display.AccessGrantReferences, grant string) httpinterface.InterfaceResponse {
	if err := s.authorizeDisplaySurfaceAccess(surfaceID, displaySurfaceGrant(access, display.DisplayGrantView), display.DisplayGrantView); err != nil {
		return displaySourceError(http.StatusForbidden, err.Error())
	}
	if err := s.authorizeDisplaySurfaceAccess(surfaceID, displaySurfaceGrant(access, grant), grant); err != nil {
		return displaySourceError(http.StatusForbidden, err.Error())
	}
	return httpinterface.InterfaceResponse{}
}

func decodeDisplayPayload(body json.RawMessage, value any) error {
	decoder := json.NewDecoder(bytes.NewReader(body))
	decoder.DisallowUnknownFields()
	return decoder.Decode(value)
}

func displaySourceJSON(status int, value any) (httpinterface.InterfaceResponse, error) {
	payload, err := json.Marshal(value)
	return httpinterface.InterfaceResponse{Payload: payload, Status: status}, err
}

func displaySourceError(status int, message string) httpinterface.InterfaceResponse {
	payload, _ := json.Marshal(map[string]string{"error": message})
	return httpinterface.InterfaceResponse{Payload: payload, Status: status}
}

var _ httpinterface.DisplaySource = displayInterfaceSource{}
