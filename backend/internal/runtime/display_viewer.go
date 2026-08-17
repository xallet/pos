package runtime

import (
	"context"
	"fmt"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/akive/xallet/backend/internal/display"
)

func (s *Server) openDisplayViewer(ctx context.Context, spec display.ViewerSessionSpec) (display.ViewerSession, error) {
	if err := spec.Validate(); err != nil {
		return display.ViewerSession{}, err
	}
	s.surfaceMu.Lock()
	handle := s.surfaces[spec.SurfaceID]
	access := s.surfaceAccess[spec.SurfaceID]
	s.surfaceMu.Unlock()
	if handle == nil {
		return display.ViewerSession{}, fmt.Errorf("display surface %s was not found", spec.SurfaceID)
	}
	if err := s.authorizeDisplaySurfaceAccess(spec.SurfaceID, spec.ViewGrant, display.DisplayGrantView); err != nil {
		return display.ViewerSession{}, err
	}
	if spec.InputGrant != "" {
		if err := s.authorizeDisplaySurfaceAccess(spec.SurfaceID, spec.InputGrant, display.DisplayGrantInput); err != nil {
			return display.ViewerSession{}, err
		}
	}
	if spec.CaptureGrant != "" {
		if err := s.authorizeDisplaySurfaceAccess(spec.SurfaceID, spec.CaptureGrant, display.DisplayGrantCapture); err != nil {
			return display.ViewerSession{}, err
		}
	}
	endpoint, capabilities, err := viewerEndpoint(spec, handle.Surface)
	if err != nil {
		return display.ViewerSession{}, err
	}
	if endpoint.Kind == display.TransportNative && access.View != "" && access.View != spec.ViewGrant {
		return display.ViewerSession{}, fmt.Errorf("viewer grant does not match the surface view grant")
	}
	session := display.ViewerSession{
		ID: spec.ID, SurfaceID: spec.SurfaceID, Transport: spec.Transport,
		ProviderInstanceID: spec.ProviderInstanceID,
		Endpoint:           endpoint, StartedAt: time.Now().UTC(), Capabilities: capabilities,
	}
	if spec.Transport == display.TransportWebRTC {
		token, credential, err := newDisplayViewerCredential(spec.TTLSeconds, session.StartedAt)
		if err != nil {
			return display.ViewerSession{}, err
		}
		session.ExpiresAt = credential.ExpiresAt
		session.AccessToken = token
		if spec.ProviderInstanceID != "" {
			session.Capabilities = append(session.Capabilities, "display.webrtc.provider")
		}
		s.viewerMu.Lock()
		defer s.viewerMu.Unlock()
		if _, exists := s.displayViewers[session.ID]; exists {
			return display.ViewerSession{}, fmt.Errorf("display viewer session %s already exists", session.ID)
		}
		s.displayViewers[session.ID] = session
		s.displayViewerCredentials[session.ID] = credential
		return session, nil
	}
	s.viewerMu.Lock()
	if s.displayViewers == nil {
		s.displayViewers = map[string]display.ViewerSession{}
	}
	if _, exists := s.displayViewers[session.ID]; exists {
		s.viewerMu.Unlock()
		return display.ViewerSession{}, fmt.Errorf("display viewer session %s already exists", session.ID)
	}
	s.displayViewers[session.ID] = session
	s.viewerMu.Unlock()
	return session, nil
}

func viewerEndpoint(spec display.ViewerSessionSpec, surface display.Surface) (display.TransportEndpoint, []string, error) {
	switch spec.Transport {
	case display.TransportNative:
		capture := surface.Handles["native.capture"]
		if capture == "" {
			return display.TransportEndpoint{}, nil, fmt.Errorf("native surface has no capture transport")
		}
		return display.TransportEndpoint{
			Name: "native", Kind: display.TransportNative, Protocol: "xallet-native",
			URL: capture, Visibility: "private", Authenticated: true,
		}, []string{"display.view", "display.capture"}, nil
	case display.TransportVNC, display.TransportRDP, display.TransportSPICE:
		protocols := map[display.TransportKind][]string{
			display.TransportVNC:   {"vnc", "vnc.websocket"},
			display.TransportRDP:   {"rdp", "rdp.websocket"},
			display.TransportSPICE: {"spice", "spice.websocket"},
		}
		for _, endpoint := range surface.Endpoints {
			if !slices.Contains(protocols[spec.Transport], endpoint.Protocol) {
				continue
			}
			parsed, err := url.Parse(endpoint.URL)
			if err != nil || parsed.Scheme == "" {
				continue
			}
			return display.TransportEndpoint{
				Name: endpoint.Name, Kind: spec.Transport, Protocol: endpoint.Protocol,
				URL: endpoint.URL, Visibility: endpoint.Visibility, Authenticated: true,
			}, []string{"display.view"}, nil
		}
		return display.TransportEndpoint{}, nil, fmt.Errorf("display surface has no %s transport", spec.Transport)
	case display.TransportWebRTC:
		return display.TransportEndpoint{
			Name: "webrtc-signaling", Kind: display.TransportWebRTC, Protocol: "webrtc.signaling",
			URL: "/api/display/viewers/" + spec.ID + "/signaling", Visibility: "private", Authenticated: true,
		}, []string{"display.view", "display.webrtc.signaling"}, nil
	default:
		return display.TransportEndpoint{}, nil, fmt.Errorf("unsupported display transport %s", strings.TrimSpace(string(spec.Transport)))
	}
}

func (s *Server) closeDisplayViewer(id string) error {
	s.viewerMu.Lock()
	defer s.viewerMu.Unlock()
	if _, ok := s.displayViewers[id]; !ok {
		return fmt.Errorf("display viewer session %s was not found", id)
	}
	delete(s.displayViewers, id)
	delete(s.displayViewerCredentials, id)
	return nil
}
