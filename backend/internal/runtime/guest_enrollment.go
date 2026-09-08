package runtime

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"
)

const guestEnrollmentPurpose = "guest-enrollment"

func (s *Supervisor) prepareVirtualMachineGuestEnrollment(load Manifest, driver *Driver) (string, error) {
	if driver == nil || driver.Kind != DriverVirtualMachine || driver.Hypervisor != HypervisorQEMU {
		return "", nil
	}
	s.guestEnrollmentMu.RLock()
	controlURL := s.guestEnrollmentURL
	s.guestEnrollmentMu.RUnlock()
	if controlURL == "" {
		return "", nil
	}
	control := s.store.ControlPlane()
	if control == nil {
		return "", ErrControlPlaneNotConfigured
	}
	resolved, err := control.ResolveLocalVirtualizerRuntime(driver.Hypervisor)
	if err != nil {
		return "", err
	}
	guest, err := control.ObserveLocalGuestComputer(load.ID, resolved.OrganizerPackageID, driver.Hypervisor, StatusStarting)
	if err != nil {
		return "", err
	}
	if guest.HostNodeID != "" {
		return "", nil
	}
	token, err := control.CreateLocalGuestEnrollment(guest.ID, 10*60)
	if err != nil {
		return "", err
	}
	bootstrap := GuestEnrollmentBootstrap{
		Token:           token.Token,
		EntityID:        token.EntityID,
		ParentNodeID:    token.ParentNodeID,
		GuestComputerID: token.GuestComputerID,
		ClaimURL:        controlURL + "/api/pairing/claim",
		InventoryURL:    controlURL + "/api/nodes/" + url.PathEscape(token.ParentNodeID) + "/computer/guests/" + url.PathEscape(token.GuestComputerID) + "/inventory",
		ExpiresAt:       token.ExpiresAt,
	}
	encoded, err := json.Marshal(bootstrap)
	if err != nil {
		return "", err
	}
	directory := qemuRuntimeDir(s.root, load.ID)
	if err := os.MkdirAll(directory, 0o700); err != nil {
		return "", err
	}
	path := guestEnrollmentBootstrapPath(s.root, load.ID)
	if err := os.WriteFile(path, encoded, 0o600); err != nil {
		return "", err
	}
	return path, nil
}

// ClearVirtualMachineGuestEnrollment removes the parent-side secret once the
// guest has successfully claimed it. It is safe to call repeatedly.
func (s *Supervisor) ClearVirtualMachineGuestEnrollment(loadID string) {
	if strings.TrimSpace(loadID) == "" {
		return
	}
	if err := os.Remove(guestEnrollmentBootstrapPath(s.root, loadID)); err != nil && !errors.Is(err, os.ErrNotExist) {
		s.store.AppendLog(loadID, "remove consumed guest enrollment bootstrap: %v", err)
	}
}

func guestEnrollmentBootstrapPath(root, loadID string) string {
	return filepath.Join(qemuRuntimeDir(root, loadID), "guest-enrollment.json")
}

