package runtime

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/xallet/xallet/protocol/nodecontrol"
	transportrpc "github.com/xallet/xallet/transport/rpc"
)

const (
	nodeControlEndpointCapability = "runtime.node.control.rpc"
	nodeControlEndpointScheme     = "xallet-rpc"
)

var errNodeControlEndpointUnavailable = errors.New("target Node has no enabled runtime.node.control.rpc endpoint")

// NewNodeControlRPCServer creates the authenticated Node-to-Node control
// listener for this xalletd. Its trust decision is evaluated for every TLS
// connection against paired Node records, so revocation takes effect without
// restarting the listener.
func (s *Server) NewNodeControlRPCServer(listener net.Listener) (*transportrpc.NodeControlServer, error) {
	if s == nil || s.store == nil {
		return nil, errors.New("Node-control RPC requires a configured runtime store")
	}
	if listener == nil {
		return nil, errors.New("Node-control RPC listener is required")
	}
	identity, err := s.store.localIdentityForSigning()
	if err != nil {
		return nil, err
	}
	certificate, err := nodeControlTLSCertificate(identity)
	if err != nil {
		return nil, fmt.Errorf("configure local Node-control RPC certificate: %w", err)
	}
	return transportrpc.NewNodeControlServer(transportrpc.NodeControlServerConfig{
		Listener: listener,
		NodeID:   identity.NodeID,
		TLSConfig: &tls.Config{
			Certificates: []tls.Certificate{certificate},
		},
		VerifyPeer: s.verifyNodeControlPeer,
		Handler:    s.handleNodeControlRequest,
	})
}

func nodeControlTLSCertificate(identity LocalNodeIdentity) (tls.Certificate, error) {
	privateKey, err := base64.RawStdEncoding.DecodeString(identity.PrivateKey)
	if err != nil || len(privateKey) != ed25519.PrivateKeySize {
		return tls.Certificate{}, errors.New("local Node has no valid signing key")
	}
	return transportrpc.TLSCertificate(identity.RPCCertificate, ed25519.PrivateKey(privateKey))
}

// verifyNodeControlPeer enforces the certificate pin exchanged at pairing.
// Matching a Node ID or public key alone is not enough: a certificate rotation
// must be explicitly admitted through the Node record before it can connect.
// The sole exception is a fresh guest certificate while an active one-time
// guest-enrollment token exists. That peer can reach only the claim operation,
// which binds this exact certificate before consuming the token.
func (s *Server) verifyNodeControlPeer(nodeID string, certificate *x509.Certificate) error {
	if s == nil || s.store == nil {
		return errors.New("Node-control RPC runtime is unavailable")
	}
	control, ok := s.routing()
	if !ok {
		return ErrControlPlaneNotConfigured
	}
	entity, err := control.GetEntity()
	if err != nil {
		return err
	}
	peer, found := s.store.GetNode(nodeID)
	if !found {
		if !s.store.hasActivePairingTokenPurpose(guestEnrollmentPurpose) {
			return ErrNodeNotTrusted
		}
		return validateGuestEnrollmentCandidateCertificate(nodeID, certificate)
	}
	if !isControlTrustedRuntimePeer(peer, entity.ID) {
		return ErrNodeNotTrusted
	}
	if err := validateRuntimeNodeRecordRPCCertificate(peer); err != nil {
		return err
	}
	pinned, err := transportrpc.ParseNodeCertificate(peer.RPCCertificate)
	if err != nil {
		return err
	}
	if certificate == nil || !bytes.Equal(pinned.Raw, certificate.Raw) {
		return errors.New("Node-control RPC certificate does not match the paired Node record")
	}
	return nil
}

func validateGuestEnrollmentCandidateCertificate(nodeID string, certificate *x509.Certificate) error {
	if certificate == nil {
		return errors.New("guest enrollment Node-control certificate is required")
	}
	publicKey, ok := certificate.PublicKey.(ed25519.PublicKey)
	if !ok {
		return errors.New("guest enrollment Node-control certificate must use Ed25519")
	}
	return transportrpc.ValidateNodeCertificate(
		base64.RawStdEncoding.EncodeToString(certificate.Raw), nodeID, publicKey, time.Now().UTC(),
	)
}

func (s *Server) trustedNodeControlPeer(control *ControlPlane, nodeID string) bool {
	if s == nil || s.store == nil || control == nil {
		return false
	}
	entity, err := control.GetEntity()
	if err != nil {
		return false
	}
	peer, found := s.store.GetNode(nodeID)
	return found && isControlTrustedRuntimePeer(peer, entity.ID)
}

