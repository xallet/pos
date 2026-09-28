package runtime

import (
	"context"
	"crypto/subtle"
	"errors"
	"fmt"
	"strings"
	"sync"

	hostprotocol "github.com/xallet/xallet/protocol/host"
	peerroute "github.com/xallet/xallet/protocol/peerroute"
	"github.com/xallet/xallet/sdk/networktarget"
)

// runtimePeerRouteFacade authenticates one selected Organizer process and
// binds its callbacks to kernel-admitted route invocations. It never receives
// request bodies and never exposes Node private keys.
type runtimePeerRouteFacade struct {
	mu         sync.Mutex
	supervisor *Supervisor
	sessions   map[string]string
	bindings   map[string]runtimePeerRouteBinding
}

type runtimePeerRouteBinding struct {
	packageID  string
	control    *ControlPlane
	invocation PluginInvocation
}

func newRuntimePeerRouteFacade(supervisor *Supervisor) *runtimePeerRouteFacade {
	return &runtimePeerRouteFacade{
		supervisor: supervisor, sessions: map[string]string{}, bindings: map[string]runtimePeerRouteBinding{},
	}
}

func (facade *runtimePeerRouteFacade) RegisterPackage(packageID string) (string, error) {
	if facade == nil {
		return "", errors.New("peer-route facade is unavailable")
	}
	packageID = strings.TrimSpace(packageID)
	if packageID == "" {
		return "", errors.New("peer-route facade Package identity is required")
	}
	session, err := peerRouteToken()
	if err != nil {
		return "", fmt.Errorf("create peer-route facade session: %w", err)
	}
	facade.mu.Lock()
	for leaseID, binding := range facade.bindings {
		if strings.EqualFold(binding.packageID, packageID) {
			delete(facade.bindings, leaseID)
		}
	}
	facade.sessions[packageID] = session
	facade.mu.Unlock()
	return session, nil
}

func (facade *runtimePeerRouteFacade) Bind(packageID, leaseID string, control *ControlPlane, invocation PluginInvocation) error {
	if facade == nil || control == nil || invocation.Authorization == nil {
		return errors.New("peer-route facade binding is incomplete")
	}
	packageID = strings.TrimSpace(packageID)
	leaseID = strings.TrimSpace(leaseID)
	if packageID == "" || leaseID == "" || !strings.EqualFold(invocation.PackageID, packageID) {
		return errors.New("peer-route facade binding identity is invalid")
	}
	facade.mu.Lock()
	defer facade.mu.Unlock()
	if _, found := facade.sessions[packageID]; !found {
		return fmt.Errorf("peer-route facade Package %s has no active session", packageID)
	}
	invocation.Intent = nil
	invocation.HostDecisions = nil
	invocation.SecretEnvironment = nil
	facade.bindings[leaseID] = runtimePeerRouteBinding{packageID: packageID, control: control, invocation: invocation}
	return nil
}

func (facade *runtimePeerRouteFacade) Unbind(packageID, leaseID string) {
	if facade == nil {
		return
	}
	facade.mu.Lock()
	if binding, found := facade.bindings[strings.TrimSpace(leaseID)]; found && strings.EqualFold(binding.packageID, strings.TrimSpace(packageID)) {
		delete(facade.bindings, strings.TrimSpace(leaseID))
	}
	facade.mu.Unlock()
}

func (facade *runtimePeerRouteFacade) Forward(ctx context.Context, request peerroute.FacadeRequest) peerroute.FacadeResponse {
	if err := request.Validate(); err != nil {
		return peerroute.ErrorFacadeResponse(request, "invalid peer-route facade request")
	}
	if facade == nil || facade.supervisor == nil {
		return peerroute.ErrorFacadeResponse(request, "peer-route facade is unavailable")
	}
	facade.mu.Lock()
	session, sessionFound := facade.sessions[request.PackageID]
	binding, bindingFound := facade.bindings[request.LeaseID]
	facade.mu.Unlock()
	if !sessionFound || subtle.ConstantTimeCompare([]byte(session), []byte(request.Session)) != 1 ||
		!bindingFound || !strings.EqualFold(binding.packageID, request.PackageID) {
		return peerroute.ErrorFacadeResponse(request, "peer-route facade is not authorized")
	}
	digest, err := peerroute.DecodeBodyDigest(request.BodySHA256)
	if err != nil {
		return peerroute.ErrorFacadeResponse(request, "peer-route body digest is invalid")
	}
	plan, err := binding.control.NewPeerGatewayForwardPlanDigest(request.LeaseID, request.Method, request.RequestURI, digest)
	if err != nil {
		return peerroute.ErrorFacadeResponse(request, "peer route is unavailable")
	}
	intent, err := networktarget.ConnectIntent(plan.TargetURL)
	if err != nil || intent.Protocol != "https" {
		return peerroute.ErrorFacadeResponse(request, "peer route target is invalid")
	}
	invocation, err := facade.supervisor.enforceInvocationHostCapability(ctx, binding.invocation, hostprotocol.CapabilityNetworkConnect, func(value *hostprotocol.EnforcementRequest) {
		value.Network = &intent
	})
	if err != nil || len(invocation.HostDecisions) == 0 {
		return peerroute.ErrorFacadeResponse(request, "peer route target was not permitted")
	}
	decision := invocation.HostDecisions[len(invocation.HostDecisions)-1]
	return peerroute.NewFacadeResponse(request, plan.TargetURL, peerroute.SigningHeaders{
		SourceNodeID: plan.Signing.SourceNodeID, RouteLeaseID: plan.Signing.RouteLeaseID,
		Timestamp: plan.Signing.Timestamp, Signature: plan.Signing.Signature,
	}, decision)
}

func (facade *runtimePeerRouteFacade) Clear() {
	if facade == nil {
		return
	}
	facade.mu.Lock()
	facade.sessions = map[string]string{}
	facade.bindings = map[string]runtimePeerRouteBinding{}
	facade.mu.Unlock()
}