// ClaimGuestEnrollment lets a guest's xalletd claim a bootstrap with its own
// persistent node key, seed its local entity record, publish its observed
// inventory, and submit that inventory back to its parent. It is safe to call
// only once: the parent token is single-use.
func (s *Server) ClaimGuestEnrollment(ctx context.Context, bootstrap GuestEnrollmentBootstrap) (NodeRecord, error) {
	if strings.TrimSpace(bootstrap.Token) == "" || strings.TrimSpace(bootstrap.EntityID) == "" ||
		strings.TrimSpace(bootstrap.ParentNodeID) == "" || strings.TrimSpace(bootstrap.GuestComputerID) == "" ||
		strings.TrimSpace(bootstrap.ClaimURL) == "" || strings.TrimSpace(bootstrap.InventoryURL) == "" {
		return NodeRecord{}, errors.New("guest enrollment bootstrap is incomplete")
	}
	identity, err := s.store.localIdentityForSigning()
	if err != nil {
		return NodeRecord{}, err
	}
	nodeInput := NodeRecordInput{
		NodeID:       identity.NodeID,
		EntityID:     bootstrap.EntityID,
		NodeKind:     NodeKindGuest,
		PeerRole:     PeerRoleSync,
		ParentNodeID: bootstrap.ParentNodeID,
		Placement:    NodePlacementDevice,
		Platform:     runtime.GOOS,
		Capabilities: []string{"core.runtime", "load.supervision", "load.replication"},
		PublicKey:    identity.PublicKey,
	}
	claim := PairingClaimInput{Token: bootstrap.Token, Node: nodeInput}
	privateKey, err := base64.RawStdEncoding.DecodeString(identity.PrivateKey)
	if err != nil || len(privateKey) != ed25519.PrivateKeySize {
		return NodeRecord{}, errors.New("guest local identity has no valid signing key")
	}
	claim.Signature = base64.RawStdEncoding.EncodeToString(
		ed25519.Sign(ed25519.PrivateKey(privateKey), []byte(pairingClaimSigningPayload(claim.Token, claim.Node))),
	)
	body, err := json.Marshal(claim)
	if err != nil {
		return NodeRecord{}, err
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, bootstrap.ClaimURL, bytes.NewReader(body))
	if err != nil {
		return NodeRecord{}, err
	}
	request.Header.Set("Content-Type", "application/json")
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		return NodeRecord{}, err
	}
	defer response.Body.Close()
	responseBody, _ := io.ReadAll(io.LimitReader(response.Body, 1<<20))
	if response.StatusCode < http.StatusOK || response.StatusCode >= http.StatusMultipleChoices {
		return NodeRecord{}, errors.New(strings.TrimSpace(string(responseBody)))
	}
	var result PairingClaimResult
	if err := json.Unmarshal(responseBody, &result); err != nil {
		return NodeRecord{}, err
	}
	if result.Node.NodeID != identity.NodeID || result.Node.EntityID != bootstrap.EntityID || result.Node.PublicKey != identity.PublicKey ||
		result.Node.TrustLevel != NodeTrustTrusted || result.GuestComputerID != bootstrap.GuestComputerID {
		return NodeRecord{}, errors.New("guest enrollment claim was not admitted for this guest Computer")
	}
	control := s.store.ControlPlane()
	if control == nil {
		return NodeRecord{}, ErrControlPlaneNotConfigured
	}
	if _, err := control.PutEntity(EntityInput{ID: bootstrap.EntityID, DisplayName: "Xallet guest entity"}); err != nil {
		return NodeRecord{}, err
	}
	if _, err := s.store.UpsertNode(NodeRecordInput{
		NodeID:       result.Node.NodeID,
		EntityID:     result.Node.EntityID,
		NodeKind:     result.Node.NodeKind,
		PeerRole:     result.Node.PeerRole,
		ParentNodeID: result.Node.ParentNodeID,
		Placement:    result.Node.Placement,
		Platform:     result.Node.Platform,
		Capabilities: result.Node.Capabilities,
		PublicKey:    result.Node.PublicKey,
		TrustLevel:   result.Node.TrustLevel,
		SyncCursor:   result.Node.SyncCursor,
	}); err != nil {
		return NodeRecord{}, err
	}
	inventory, err := s.PublishLocalRuntimeInventory(ctx)
	if err != nil {
		return NodeRecord{}, err
	}
	admission := GuestInventoryAdmissionInput{SourceNodeID: identity.NodeID, Inventory: inventory}
	admission.Signature = signGuestInventoryAdmission(privateKey, bootstrap.GuestComputerID, admission)
	payload, err := json.Marshal(admission)
	if err != nil {
		return NodeRecord{}, err
	}
	inventoryRequest, err := http.NewRequestWithContext(ctx, http.MethodPost, bootstrap.InventoryURL, bytes.NewReader(payload))
	if err != nil {
		return NodeRecord{}, err
	}
	inventoryRequest.Header.Set("Content-Type", "application/json")
	inventoryResponse, err := http.DefaultClient.Do(inventoryRequest)
	if err != nil {
		return NodeRecord{}, err
	}
	defer inventoryResponse.Body.Close()
	inventoryBody, _ := io.ReadAll(io.LimitReader(inventoryResponse.Body, 1<<20))
	if inventoryResponse.StatusCode < http.StatusOK || inventoryResponse.StatusCode >= http.StatusMultipleChoices {
		return NodeRecord{}, errors.New(strings.TrimSpace(string(inventoryBody)))
	}
	return result.Node, nil
}