// SetNodeControlAdvertiseURL records the mTLS endpoint that this runtime will
// publish on its local Node record. The endpoint intentionally has no HTTP
// path: the Node-control operation is selected solely by its wire contract.
func (s *Server) SetNodeControlAdvertiseURL(value string) error {
	value = strings.TrimSpace(value)
	if value != "" {
		if _, err := nodeControlEndpointAddress(value); err != nil {
			return err
		}
	}
	s.nodeControlAdvertiseURL = value
	if s.supervisor != nil {
		s.supervisor.SetGuestEnrollmentNodeControlURL(value)
	}
	return nil
}

// NodeControlAdvertiseURL returns a canonical Xallet Node-control endpoint for
// a known listener address. It is used by xalletd after the listener has bound
// its actual port, including when a development runtime uses port zero.
func NodeControlAdvertiseURL(host string, port int) (string, error) {
	host = strings.Trim(strings.TrimSpace(host), "[]")
	if host == "" || port <= 0 || port > 65535 {
		return "", errors.New("Node-control advertise host and port are required")
	}
	value := nodeControlEndpointScheme + "://" + net.JoinHostPort(host, strconv.Itoa(port))
	if _, err := nodeControlEndpointAddress(value); err != nil {
		return "", err
	}
	return value, nil
}

func nodeControlEndpointAddress(value string) (string, error) {
	parsed, err := url.Parse(strings.TrimSpace(value))
	if err != nil || parsed == nil || parsed.Scheme != nodeControlEndpointScheme ||
		parsed.Opaque != "" || parsed.Host == "" || parsed.User != nil ||
		parsed.Path != "" || parsed.RawQuery != "" || parsed.Fragment != "" {
		return "", errors.New("Node-control endpoint must use xallet-rpc://host:port without credentials, path, query, or fragment")
	}
	host, port, err := net.SplitHostPort(parsed.Host)
	if err != nil || strings.TrimSpace(host) == "" {
		return "", errors.New("Node-control endpoint must include a host and port")
	}
	portNumber, err := strconv.Atoi(port)
	if err != nil || portNumber <= 0 || portNumber > 65535 {
		return "", errors.New("Node-control endpoint has an invalid port")
	}
	return net.JoinHostPort(host, strconv.Itoa(portNumber)), nil
}

func (s *Server) nodeControlTarget(control *ControlPlane, targetNodeID string) (NodeRecord, string, error) {
	if s == nil {
		return NodeRecord{}, "", errors.New("Node-control routing is unavailable")
	}
	return nodeControlTarget(s.store, control, targetNodeID)
}

// nodeControlTarget resolves a selected Node-control endpoint from only the
// shared routing state. It intentionally does not require an HTTP Server: the
// control-plane replication worker is also a trusted-Node RPC client.
func nodeControlTarget(store *Store, control *ControlPlane, targetNodeID string) (NodeRecord, string, error) {
	if store == nil || control == nil {
		return NodeRecord{}, "", errors.New("Node-control routing is unavailable")
	}
	entity, err := control.GetEntity()
	if err != nil {
		return NodeRecord{}, "", err
	}
	target, found := store.GetNode(targetNodeID)
	if !found {
		return NodeRecord{}, "", ErrNodeNotFound
	}
	if !isControlTrustedRuntimePeer(target, entity.ID) {
		return NodeRecord{}, "", ErrNodeNotTrusted
	}
	endpoints, err := control.ListEndpoints(targetNodeID)
	if err != nil {
		return NodeRecord{}, "", err
	}
	for _, endpoint := range endpoints {
		if !endpoint.Enabled || endpoint.Capability != nodeControlEndpointCapability {
			continue
		}
		if err := validateRuntimeNodeRecordRPCCertificate(target); err != nil {
			return NodeRecord{}, "", err
		}
		address, err := nodeControlEndpointAddress(endpoint.URL)
		if err != nil {
			return NodeRecord{}, "", fmt.Errorf("invalid Node-control endpoint for %s: %w", targetNodeID, err)
		}
		return target, address, nil
	}
	return NodeRecord{}, "", errNodeControlEndpointUnavailable
}