// CreateLocalGuestEnrollment issues a host-only, one-time pairing token for a
// running guest Computer owned by this local Computer. The caller is expected
// to place the returned bootstrap in a guest-specific boot channel; it must
// never be written into a registry manifest or Computer inventory.
func (c *ControlPlane) CreateLocalGuestEnrollment(guestID string, ttlSeconds int) (PairingToken, error) {
	guestID = strings.TrimSpace(guestID)
	if guestID == "" {
		return PairingToken{}, errors.New("guest Computer id is required")
	}
	identity, err := c.store.LocalIdentity()
	if err != nil {
		return PairingToken{}, err
	}
	entity, err := c.GetEntity()
	if err != nil {
		return PairingToken{}, err
	}
	inventory, err := c.GetHostRuntimeInventory(identity.NodeID)
	if err != nil {
		return PairingToken{}, err
	}
	for _, guest := range inventory.Computer.GuestComputers {
		if guest.ID != guestID {
			continue
		}
		if guest.Status != string(StatusStarting) && guest.Status != string(StatusRunning) {
			return PairingToken{}, errors.New("guest Computer is not starting or running")
		}
		if guest.HostNodeID != "" {
			return PairingToken{}, errors.New("guest Computer is already bound to a host node")
		}
		return c.store.CreatePairingToken(PairingTokenInput{
			EntityID:         entity.ID,
			AllowedPeerRoles: []PeerRole{PeerRoleSync},
			TTLSeconds:       ttlSeconds,
			Purpose:          guestEnrollmentPurpose,
			ParentNodeID:     identity.NodeID,
			GuestComputerID:  guestID,
		})
	}
	return PairingToken{}, errors.New("guest Computer not found")
}

// AdmitLocalGuestEnrollment promotes the Sync peer produced by a valid guest
// enrollment claim and binds its Guest Node to the parent Computer. The
// one-time token is the explicit user-authorized proof of this association.
func (c *ControlPlane) AdmitLocalGuestEnrollment(token PairingToken, node NodeRecord) (ComputerGuest, error) {
	if token.Purpose != guestEnrollmentPurpose || token.ParentNodeID == "" || token.GuestComputerID == "" {
		return ComputerGuest{}, errors.New("pairing token is not a guest enrollment")
	}
	identity, err := c.store.LocalIdentity()
	if err != nil {
		return ComputerGuest{}, err
	}
	if token.ParentNodeID != identity.NodeID {
		return ComputerGuest{}, errors.New("guest enrollment belongs to another parent Computer")
	}
	if node.NodeID == "" || node.NodeID != token.PairedNodeID || !isRuntimePeer(node) || node.PeerRole != PeerRoleSync || node.TrustLevel != NodeTrustPaired {
		return ComputerGuest{}, errors.New("guest enrollment did not produce the expected paired sync peer")
	}
	entity, err := c.GetEntity()
	if err != nil {
		return ComputerGuest{}, err
	}
	if token.EntityID != entity.ID || node.EntityID != entity.ID {
		return ComputerGuest{}, errors.New("guest enrollment belongs to another entity")
	}
	trusted, err := c.store.UpsertNode(NodeRecordInput{
		NodeID:       node.NodeID,
		EntityID:     node.EntityID,
		NodeKind:     node.NodeKind,
		PeerRole:     node.PeerRole,
		ParentNodeID: node.ParentNodeID,
		Placement:    node.Placement,
		Platform:     node.Platform,
		Capabilities: node.Capabilities,
		PublicKey:    node.PublicKey,
		TrustLevel:   NodeTrustTrusted,
		SyncCursor:   node.SyncCursor,
	})
	if err != nil {
		return ComputerGuest{}, fmt.Errorf("trust guest host: %w", err)
	}
	guest, err := c.BindLocalGuestComputer(token.GuestComputerID, trusted.NodeID)
	if err != nil {
		return ComputerGuest{}, err
	}
	c.audit(entity.ID, "COMPUTER_GUEST_ADMITTED", token.GuestComputerID, map[string]any{
		"hostNodeId":   trusted.NodeID,
		"parentNodeId": identity.NodeID,
	})
	return guest, nil
}

// AcceptLocalGuestEnrollmentInventory accepts a signed, privacy-safe Computer
// inventory from an admitted guest. The guest cannot change the parent/guest
// binding through this endpoint.
func (c *ControlPlane) AcceptLocalGuestEnrollmentInventory(guestID, sourceNodeID string, inventory HostRuntimeInventory) error {
	guestID, sourceNodeID = strings.TrimSpace(guestID), strings.TrimSpace(sourceNodeID)
	identity, err := c.store.LocalIdentity()
	if err != nil {
		return err
	}
	parent, err := c.GetHostRuntimeInventory(identity.NodeID)
	if err != nil {
		return err
	}
	entity, err := c.GetEntity()
	if err != nil {
		return err
	}
	if parent.EntityID != entity.ID || inventory.NodeID != sourceNodeID || inventory.EntityID != entity.ID {
		return errors.New("guest inventory does not belong to this entity")
	}
	bound := false
	for _, guest := range parent.Computer.GuestComputers {
		if guest.ID == guestID && guest.Status == string(StatusRunning) && guest.HostNodeID == sourceNodeID {
			bound = true
			break
		}
	}
	if !bound {
		return errors.New("guest inventory source is not the active bound guest host")
	}
	node, found := c.store.GetNode(sourceNodeID)
	if !found || node.EntityID != entity.ID || !isRuntimePeer(node) || node.TrustLevel != NodeTrustTrusted {
		return ErrNodeNotTrusted
	}
	if err := c.applyHostRuntimeInventory(inventory); err != nil {
		return err
	}
	c.audit(entity.ID, "COMPUTER_GUEST_INVENTORY_ADMITTED", guestID, map[string]any{"hostNodeId": sourceNodeID})
	return nil
}

func verifyGuestInventoryAdmission(source NodeRecord, guestComputerID string, input GuestInventoryAdmissionInput) error {
	if input.SourceNodeID == "" || input.Signature == "" || input.Inventory.NodeID != input.SourceNodeID {
		return errors.New("guest inventory source, matching inventory node, and signature are required")
	}
	publicKey, err := base64.RawStdEncoding.DecodeString(source.PublicKey)
	if err != nil || len(publicKey) != ed25519.PublicKeySize {
		return errors.New("guest inventory source has no valid public key")
	}
	signature, err := base64.RawStdEncoding.DecodeString(input.Signature)
	if err != nil || len(signature) != ed25519.SignatureSize || !ed25519.Verify(ed25519.PublicKey(publicKey), []byte(guestInventoryAdmissionPayload(guestComputerID, input)), signature) {
		return errors.New("invalid guest inventory signature")
	}
	return nil
}

func signGuestInventoryAdmission(privateKey []byte, guestComputerID string, input GuestInventoryAdmissionInput) string {
	return base64.RawStdEncoding.EncodeToString(ed25519.Sign(ed25519.PrivateKey(privateKey), []byte(guestInventoryAdmissionPayload(guestComputerID, input))))
}

func guestInventoryAdmissionPayload(guestComputerID string, input GuestInventoryAdmissionInput) string {
	inventory, _ := json.Marshal(input.Inventory)
	return strings.Join([]string{
		"xallet-guest-inventory-v1",
		guestComputerID,
		input.SourceNodeID,
		strconv.FormatInt(input.Inventory.ObservedAt.UTC().UnixNano(), 10),
		string(inventory),
	}, "\n")
}

func isGuestEnrollmentInventoryPath(requestURL *url.URL) bool {
	parts := nodePathParts(requestURL)
	return len(parts) >= 5 && parts[0] != "" && parts[1] == "computer" && parts[2] == "guests" && parts[len(parts)-1] == "inventory" && strings.Join(parts[3:len(parts)-1], "/") != ""
}

func nodePathParts(requestURL *url.URL) []string {
	raw := strings.TrimPrefix(requestURL.EscapedPath(), "/api/nodes/")
	parts := strings.Split(raw, "/")
	for index, value := range parts {
		if decoded, err := url.PathUnescape(value); err == nil {
			parts[index] = decoded
		}
	}
	return parts
}

// ParseGuestEnrollmentBootstrap validates the small secret handoff read by a
// guest xalletd at startup. Callers should delete or unmount the source after
// the one-time claim succeeds.
func ParseGuestEnrollmentBootstrap(value []byte) (GuestEnrollmentBootstrap, error) {
	var bootstrap GuestEnrollmentBootstrap
	if err := json.Unmarshal(value, &bootstrap); err != nil {
		return GuestEnrollmentBootstrap{}, err
	}
	if !bootstrap.ExpiresAt.IsZero() && time.Now().UTC().After(bootstrap.ExpiresAt) {
		return GuestEnrollmentBootstrap{}, errors.New("guest enrollment bootstrap has expired")
	}
	return bootstrap, nil
}