// callNodeControl returns used=false only when a target has not yet published
// a Node-control endpoint. That allows the current HTTP control route to stay
// available during the development migration without weakening a selected RPC
// endpoint: malformed or rejected RPC endpoints fail closed.
func (s *Server) callNodeControl(
	ctx context.Context,
	control *ControlPlane,
	targetNodeID, operation, requestID string,
	payload any,
	result any,
) (used bool, err error) {
	if s == nil {
		return true, errors.New("Node-control routing is unavailable")
	}
	return callNodeControl(s.store, ctx, control, targetNodeID, operation, requestID, payload, result)
}

// callNodeControl performs a pinned mTLS request using the local Node identity
// owned by the shared Store. It is available to control-plane workers as well
// as HTTP-facing server actions.
func callNodeControl(
	store *Store,
	ctx context.Context,
	control *ControlPlane,
	targetNodeID, operation, requestID string,
	payload any,
	result any,
) (used bool, err error) {
	target, address, err := nodeControlTarget(store, control, targetNodeID)
	if errors.Is(err, errNodeControlEndpointUnavailable) {
		return false, nil
	}
	if err != nil {
		return true, err
	}
	identity, err := store.localIdentityForSigning()
	if err != nil {
		return true, err
	}
	certificate, err := nodeControlTLSCertificate(identity)
	if err != nil {
		return true, err
	}
	rootCAs, err := transportrpc.CertificatePool(target.RPCCertificate)
	if err != nil {
		return true, err
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return true, err
	}
	request := nodecontrol.Request{
		Protocol:     nodecontrol.ProtocolVersion,
		RequestID:    strings.TrimSpace(requestID),
		SourceNodeID: identity.NodeID,
		TargetNodeID: target.NodeID,
		Operation:    operation,
		Payload:      body,
	}
	if ctx != nil {
		if deadline, found := ctx.Deadline(); found {
			request.Deadline = deadline.UTC()
		}
	}
	response, err := transportrpc.CallNodeControl(ctx, transportrpc.ClientConfig{
		Address:              address,
		ExpectedServerNodeID: target.NodeID,
		TLSConfig: &tls.Config{
			Certificates: []tls.Certificate{certificate},
			RootCAs:      rootCAs,
			ServerName:   transportrpc.NodeCertificateServerName,
		},
	}, request)
	if err != nil {
		return true, err
	}
	if !response.OK {
		if response.Error == nil || strings.TrimSpace(response.Error.Message) == "" {
			return true, errors.New("Node-control RPC request was rejected")
		}
		return true, fmt.Errorf("Node-control RPC %s rejected: %s", operation, response.Error.Message)
	}
	if result != nil {
		if len(response.Payload) == 0 {
			return true, errors.New("Node-control RPC response payload is required")
		}
		if err := json.Unmarshal(response.Payload, result); err != nil {
			return true, fmt.Errorf("decode Node-control RPC response: %w", err)
		}
	}
	return true, nil
}

func (c *ControlPlane) callNodeControl(
	ctx context.Context,
	targetNodeID, operation, requestID string,
	payload any,
	result any,
) (used bool, err error) {
	if c == nil {
		return true, errors.New("Node-control routing is unavailable")
	}
	return callNodeControl(c.store, ctx, c, targetNodeID, operation, requestID, payload, result)
}

func (s *Server) handleNodeControlRequest(ctx context.Context, request nodecontrol.Request) nodecontrol.Response {
	peerNodeID, authenticated := transportrpc.PeerNodeID(ctx)
	if !authenticated || peerNodeID != request.SourceNodeID {
		return nodecontrol.NewErrorResponse(request, "peer_mismatch", "TLS peer does not match the Node-control source", false)
	}
	control, ok := s.routing()
	if !ok {
		return nodecontrol.NewErrorResponse(request, "unavailable", "Node-control routing is unavailable", true)
	}
	if request.Operation != nodecontrol.OperationGuestEnrollmentClaim && !s.trustedNodeControlPeer(control, peerNodeID) {
		return nodecontrol.NewErrorResponse(request, "untrusted_peer", "Node-control operation requires an admitted trusted Node", false)
	}
	switch request.Operation {
	case nodecontrol.OperationGuestEnrollmentClaim:
		var input PairingClaimInput
		if err := decodeNodeControlPayload(request.Payload, &input); err != nil {
			return nodeControlPayloadError(request, err)
		}
		if input.Node.NodeID != peerNodeID {
			return nodecontrol.NewErrorResponse(request, "peer_mismatch", "Guest enrollment claim Node does not match the TLS peer", false)
		}
		certificate, presented := transportrpc.PeerCertificate(ctx)
		if !presented {
			return nodecontrol.NewErrorResponse(request, "peer_mismatch", "Guest enrollment claim certificate is unavailable", false)
		}
		claimedCertificate, err := transportrpc.ParseNodeCertificate(input.Node.RPCCertificate)
		if err != nil || !bytes.Equal(claimedCertificate.Raw, certificate.Raw) {
			return nodecontrol.NewErrorResponse(request, "peer_mismatch", "Guest enrollment claim certificate does not match the TLS peer", false)
		}
		token, active := s.store.pairingToken(input.Token)
		if !active || token.Purpose != guestEnrollmentPurpose {
			return nodecontrol.NewErrorResponse(request, "request_rejected", "Guest enrollment token is not active", false)
		}
		result, err := s.acceptPairingClaim(input)
		return nodeControlValueResponse(request, result, err)
	case nodecontrol.OperationGuestEnrollmentInventory:
		var input guestEnrollmentInventoryRPCInput
		if err := decodeNodeControlPayload(request.Payload, &input); err != nil {
			return nodeControlPayloadError(request, err)
		}
		if strings.TrimSpace(input.GuestComputerID) == "" {
			return nodecontrol.NewErrorResponse(request, "invalid_payload", "Guest Computer ID is required", false)
		}
		if input.Admission.SourceNodeID != peerNodeID {
			return nodecontrol.NewErrorResponse(request, "peer_mismatch", "Guest inventory source does not match the TLS peer", false)
		}
		err := s.acceptGuestEnrollmentInventory(ctx, control, input.GuestComputerID, input.Admission)
		return nodeControlValueResponse(request, map[string]any{"accepted": err == nil, "guestComputerId": input.GuestComputerID}, err)
	case nodecontrol.OperationVolumeSnapshotHandoffAttest:
		var input nodecontrol.VolumeSnapshotHandoffAttestationRequest
		if err := decodeNodeControlPayload(request.Payload, &input); err != nil {
			return nodeControlPayloadError(request, err)
		}
		if err := input.Validate(); err != nil {
			return nodeControlPayloadError(request, err)
		}
		if input.Attestation.ComputerNodeID != peerNodeID {
			return nodecontrol.NewErrorResponse(request, "peer_mismatch", "Snapshot handoff attestation Computer does not match the TLS peer", false)
		}
		result, err := s.acceptVolumeSnapshotHandoffAttestation(
			ctx, input.VolumeID, input.SnapshotID, input.HandoffID,
			pocketVolumeSnapshotHandoffAttestationFromNodeControl(input.Attestation),
		)
		return nodeControlValueResponse(request, result, err)
	case nodecontrol.OperationLoadCommand:
		var input RemoteLoadCommandInput
		if err := decodeNodeControlPayload(request.Payload, &input); err != nil {
			return nodeControlPayloadError(request, err)
		}
		if input.SourceNodeID != peerNodeID {
			return nodecontrol.NewErrorResponse(request, "peer_mismatch", "Load command source does not match the TLS peer", false)
		}
		record, _, err := s.acceptRemoteLoadCommand(ctx, control, input)
		return nodeControlValueResponse(request, record, err)
	case nodecontrol.OperationLoadLogs:
		var input RemoteLoadLogInput
		if err := decodeNodeControlPayload(request.Payload, &input); err != nil {
			return nodeControlPayloadError(request, err)
		}
		if input.SourceNodeID != peerNodeID {
			return nodecontrol.NewErrorResponse(request, "peer_mismatch", "Load log source does not match the TLS peer", false)
		}
		result, err := s.acceptRemoteLoadLogs(ctx, control, input)
		return nodeControlValueResponse(request, result, err)
	case nodecontrol.OperationLoadExec:
		var input RemoteLoadExecInput
		if err := decodeNodeControlPayload(request.Payload, &input); err != nil {
			return nodeControlPayloadError(request, err)
		}
		if input.SourceNodeID != peerNodeID {
			return nodecontrol.NewErrorResponse(request, "peer_mismatch", "Load execution source does not match the TLS peer", false)
		}
		result, err := s.acceptRemoteLoadExec(ctx, control, input)
		return nodeControlValueResponse(request, result, err)
	case nodecontrol.OperationReplicationPull:
		var input nodecontrol.ReplicationPullRequest
		if err := decodeNodeControlPayload(request.Payload, &input); err != nil {
			return nodeControlPayloadError(request, err)
		}
		if err := input.Validate(); err != nil {
			return nodeControlPayloadError(request, err)
		}
		if input.SourceNodeID != peerNodeID {
			return nodecontrol.NewErrorResponse(request, "peer_mismatch", "Replication pull source does not match the TLS peer", false)
		}
		response, err := s.acceptReplicationPull(control, replicationPullInput{
			SourceNodeID: input.SourceNodeID,
			After:        input.After,
			Limit:        input.Limit,
			Signature:    input.Signature,
		})
		return nodeControlValueResponse(request, replicationPullResponseToNodeControl(response), err)
	case nodecontrol.OperationReplicationPush:
		var input nodecontrol.ReplicationPushRequest
		if err := decodeNodeControlPayload(request.Payload, &input); err != nil {
			return nodeControlPayloadError(request, err)
		}
		if err := input.Validate(); err != nil {
			return nodeControlPayloadError(request, err)
		}
		if input.SourceNodeID != peerNodeID {
			return nodecontrol.NewErrorResponse(request, "peer_mismatch", "Replication push source does not match the TLS peer", false)
		}
		result, err := s.acceptReplicationPush(ctx, control, replicationPushRequestFromNodeControl(input))
		return nodeControlValueResponse(request, replicationPushResponseToNodeControl(result), err)
	case nodecontrol.OperationWorkerHandoffPrepare:
		var input WorkerHandoffCommandInput
		if err := decodeNodeControlPayload(request.Payload, &input); err != nil {
			return nodeControlPayloadError(request, err)
		}
		if input.Request.SourceNodeID != peerNodeID {
			return nodecontrol.NewErrorResponse(request, "peer_mismatch", "Worker handoff source does not match the TLS peer", false)
		}
		record, _, err := s.acceptWorkerHandoffCommand(ctx, control, input)
		return nodeControlValueResponse(request, record, err)
	case nodecontrol.OperationWorkerHandoffActivate:
		var input WorkerHandoffActivationInput
		if err := decodeNodeControlPayload(request.Payload, &input); err != nil {
			return nodeControlPayloadError(request, err)
		}
		if input.SourceNodeID != peerNodeID {
			return nodecontrol.NewErrorResponse(request, "peer_mismatch", "Worker handoff activation source does not match the TLS peer", false)
		}
		record, err := s.activateWorkerHandoff(ctx, control, input)
		return nodeControlValueResponse(request, record, err)
	case nodecontrol.OperationWorkerHandoffCancel:
		var input WorkerHandoffCancelInput
		if err := decodeNodeControlPayload(request.Payload, &input); err != nil {
			return nodeControlPayloadError(request, err)
		}
		if input.SourceNodeID != peerNodeID {
			return nodecontrol.NewErrorResponse(request, "peer_mismatch", "Worker handoff cancellation source does not match the TLS peer", false)
		}
		record, err := s.cancelRemoteWorkerHandoff(ctx, control, input)
		return nodeControlValueResponse(request, record, err)
	default:
		return nodecontrol.NewErrorResponse(request, "unsupported_operation", "Node-control operation is not supported", false)
	}
}

func decodeNodeControlPayload(body json.RawMessage, value any) error {
	if len(body) == 0 {
		return errors.New("Node-control payload is required")
	}
	decoder := json.NewDecoder(bytes.NewReader(body))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(value); err != nil {
		return err
	}
	var trailing any
	if err := decoder.Decode(&trailing); err == io.EOF {
		return nil
	} else if err == nil {
		return errors.New("Node-control payload must contain exactly one JSON value")
	} else {
		return fmt.Errorf("Node-control payload has trailing data: %w", err)
	}
}

func nodeControlPayloadError(request nodecontrol.Request, err error) nodecontrol.Response {
	return nodecontrol.NewErrorResponse(request, "invalid_payload", err.Error(), false)
}

func nodeControlValueResponse(request nodecontrol.Request, value any, err error) nodecontrol.Response {
	if err != nil {
		return nodecontrol.NewErrorResponse(request, "request_rejected", err.Error(), false)
	}
	payload, err := json.Marshal(value)
	if err != nil {
		return nodecontrol.NewErrorResponse(request, "response_error", err.Error(), true)
	}
	return nodecontrol.NewResponse(request, payload)
}
