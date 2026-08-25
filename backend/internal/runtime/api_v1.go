package runtime

import (
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"net/http"
	"sort"
	"strings"
	"time"

	packagekernel "github.com/akive/xallet/backend/kernel"
	packageprotocol "github.com/akive/xallet/backend/protocol"
)

//go:embed openapi_v1.json
var v1OpenAPI []byte

type v1Envelope struct {
	Data any `json:"data"`
}

type v1CollectionEnvelope struct {
	Data       any    `json:"data"`
	NextCursor string `json:"nextCursor,omitempty"`
}

type v1ErrorEnvelope struct {
	Error struct {
		Code    string `json:"code"`
		Message string `json:"message"`
		Details any    `json:"details,omitempty"`
	} `json:"error"`
}

type V1Connection struct {
	ID           string    `json:"id"`
	Kind         string    `json:"kind"`
	Name         string    `json:"name"`
	Status       string    `json:"status"`
	Provider     string    `json:"provider,omitempty"`
	ComputerID   string    `json:"computerId,omitempty"`
	Capabilities []string  `json:"capabilities,omitempty"`
	UpdatedAt    time.Time `json:"updatedAt"`
}

type V1Permission struct {
	ID        string    `json:"id"`
	Kind      string    `json:"kind"`
	Name      string    `json:"name"`
	Status    string    `json:"status"`
	Subject   string    `json:"subject,omitempty"`
	Actions   []string  `json:"actions,omitempty"`
	Approval  string    `json:"approval,omitempty"`
	UpdatedAt time.Time `json:"updatedAt"`
}

type V1Capability struct {
	ID           string    `json:"id"`
	Kind         string    `json:"kind"`
	Name         string    `json:"name"`
	Status       string    `json:"status"`
	Title        string    `json:"title"`
	Summary      string    `json:"summary"`
	NextAction   string    `json:"nextAction,omitempty"`
	ComputerID   string    `json:"computerId,omitempty"`
	Capabilities []string  `json:"capabilities,omitempty"`
	UpdatedAt    time.Time `json:"updatedAt"`
}

type V1CapabilityReason struct {
	Type       string `json:"type"`
	Message    string `json:"message"`
	PackageID  string `json:"packageId,omitempty"`
	ComputerID string `json:"computerId,omitempty"`
	Role       string `json:"role,omitempty"`
	Status     string `json:"status,omitempty"`
	Capability string `json:"capability,omitempty"`
}

type V1ResolutionStep struct {
	Kind    string `json:"kind"`
	ID      string `json:"id"`
	Role    string `json:"role,omitempty"`
	Status  string `json:"status,omitempty"`
	Outcome string `json:"outcome"`
	Message string `json:"message"`
}

type V1CapabilityResolution struct {
	Status            string             `json:"status"`
	SelectedPackageID string             `json:"selectedPackageId,omitempty"`
	SelectedNodeID    string             `json:"selectedNodeId,omitempty"`
	Steps             []V1ResolutionStep `json:"steps"`
}

type V1CapabilityExplanation struct {
	Capability V1Capability           `json:"capability"`
	Reasons    []V1CapabilityReason   `json:"reasons"`
	Resolution V1CapabilityResolution `json:"resolution"`
}

// V1ComputerSoftware is the safe, product-level view of software Xallet
// observed on a Computer. Every software unit is a Package; role-bearing
// Packages can be installed evidence, execution environments, or active work
// definitions. Workers and Containers are separate live observations.
type V1ComputerSoftware struct {
	Packages      []V1SoftwarePackage   `json:"packages"`
	Workers       []V1SoftwareWorker    `json:"workers"`
	Containers    []V1SoftwareContainer `json:"containers"`
	Installations []V1Installation      `json:"installations"`
	Relations     []V1SoftwareRelation  `json:"relations"`
}

type V1SoftwarePackage struct {
	ID                  string        `json:"id"`
	Name                string        `json:"name"`
	Roles               []PackageRole `json:"roles"`
	SourceKind          string        `json:"sourceKind,omitempty"`
	Version             string        `json:"version,omitempty"`
	InstalledBy         string        `json:"installedBy,omitempty"`
	RuntimeID           string        `json:"runtimeId,omitempty"`
	Capabilities        []string      `json:"capabilities,omitempty"`
	Status              string        `json:"status,omitempty"`
	Ownership           string        `json:"ownership,omitempty"`
	Provides            []string      `json:"provides,omitempty"`
	ObservedByPackageID string        `json:"observedByPackageId"`
	ObservedAt          time.Time     `json:"observedAt"`
}

type V1Installation struct {
	ID                  string    `json:"id"`
	Name                string    `json:"name"`
	Version             string    `json:"version,omitempty"`
	Status              string    `json:"status"`
	PackageID           string    `json:"packageId"`
	Provides            []string  `json:"provides,omitempty"`
	ObservedByPackageID string    `json:"observedByPackageId"`
	ObservedAt          time.Time `json:"observedAt"`
}

type V1SoftwareWorker struct {
	ID                  string    `json:"id"`
	PackageID           string    `json:"packageId"`
	BuilderPackageID    string    `json:"builderPackageId,omitempty"`
	ContainerID         string    `json:"containerId,omitempty"`
	ManagerPackageID    string    `json:"managerPackageId,omitempty"`
	Status              string    `json:"status"`
	Health              string    `json:"health,omitempty"`
	Ownership           string    `json:"ownership,omitempty"`
	ObservedByPackageID string    `json:"observedByPackageId"`
	ObservedAt          time.Time `json:"observedAt"`
}

type V1SoftwareContainer struct {
	ID                  string    `json:"id"`
	ManagerPackageID    string    `json:"managerPackageId"`
	RuntimeID           string    `json:"runtimeId,omitempty"`
	Status              string    `json:"status"`
	Health              string    `json:"health,omitempty"`
	Ownership           string    `json:"ownership,omitempty"`
	ObservedByPackageID string    `json:"observedByPackageId"`
	ObservedAt          time.Time `json:"observedAt"`
}

type V1SoftwareRelation struct {
	From                string    `json:"from"`
	To                  string    `json:"to"`
	Kind                string    `json:"kind"`
	Evidence            []string  `json:"evidence,omitempty"`
	Confidence          string    `json:"confidence,omitempty"`
	ObservedByPackageID string    `json:"observedByPackageId"`
	ObservedAt          time.Time `json:"observedAt"`
}

// V1CompositionView is the safe public projection of the active Package
// composition. It deliberately omits executable paths, artifact URLs,
// permissions, secret references, and other host-local manifest details.
type V1CompositionView struct {
	APIVersion           string                        `json:"apiVersion,omitempty"`
	Kind                 string                        `json:"kind,omitempty"`
	ID                   string                        `json:"id,omitempty"`
	Configured           bool                          `json:"configured"`
	Packages             []CompositionPackageReference `json:"packages,omitempty"`
	RequiredCapabilities []string                      `json:"requiredCapabilities,omitempty"`
	ActivePackages       []V1CompositionPackage        `json:"activePackages"`
}

type V1CompositionPackage struct {
	ID           string        `json:"id"`
	Name         string        `json:"name,omitempty"`
	Version      string        `json:"version"`
	Trust        PackageTrust  `json:"trust"`
	Roles        []PackageRole `json:"roles"`
	Kinds        []string      `json:"kinds"`
	Surfaces     []string      `json:"surfaces,omitempty"`
	Capabilities []string      `json:"capabilities,omitempty"`
	Provides     []string      `json:"provides,omitempty"`
}

type V1ComputerDetail struct {
	ComputerMonitorEntry
	Software V1ComputerSoftware `json:"software"`
}

type V1Activity struct {
	ID         string    `json:"id"`
	Kind       string    `json:"kind"`
	Title      string    `json:"title"`
	Summary    string    `json:"summary"`
	Subject    string    `json:"subject,omitempty"`
	Action     string    `json:"action,omitempty"`
	Message    string    `json:"message,omitempty"`
	OccurredAt time.Time `json:"occurredAt"`
}

type v1ActionInput struct {
	Action string          `json:"action"`
	Input  json.RawMessage `json:"input,omitempty"`
}

type v1EntitySecurityActionInput struct {
	Action     string          `json:"action"`
	IdentityID string          `json:"identityId,omitempty"`
	Label      string          `json:"label,omitempty"`
	CeremonyID string          `json:"ceremonyId,omitempty"`
	Response   json.RawMessage `json:"response,omitempty"`
	Passphrase string          `json:"passphrase,omitempty"`
}

type v1EntityRecoveryImportInput struct {
	Profile       ProfileInput         `json:"profile,omitempty"`
	Identity      ProfileIdentityInput `json:"identity,omitempty"`
	Security      EntitySecurityInput  `json:"security,omitempty"`
	Passphrase    string               `json:"passphrase,omitempty"`
	IdentityLabel string               `json:"identityLabel,omitempty"`
	Bundle        EntityRecoveryBundle `json:"bundle,omitempty"`
}

type v1ConnectionInput struct {
	Kind              string            `json:"kind"`
	AdapterID         string            `json:"adapterId,omitempty"`
	Provider          string            `json:"provider,omitempty"`
	ProviderAccountID string            `json:"providerAccountId,omitempty"`
	Name              string            `json:"name,omitempty"`
	Status            AccountLinkStatus `json:"status,omitempty"`
	Metadata          map[string]any    `json:"metadata,omitempty"`
}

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

func (s *Server) handleV1(w http.ResponseWriter, r *http.Request) {
	path := strings.Trim(strings.TrimPrefix(r.URL.Path, "/v1"), "/")
	if path == "" {
		v1Write(w, map[string]any{
			"api": "xallet-api-v1", "resources": []string{"entity", "connections", "pockets", "loads", "worker-handoffs", "permissions", "computers", "composition", "capabilities", "activity", "operations"},
		}, http.StatusOK)
		return
	}
	if path == "openapi.json" && r.Method == http.MethodGet {
		w.Header().Set("Content-Type", "application/vnd.oai.openapi+json;version=3.1")
		_, _ = w.Write(v1OpenAPI)
		return
	}
	parts := strings.Split(path, "/")
	switch parts[0] {
	case "entity":
		s.handleV1Entity(w, r, parts)
	case "connections":
		s.handleV1Connections(w, r, parts)
	case "pockets":
		s.handleV1Pockets(w, r, parts)
	case "loads":
		s.handleV1Loads(w, r, parts)
	case "worker-handoffs":
		s.handleV1WorkerHandoffs(w, r, parts)
	case "permissions":
		s.handleV1Permissions(w, r, parts)
	case "computers":
		s.handleV1Computers(w, r, parts)
	case "composition":
		s.handleV1Composition(w, r, parts)
	case "capabilities":
		s.handleV1Capabilities(w, r, parts)
	case "activity":
		s.handleV1Activity(w, r, parts)
	case "operations":
		s.handleV1Operations(w, r, parts)
	default:
		v1Error(w, http.StatusNotFound, "not_found", "v1 resource not found", nil)
	}
}

func (s *Server) handleV1Entity(w http.ResponseWriter, r *http.Request, parts []string) {
	if len(parts) == 2 && parts[1] == "recovery" && r.Method == http.MethodPost {
		s.handleV1EntityRecoveryImport(w, r)
		return
	}
	if len(parts) == 2 && parts[1] == "security" && r.Method == http.MethodGet {
		s.handleV1EntitySecurity(w, r)
		return
	}
	if len(parts) == 3 && parts[1] == "security" && parts[2] == "actions" && r.Method == http.MethodPost {
		s.handleV1EntitySecurityAction(w, r)
		return
	}
	if len(parts) == 3 && parts[1] == "security" && parts[2] == "authentication" && r.Method == http.MethodPost {
		s.handleV1EntityPasskeyAuthentication(w, r)
		return
	}
	if len(parts) != 1 {
		v1Error(w, http.StatusNotFound, "not_found", "resource not found", nil)
		return
	}
	control, ok := s.routing()
	if !ok {
		v1Error(w, http.StatusServiceUnavailable, "unavailable", "xallet control plane is unavailable", nil)
		return
	}
	switch r.Method {
	case http.MethodGet:
		value, err := control.ProfileSetup()
		if err != nil {
			v1ControlError(w, err)
			return
		}
		v1Write(w, value, http.StatusOK)
	case http.MethodPut:
		var input ProfileSetupInput
		if !v1Decode(w, r, &input) {
			return
		}
		value, err := control.EstablishProfile(input)
		if err != nil {
			v1ControlError(w, err)
			return
		}
		inventory, inventoryErr := s.PublishLocalRuntimeInventory(r.Context())
		if inventoryErr != nil {
			value.ComputerRegistration = EntityComputerRegistration{Status: "deferred", Message: "Xallet will retry this Computer's registration shortly"}
			control.audit(value.Entity.ID, "COMPUTER_REGISTRATION_DEFERRED", "", map[string]any{"reason": "initial inventory unavailable"})
		} else {
			value.ComputerRegistration = EntityComputerRegistration{Status: "ready", ComputerID: inventory.NodeID, Message: "This Computer is ready"}
		}
		v1Write(w, value, http.StatusOK)
	default:
		v1MethodNotAllowed(w)
	}
}

func (s *Server) handleV1EntityRecoveryImport(w http.ResponseWriter, r *http.Request) {
	control, ok := s.routing()
	if !ok {
		v1Error(w, http.StatusServiceUnavailable, "unavailable", "xallet control plane is unavailable", nil)
		return
	}
	var input v1EntityRecoveryImportInput
	if !v1Decode(w, r, &input) {
		return
	}
	var setup ProfileSetup
	var err error
	if strings.TrimSpace(input.Security.RecoveryPhrase) != "" {
		if input.Profile.DisplayName == "" {
			v1Error(w, http.StatusBadRequest, "invalid_input", "profile displayName is required when restoring a recovery phrase", nil)
			return
		}
		setup, err = control.EstablishProfile(ProfileSetupInput{Profile: input.Profile, Identity: input.Identity, Security: input.Security})
	} else {
		setup, err = control.ImportEntityRecoveryBundle(input.Bundle, input.Passphrase, input.IdentityLabel)
	}
	if err != nil {
		v1ControlError(w, err)
		return
	}
	inventory, inventoryErr := s.PublishLocalRuntimeInventory(r.Context())
	if inventoryErr != nil {
		setup.ComputerRegistration = EntityComputerRegistration{Status: "deferred", Message: "Xallet will retry this Computer's registration shortly"}
		control.audit(setup.Entity.ID, "COMPUTER_REGISTRATION_DEFERRED", "", map[string]any{"reason": "recovered Entity inventory unavailable"})
	} else {
		setup.ComputerRegistration = EntityComputerRegistration{Status: "ready", ComputerID: inventory.NodeID, Message: "This Computer is ready"}
	}
	v1Write(w, setup, http.StatusCreated)
}

func (s *Server) handleV1EntitySecurity(w http.ResponseWriter, _ *http.Request) {
	control, ok := s.routing()
	if !ok {
		v1Error(w, http.StatusServiceUnavailable, "unavailable", "xallet control plane is unavailable", nil)
		return
	}
	setup, err := control.ProfileSetup()
	if err != nil {
		v1ControlError(w, err)
		return
	}
	count, err := control.IdentityPasskeyCount(setup.Identity.ID)
	if err != nil {
		v1ControlError(w, err)
		return
	}
	v1Write(w, map[string]any{"entity": setup.Security, "identity": map[string]any{"id": setup.Identity.ID, "passkeyCount": count, "passkeyRequired": true}, "passkey": map[string]any{"rpId": s.passkeyRPID, "origins": s.passkeyOrigins}}, http.StatusOK)
}

func (s *Server) handleV1EntitySecurityAction(w http.ResponseWriter, r *http.Request) {
	control, ok := s.routing()
	if !ok {
		v1Error(w, http.StatusServiceUnavailable, "unavailable", "xallet control plane is unavailable", nil)
		return
	}
	var request v1EntitySecurityActionInput
	if !v1Decode(w, r, &request) {
		return
	}
	switch request.Action {
	case "export-recovery-kit":
		descriptor, err := control.EntityRecoveryDescriptor()
		if err != nil {
			v1ControlError(w, err)
			return
		}
		v1Write(w, map[string]any{"fileName": "xallet-entity-" + descriptor.EntityID + ".recovery-kit.json", "contentType": "application/vnd.xallet.entity-recovery-kit+json", "descriptor": descriptor}, http.StatusOK)
	case "export-recovery-file":
		bundle, err := control.ExportEntityRecoveryBundle(request.Passphrase)
		if err != nil {
			v1ControlError(w, err)
			return
		}
		v1Write(w, map[string]any{"fileName": "xallet-entity-" + bundle.EntityID + ".recovery.json", "contentType": "application/vnd.xallet.entity-recovery+json", "bundle": bundle}, http.StatusOK)
	case "begin-passkey-registration":
		identityID := strings.TrimSpace(request.IdentityID)
		if identityID == "" {
			setup, err := control.ProfileSetup()
			if err != nil {
				v1ControlError(w, err)
				return
			}
			identityID = setup.Identity.ID
		}
		ceremonyID, options, err := s.BeginIdentityPasskeyRegistration(identityID)
		if err != nil {
			v1ControlError(w, err)
			return
		}
		v1Write(w, map[string]any{"ceremonyId": ceremonyID, "publicKey": options}, http.StatusOK)
	case "finish-passkey-registration":
		value, err := s.FinishIdentityPasskeyRegistration(request.CeremonyID, request.Label, request.Response)
		if err != nil {
			v1ControlError(w, err)
			return
		}
		v1Write(w, value, http.StatusCreated)
	default:
		v1Error(w, http.StatusBadRequest, "unsupported_action", "Entity security actions are export-recovery-file, begin-passkey-registration, or finish-passkey-registration", nil)
	}
}

func (s *Server) handleV1EntityPasskeyAuthentication(w http.ResponseWriter, r *http.Request) {
	control, ok := s.routing()
	if !ok {
		v1Error(w, http.StatusServiceUnavailable, "unavailable", "xallet control plane is unavailable", nil)
		return
	}
	var request v1EntitySecurityActionInput
	if !v1Decode(w, r, &request) {
		return
	}
	switch request.Action {
	case "begin":
		identityID := strings.TrimSpace(request.IdentityID)
		if identityID == "" {
			setup, err := control.ProfileSetup()
			if err != nil {
				v1ControlError(w, err)
				return
			}
			identityID = setup.Identity.ID
		}
		ceremonyID, options, err := s.BeginIdentityPasskeyAuthentication(identityID)
		if err != nil {
			v1ControlError(w, err)
			return
		}
		v1Write(w, map[string]any{"ceremonyId": ceremonyID, "publicKey": options}, http.StatusOK)
	case "finish":
		session, err := s.FinishIdentityPasskeyAuthentication(request.CeremonyID, request.Response)
		if err != nil {
			v1ControlError(w, err)
			return
		}
		v1Write(w, session, http.StatusCreated)
	default:
		v1Error(w, http.StatusBadRequest, "unsupported_action", "passkey authentication actions are begin or finish", nil)
	}
}

func (s *Server) handleV1Connections(w http.ResponseWriter, r *http.Request, parts []string) {
	control, ok := s.routing()
	if !ok {
		v1Error(w, http.StatusServiceUnavailable, "unavailable", "xallet control plane is unavailable", nil)
		return
	}
	if len(parts) == 1 {
		switch r.Method {
		case http.MethodGet:
			values, err := s.v1Connections(control)
			if err != nil {
				v1ControlError(w, err)
				return
			}
			v1Collection(w, values)
		case http.MethodPost:
			var input v1ConnectionInput
			if !v1Decode(w, r, &input) {
				return
			}
			if input.Kind != "account" {
				v1Error(w, http.StatusBadRequest, "invalid_connection", "create an account connection or use a pairing action for a device", nil)
				return
			}
			account, err := control.UpsertAccount(AccountLinkInput{AdapterID: input.AdapterID, Provider: input.Provider, ProviderAccountID: input.ProviderAccountID, Label: input.Name, Status: input.Status, Metadata: input.Metadata})
			if err != nil {
				v1ControlError(w, err)
				return
			}
			v1Write(w, v1ConnectionFromAccount(account), http.StatusCreated)
		default:
			v1MethodNotAllowed(w)
		}
		return
	}
	if len(parts) == 2 && parts[1] == "actions" && r.Method == http.MethodPost {
		s.handleV1ConnectionAction(w, r, control)
		return
	}
	if len(parts) != 2 {
		v1Error(w, http.StatusNotFound, "not_found", "connection not found", nil)
		return
	}
	connection, err := s.v1Connection(control, parts[1])
	if err != nil {
		v1ControlError(w, err)
		return
	}
	switch r.Method {
	case http.MethodGet:
		v1Write(w, connection, http.StatusOK)
	case http.MethodPatch:
		if connection.Kind != "account" {
			v1Error(w, http.StatusMethodNotAllowed, "not_supported", "device connections are changed through pairing and trust actions", nil)
			return
		}
		var input v1ConnectionInput
		if !v1Decode(w, r, &input) {
			return
		}
		accountID := strings.TrimPrefix(connection.ID, "account:")
		account, err := s.v1Account(control, accountID)
		if err != nil {
			v1ControlError(w, err)
			return
		}
		if input.Name != "" {
			account.Label = input.Name
		}
		if input.Status != "" {
			account.Status = input.Status
		}
		if input.Metadata != nil {
			account.Metadata = input.Metadata
		}
		account, err = control.PatchAccount(accountID, AccountLinkInput{AdapterID: account.AdapterID, Provider: account.Provider, ProviderAccountID: account.ProviderAccountID, Label: account.Label, Status: account.Status, Metadata: account.Metadata})
		if err != nil {
			v1ControlError(w, err)
			return
		}
		v1Write(w, v1ConnectionFromAccount(account), http.StatusOK)
	default:
		v1MethodNotAllowed(w)
	}
}

func (s *Server) handleV1ConnectionAction(w http.ResponseWriter, r *http.Request, control *ControlPlane) {
	var request v1ActionInput
	if !v1Decode(w, r, &request) {
		return
	}
	entity, err := control.GetEntity()
	if err != nil {
		v1ControlError(w, err)
		return
	}
	switch request.Action {
	case "start-pairing":
		var input PairingTokenInput
		if len(request.Input) > 0 && json.Unmarshal(request.Input, &input) != nil {
			v1Error(w, http.StatusBadRequest, "invalid_action", "invalid pairing input", nil)
			return
		}
		input.EntityID = entity.ID
		token, err := s.store.CreatePairingToken(input)
		if err != nil {
			v1ControlError(w, err)
			return
		}
		op, err := control.CreateOperation("connection.start-pairing", "connection:pending")
		if err == nil {
			_, _ = control.UpdateOperation(op.ID, OperationCompleted, "pairing is ready", map[string]any{"expiresAt": token.ExpiresAt})
		}
		v1Write(w, map[string]any{"operation": op, "pairing": token}, http.StatusAccepted)
	case "claim-pairing":
		var input PairingClaimInput
		if len(request.Input) == 0 || json.Unmarshal(request.Input, &input) != nil || input.Token == "" || validateNodeInput(input.Node) != nil {
			v1Error(w, http.StatusBadRequest, "invalid_action", "valid pairing claim input is required", nil)
			return
		}
		if input.Node.EntityID != entity.ID {
			v1Error(w, http.StatusConflict, "entity_mismatch", "pairing entity does not match this Xallet", nil)
			return
		}
		peer, err := s.store.ClaimPairingToken(input)
		if err != nil {
			v1ControlError(w, err)
			return
		}
		node, found := s.store.GetNodeTopology(peer.NodeID)
		if !found {
			v1Error(w, http.StatusInternalServerError, "topology_unavailable", "paired peer could not be attached to a Node", nil)
			return
		}
		connection := v1ConnectionFromNodeTopology(node)
		op, err := control.CreateOperation("connection.claim-pairing", "connection:"+connection.ID)
		if err == nil {
			_, _ = control.UpdateOperation(op.ID, OperationCompleted, "device paired", map[string]any{"connection": connection})
		}
		v1Write(w, map[string]any{"operation": op, "connection": connection}, http.StatusAccepted)
	default:
		v1Error(w, http.StatusBadRequest, "unsupported_action", "unsupported connection action", nil)
	}
}

func (s *Server) handleV1Pockets(w http.ResponseWriter, r *http.Request, parts []string) {
	if len(parts) == 1 {
		switch r.Method {
		case http.MethodGet:
			v1Collection(w, s.store.ListPocketViews(strings.TrimSpace(r.URL.Query().Get("serviceId"))))
		case http.MethodPost:
			var input PocketInput
			if !decodePocketInput(w, r, &input) {
				return
			}
			pocket, err := s.store.UpsertPocket(input)
			if err != nil {
				v1Error(w, http.StatusBadRequest, "invalid_pocket", err.Error(), nil)
				return
			}
			s.recordPocketIntent(pocket)
			s.supervisor.WakeReconciler()
			view, _ := s.pocketViewWithRuntime(pocket.PocketID)
			v1Write(w, view, http.StatusCreated)
		default:
			v1MethodNotAllowed(w)
		}
		return
	}
	pocketID := parts[1]
	if len(parts) == 3 && parts[2] == "actions" && r.Method == http.MethodPost {
		s.handleV1PocketAction(w, r, pocketID)
		return
	}
	if len(parts) != 2 {
		v1Error(w, http.StatusNotFound, "not_found", "pocket not found", nil)
		return
	}
	switch r.Method {
	case http.MethodGet:
		view, found := s.pocketViewWithRuntime(pocketID)
		if !found {
			v1Error(w, http.StatusNotFound, "not_found", "pocket not found", nil)
			return
		}
		v1Write(w, view, http.StatusOK)
	case http.MethodPatch:
		var input PocketInput
		if !decodePocketInput(w, r, &input) {
			return
		}
		input.ID = pocketID
		pocket, err := s.store.UpsertPocket(input)
		if err != nil {
			v1Error(w, http.StatusBadRequest, "invalid_pocket", err.Error(), nil)
			return
		}
		s.recordPocketIntent(pocket)
		s.supervisor.WakeReconciler()
		view, _ := s.pocketViewWithRuntime(pocketID)
		v1Write(w, view, http.StatusOK)
	default:
		v1MethodNotAllowed(w)
	}
}

func (s *Server) handleV1PocketAction(w http.ResponseWriter, r *http.Request, pocketID string) {
	var request v1ActionInput
	if !v1Decode(w, r, &request) {
		return
	}
	view, found := s.pocketViewWithRuntime(pocketID)
	if !found {
		v1Error(w, http.StatusNotFound, "not_found", "pocket not found", nil)
		return
	}
	if request.Action != "start" && request.Action != "stop" {
		v1Error(w, http.StatusBadRequest, "unsupported_action", "Pocket actions are start or stop", nil)
		return
	}
	control, ok := s.routing()
	if !ok {
		v1Error(w, http.StatusServiceUnavailable, "unavailable", "xallet control plane is unavailable", nil)
		return
	}
	op, err := control.CreateOperation("pocket."+request.Action, "pocket:"+pocketID)
	if err != nil {
		v1ControlError(w, err)
		return
	}
	desired := StatusRunning
	if request.Action == "stop" {
		desired = StatusStopped
	}
	go func() {
		_, _ = control.UpdateOperation(op.ID, OperationRunning, "updating Pocket intent", nil)
		for _, load := range view.Loads {
			if manifest, found := s.store.GetRuntimeManifest(load.ID); found {
				_, _ = s.supervisor.SetDesired(manifest, desired)
			}
		}
		_, _ = control.UpdateOperation(op.ID, OperationCompleted, "Pocket intent updated", map[string]any{"loadCount": len(view.Loads), "desiredStatus": desired})
	}()
	v1Write(w, op, http.StatusAccepted)
}

func (s *Server) handleV1Loads(w http.ResponseWriter, r *http.Request, parts []string) {
	if len(parts) == 1 {
		if r.Method != http.MethodGet {
			v1MethodNotAllowed(w)
			return
		}
		v1Collection(w, s.v1Loads())
		return
	}
	load, found := s.store.GetRuntimeManifest(parts[1])
	if !found {
		v1Error(w, http.StatusNotFound, "not_found", "load not found", nil)
		return
	}
	if len(parts) == 3 && parts[2] == "actions" && r.Method == http.MethodPost {
		s.handleV1LoadAction(w, r, load)
		return
	}
	if len(parts) != 2 || r.Method != http.MethodGet {
		v1MethodNotAllowed(w)
		return
	}
	pocketID, item, _ := s.store.loadPocketContext(load.ID)
	state, _ := s.store.Get(load.ID)
	v1Write(w, newLoadView(pocketID, item, load, state), http.StatusOK)
}

func (s *Server) handleV1WorkerHandoffs(w http.ResponseWriter, r *http.Request, parts []string) {
	control, ok := s.routing()
	if !ok {
		v1Error(w, http.StatusServiceUnavailable, "unavailable", "xallet control plane is unavailable", nil)
		return
	}
	if len(parts) == 1 {
		if r.Method != http.MethodGet {
			v1MethodNotAllowed(w)
			return
		}
		values, err := control.ListWorkerHandoffs(100)
		if err != nil {
			v1ControlError(w, err)
			return
		}
		visible := make([]packageprotocol.WorkerHandoffRecord, 0, len(values))
		for _, value := range values {
			if s.workerHandoffVisible(control, value) {
				visible = append(visible, value)
			}
		}
		v1Collection(w, visible)
		return
	}
	if len(parts) == 3 && parts[2] == "actions" && r.Method == http.MethodPost {
		s.handleV1WorkerHandoffAction(w, r, control, parts[1])
		return
	}
	if len(parts) != 2 || r.Method != http.MethodGet {
		v1MethodNotAllowed(w)
		return
	}
	record, err := control.GetWorkerHandoff(parts[1])
	if err != nil {
		v1ControlError(w, err)
		return
	}
	if !s.workerHandoffVisible(control, record) {
		v1Error(w, http.StatusNotFound, "not_found", "Worker handoff not found", nil)
		return
	}
	v1Write(w, record, http.StatusOK)
}

func (s *Server) handleV1WorkerHandoffAction(w http.ResponseWriter, r *http.Request, control *ControlPlane, handoffID string) {
	var request v1ActionInput
	if !v1Decode(w, r, &request) {
		return
	}
	if request.Action != "cancel" && request.Action != "resume" {
		v1Error(w, http.StatusBadRequest, "unsupported_action", "Worker handoff actions are cancel or resume", nil)
		return
	}
	record, err := control.GetWorkerHandoff(handoffID)
	if err != nil {
		v1ControlError(w, err)
		return
	}
	if !s.workerHandoffVisible(control, record) {
		v1Error(w, http.StatusNotFound, "not_found", "Worker handoff not found", nil)
		return
	}
	var updated packageprotocol.WorkerHandoffRecord
	switch request.Action {
	case "cancel":
		if record.Stage != packageprotocol.WorkerHandoffRequested && record.Stage != packageprotocol.WorkerHandoffPrepared {
			v1Error(w, http.StatusConflict, "handoff_not_cancellable", "Only a requested or prepared Worker handoff can be cancelled", map[string]any{"stage": record.Stage, "retryable": record.Retryable})
			return
		}
		updated, err = s.cancelWorkerHandoff(r.Context(), control, record)
	case "resume":
		if record.Stage != packageprotocol.WorkerHandoffSourceStopped {
			v1Error(w, http.StatusConflict, "handoff_not_resumable", "Only a source-stopped Worker handoff can be resumed", map[string]any{"stage": record.Stage, "retryable": record.Retryable})
			return
		}
		updated, err = s.resumeWorkerHandoff(r.Context(), control, record)
	}
	if err != nil {
		v1ControlError(w, err)
		return
	}
	v1Write(w, updated, http.StatusOK)
}

func (s *Server) workerHandoffVisible(control *ControlPlane, record packageprotocol.WorkerHandoffRecord) bool {
	entity, err := control.GetEntity()
	if err != nil {
		return false
	}
	source, sourceFound := s.store.GetNode(record.SourceNodeID)
	target, targetFound := s.store.GetNode(record.TargetNodeID)
	return sourceFound && targetFound && source.EntityID == entity.ID && target.EntityID == entity.ID
}

func (s *Server) handleV1LoadAction(w http.ResponseWriter, r *http.Request, load Manifest) {
	var request v1ActionInput
	if !v1Decode(w, r, &request) {
		return
	}
	if request.Action != "start" && request.Action != "stop" && request.Action != "restart" && request.Action != "scale" && request.Action != "failover" {
		v1Error(w, http.StatusBadRequest, "unsupported_action", "unsupported Load action", nil)
		return
	}
	control, ok := s.routing()
	if !ok {
		v1Error(w, http.StatusServiceUnavailable, "unavailable", "xallet control plane is unavailable", nil)
		return
	}
	op, err := control.CreateOperation("load."+request.Action, "load:"+load.ID)
	if err != nil {
		v1ControlError(w, err)
		return
	}
	go s.runV1LoadOperation(op.ID, request, load)
	v1Write(w, op, http.StatusAccepted)
}

func (s *Server) runV1LoadOperation(operationID string, request v1ActionInput, load Manifest) {
	control, ok := s.routing()
	if !ok {
		return
	}
	_, _ = control.UpdateOperation(operationID, OperationRunning, "reconciling Load action", nil)
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Minute)
	defer cancel()
	var result any
	var err error
	switch request.Action {
	case "start":
		result, err = s.supervisor.Start(ctx, load)
	case "stop":
		result, err = s.supervisor.Stop(ctx, load)
	case "restart":
		result, err = s.supervisor.Restart(ctx, load)
	case "scale":
		var input struct {
			Replicas int `json:"replicas"`
		}
		_ = json.Unmarshal(request.Input, &input)
		driver, driverErr := s.supervisor.driverFor(load)
		if driverErr != nil {
			err = driverErr
		} else {
			result, err = control.ScaleLoadAcrossHosts(load, driver, input.Replicas)
		}
	case "failover":
		current, currentErr := control.GetLoadPlacement(load.ID)
		if currentErr != nil {
			err = currentErr
			break
		}
		if err = control.ValidateLoadFailover(current); err != nil {
			break
		}
		driver, driverErr := s.supervisor.driverFor(load)
		if driverErr != nil {
			err = driverErr
			break
		}
		result, err = control.PlanLoadPlacement(load, driver, LoadPlacementInput{ExcludeNodeID: current.TargetNodeID})
	}
	if err != nil {
		_, _ = control.UpdateOperation(operationID, OperationFailed, err.Error(), nil)
		return
	}
	if request.Action == "failover" {
		state, _ := s.store.Get(load.ID)
		if state.DesiredStatus == StatusRunning {
			_, _ = control.UpdateOperation(operationID, OperationRequiresApproval, "failover placement is planned; restoring a running Load needs an authorized action", map[string]any{"placement": result})
			return
		}
	}
	_, _ = control.UpdateOperation(operationID, OperationCompleted, "Load action completed", map[string]any{"result": result})
}

func (s *Server) handleV1Permissions(w http.ResponseWriter, r *http.Request, parts []string) {
	control, ok := s.routing()
	if !ok {
		v1Error(w, http.StatusServiceUnavailable, "unavailable", "xallet control plane is unavailable", nil)
		return
	}
	if len(parts) == 1 {
		switch r.Method {
		case http.MethodGet:
			values, err := s.v1Permissions(control)
			if err != nil {
				v1ControlError(w, err)
				return
			}
			v1Collection(w, values)
		case http.MethodPost:
			var input v1PermissionInput
			if !v1Decode(w, r, &input) {
				return
			}
			value, err := s.v1CreatePermission(control, input)
			if err != nil {
				v1ControlError(w, err)
				return
			}
			v1Write(w, value, http.StatusCreated)
		default:
			v1MethodNotAllowed(w)
		}
		return
	}
	if len(parts) == 3 && parts[2] == "actions" && r.Method == http.MethodPost {
		s.handleV1PermissionAction(w, r, control, parts[1])
		return
	}
	if len(parts) == 2 && r.Method == http.MethodPatch {
		var input v1PermissionInput
		if !v1Decode(w, r, &input) {
			return
		}
		value, err := s.v1UpdatePermission(control, parts[1], input)
		if err != nil {
			v1ControlError(w, err)
			return
		}
		v1Write(w, value, http.StatusOK)
		return
	}
	if len(parts) != 2 {
		v1Error(w, http.StatusNotFound, "not_found", "permission not found", nil)
		return
	}
	value, err := s.v1Permission(control, parts[1])
	if err != nil {
		v1ControlError(w, err)
		return
	}
	if r.Method != http.MethodGet {
		v1MethodNotAllowed(w)
		return
	}
	v1Write(w, value, http.StatusOK)
}

func (s *Server) handleV1PermissionAction(w http.ResponseWriter, r *http.Request, control *ControlPlane, id string) {
	var request v1ActionInput
	if !v1Decode(w, r, &request) {
		return
	}
	if request.Action != "approve" && request.Action != "reject" {
		v1Error(w, http.StatusBadRequest, "unsupported_action", "permission actions are approve or reject", nil)
		return
	}
	approvalID := strings.TrimPrefix(id, "approval:")
	op, err := control.CreateOperation("permission."+request.Action, "permission:"+id)
	if err != nil {
		v1ControlError(w, err)
		return
	}
	go func() {
		_, _ = control.UpdateOperation(op.ID, OperationRunning, "recording permission decision", nil)
		value, decideErr := control.DecidePocketApproval(approvalID, request.Action == "approve")
		if decideErr != nil {
			_, _ = control.UpdateOperation(op.ID, OperationFailed, decideErr.Error(), nil)
			return
		}
		_, _ = control.UpdateOperation(op.ID, OperationCompleted, "permission decision recorded", map[string]any{"permission": v1PermissionFromApproval(value)})
	}()
	v1Write(w, op, http.StatusAccepted)
}

func (s *Server) handleV1Computers(w http.ResponseWriter, r *http.Request, parts []string) {
	control, ok := s.routing()
	if !ok {
		v1Error(w, http.StatusServiceUnavailable, "unavailable", "xallet control plane is unavailable", nil)
		return
	}
	entries, err := control.ListComputerMonitorEntries()
	if err != nil {
		v1ControlError(w, err)
		return
	}
	if len(parts) == 1 {
		if r.Method != http.MethodGet {
			v1MethodNotAllowed(w)
			return
		}
		v1Collection(w, entries)
		return
	}
	if len(parts) == 3 && parts[2] == "actions" && r.Method == http.MethodPost {
		s.handleV1ComputerAction(w, r, control, parts[1])
		return
	}
	if len(parts) != 2 || r.Method != http.MethodGet {
		v1MethodNotAllowed(w)
		return
	}
	for _, entry := range entries {
		if entry.NodeID == parts[1] {
			inventory, inventoryErr := control.GetHostRuntimeInventory(entry.NodeID)
			if inventoryErr != nil {
				v1Write(w, V1ComputerDetail{ComputerMonitorEntry: entry, Software: V1ComputerSoftware{Packages: []V1SoftwarePackage{}, Workers: []V1SoftwareWorker{}, Containers: []V1SoftwareContainer{}, Installations: []V1Installation{}, Relations: []V1SoftwareRelation{}}}, http.StatusOK)
				return
			}
			v1Write(w, v1ComputerDetail(entry, inventory), http.StatusOK)
			return
		}
	}
	v1Error(w, http.StatusNotFound, "not_found", "computer not found", nil)
}

func v1ComputerDetail(entry ComputerMonitorEntry, inventory HostRuntimeInventory) V1ComputerDetail {
	software := V1ComputerSoftware{
		Packages:      make([]V1SoftwarePackage, 0, len(inventory.Packages)),
		Workers:       make([]V1SoftwareWorker, 0, len(inventory.Workers)),
		Containers:    make([]V1SoftwareContainer, 0, len(inventory.Containers)),
		Installations: make([]V1Installation, 0, len(inventory.Installations)),
		Relations:     make([]V1SoftwareRelation, 0, len(inventory.Relations)),
	}
	provides := map[string][]string{}
	for _, relation := range inventory.Relations {
		if relation.Kind == "provides" {
			provides[relation.From] = append(provides[relation.From], relation.To)
		}
	}
	for _, pkg := range inventory.Installations {
		software.Installations = append(software.Installations, V1Installation{
			ID: pkg.ID, Name: pkg.Name, Version: pkg.Version, Status: pkg.Status, PackageID: pkg.PackageID,
			Provides: append([]string(nil), provides[pkg.ID]...), ObservedByPackageID: pkg.ObservedByPackageID, ObservedAt: pkg.ObservedAt,
		})
	}
	for _, pkg := range inventory.Packages {
		software.Packages = append(software.Packages, V1SoftwarePackage{
			ID: pkg.ID, Name: pkg.Name, Roles: append([]PackageRole(nil), pkg.Roles...), SourceKind: pkg.SourceKind, Version: pkg.Version,
			InstalledBy: pkg.InstalledBy, RuntimeID: string(pkg.RuntimeID), Capabilities: append([]string(nil), pkg.Capabilities...), Status: pkg.Status,
			Ownership: pkg.Ownership, Provides: append([]string(nil), provides[pkg.ID]...), ObservedByPackageID: pkg.ObservedByPackageID, ObservedAt: pkg.ObservedAt,
		})
	}
	for _, worker := range inventory.Workers {
		software.Workers = append(software.Workers, V1SoftwareWorker{ID: worker.ID, PackageID: worker.PackageID, BuilderPackageID: worker.BuilderPackageID, ContainerID: worker.ContainerID, ManagerPackageID: worker.ManagerPackageID, Status: worker.Status, Health: worker.Health, Ownership: worker.Ownership, ObservedByPackageID: worker.ObservedByPackageID, ObservedAt: worker.ObservedAt})
	}
	for _, container := range inventory.Containers {
		software.Containers = append(software.Containers, V1SoftwareContainer{ID: container.ID, ManagerPackageID: container.ManagerPackageID, RuntimeID: string(container.RuntimeID), Status: container.Status, Health: container.Health, Ownership: container.Ownership, ObservedByPackageID: container.ObservedByPackageID, ObservedAt: container.ObservedAt})
	}
	for _, relation := range inventory.Relations {
		software.Relations = append(software.Relations, V1SoftwareRelation{From: relation.From, To: relation.To, Kind: relation.Kind, Evidence: append([]string(nil), relation.Evidence...), Confidence: relation.Confidence, ObservedByPackageID: relation.ObservedByPackageID, ObservedAt: relation.ObservedAt})
	}
	sort.Slice(software.Installations, func(i, j int) bool { return software.Installations[i].ID < software.Installations[j].ID })
	sort.Slice(software.Packages, func(i, j int) bool { return software.Packages[i].ID < software.Packages[j].ID })
	sort.Slice(software.Workers, func(i, j int) bool { return software.Workers[i].ID < software.Workers[j].ID })
	sort.Slice(software.Containers, func(i, j int) bool { return software.Containers[i].ID < software.Containers[j].ID })
	sort.Slice(software.Relations, func(i, j int) bool {
		if software.Relations[i].From != software.Relations[j].From {
			return software.Relations[i].From < software.Relations[j].From
		}
		if software.Relations[i].To != software.Relations[j].To {
			return software.Relations[i].To < software.Relations[j].To
		}
		return software.Relations[i].Kind < software.Relations[j].Kind
	})
	return V1ComputerDetail{ComputerMonitorEntry: entry, Software: software}
}

func (s *Server) handleV1Composition(w http.ResponseWriter, r *http.Request, parts []string) {
	if len(parts) != 1 || r.Method != http.MethodGet {
		v1MethodNotAllowed(w)
		return
	}
	activeEntries := s.activePluginManifests()
	active := make([]V1CompositionPackage, 0, len(activeEntries))
	for _, manifest := range activeEntries {
		kinds := make([]string, 0, len(manifest.Kinds))
		for _, kind := range manifest.Kinds {
			kinds = append(kinds, string(kind))
		}
		surfaces := make([]string, 0, len(manifest.Surfaces))
		for _, surface := range manifest.Surfaces {
			surfaces = append(surfaces, string(surface))
		}
		active = append(active, V1CompositionPackage{
			ID: manifest.ID, Name: manifest.Name, Version: manifest.Version, Trust: manifest.EffectiveTrust(),
			Roles: manifest.EffectiveRoles(), Kinds: kinds, Surfaces: surfaces,
			Capabilities: append([]string(nil), manifest.Capabilities...), Provides: append([]string(nil), manifest.Provides...),
		})
	}
	sort.Slice(active, func(i, j int) bool { return active[i].ID < active[j].ID })
	v1Write(w, V1CompositionView{
		APIVersion: s.composition.APIVersion, Kind: s.composition.Kind, ID: s.composition.ID,
		Configured: s.composition.Configured, Packages: append([]CompositionPackageReference(nil), s.composition.Packages...),
		RequiredCapabilities: append([]string(nil), s.composition.RequiredCapabilities...), ActivePackages: active,
	}, http.StatusOK)
}

func isProductSoftwarePackage(pkg HostRuntimePackage) bool {
	return len(pkg.Roles) > 0
}

func (s *Server) handleV1ComputerAction(w http.ResponseWriter, r *http.Request, control *ControlPlane, computerID string) {
	var request v1ActionInput
	if !v1Decode(w, r, &request) {
		return
	}
	if request.Action != "refresh" {
		v1Error(w, http.StatusBadRequest, "unsupported_action", "computer actions are refresh", nil)
		return
	}
	identity, err := s.store.LocalIdentity()
	if err != nil || identity.NodeID != computerID {
		v1Error(w, http.StatusBadRequest, "unsupported_action", "only the local Computer can refresh itself", nil)
		return
	}
	op, err := control.CreateOperation("computer.refresh", "computer:"+computerID)
	if err != nil {
		v1ControlError(w, err)
		return
	}
	go func() {
		_, _ = control.UpdateOperation(op.ID, OperationRunning, "refreshing Computer inventory", nil)
		err := s.publishRuntimeInventory(context.Background(), s.supervisor.ProbeEngineInventory(context.Background()))
		if err != nil {
			_, _ = control.UpdateOperation(op.ID, OperationFailed, err.Error(), nil)
			return
		}
		_, _ = control.UpdateOperation(op.ID, OperationCompleted, "Computer inventory refreshed", nil)
	}()
	v1Write(w, op, http.StatusAccepted)
}

func (s *Server) handleV1Capabilities(w http.ResponseWriter, r *http.Request, parts []string) {
	if len(parts) == 2 && parts[1] == "explain" && r.Method == http.MethodGet {
		s.handleV1CapabilityExplanation(w, r)
		return
	}
	if len(parts) != 1 || r.Method != http.MethodGet {
		v1MethodNotAllowed(w)
		return
	}
	control, ok := s.routing()
	if !ok {
		v1Error(w, http.StatusServiceUnavailable, "unavailable", "xallet control plane is unavailable", nil)
		return
	}
	values, _, err := s.publicV1Capabilities(control)
	if err != nil {
		v1ControlError(w, err)
		return
	}
	sort.Slice(values, func(i, j int) bool { return values[i].ID < values[j].ID })
	v1Collection(w, values)
}

func (s *Server) handleV1CapabilityExplanation(w http.ResponseWriter, r *http.Request) {
	requestedID := strings.TrimSpace(r.URL.Query().Get("id"))
	if requestedID == "" {
		v1Error(w, http.StatusBadRequest, "missing_id", "capability id is required", nil)
		return
	}
	control, ok := s.routing()
	if !ok {
		v1Error(w, http.StatusServiceUnavailable, "unavailable", "xallet control plane is unavailable", nil)
		return
	}
	values, reasons, err := s.publicV1Capabilities(control)
	if err != nil {
		v1ControlError(w, err)
		return
	}
	for _, value := range values {
		if value.ID == requestedID {
			trail, trailErr := s.resolveV1Capability(control, value)
			if trailErr != nil {
				v1ControlError(w, trailErr)
				return
			}
			v1Write(w, V1CapabilityExplanation{Capability: value, Reasons: reasons[value.ID], Resolution: v1CapabilityResolutionFromKernel(trail)}, http.StatusOK)
			return
		}
	}
	v1Error(w, http.StatusNotFound, "not_found", "capability was not found", map[string]any{"id": requestedID})
}

func (s *Server) publicV1Capabilities(control *ControlPlane) ([]V1Capability, map[string][]V1CapabilityReason, error) {
	inventories, err := control.ListHostRuntimeInventories()
	if err != nil {
		return nil, nil, err
	}
	values := []V1Capability{}
	reasons := map[string][]V1CapabilityReason{}
	for _, manifest := range s.activePluginManifests() {
		value := v1CapabilityFromPlugin(manifest)
		values = append(values, value)
		for _, role := range manifest.EffectiveRoles() {
			reasons[value.ID] = append(reasons[value.ID], V1CapabilityReason{
				Type: "composition", Message: "Package is selected by the active composition", PackageID: manifest.ID,
				Role: string(role), Status: value.Status,
			})
		}
	}
	for _, inventory := range inventories {
		for _, pkg := range inventory.Packages {
			if packageHasRole(pkg, PackageRoleOrganizer) && pkg.SourceKind == "virtualization" {
				value := v1CapabilityFromVirtualizerPackage(pkg, inventory.NodeID)
				values = append(values, value)
				reasons[value.ID] = append(reasons[value.ID], V1CapabilityReason{
					Type: "observation", Message: capabilityObservationReason(value.Status, "Organizer Package was observed on this Computer"), PackageID: pkg.ID,
					ComputerID: inventory.NodeID, Role: string(PackageRoleOrganizer), Status: value.Status,
				})
			}
		}
		for _, engine := range inventory.Engines {
			value := v1CapabilityFromEngine(engine, inventory.NodeID)
			values = append(values, value)
			reasons[value.ID] = append(reasons[value.ID], V1CapabilityReason{
				Type: "observation", Message: capabilityObservationReason(value.Status, "Container runtime was observed on this Computer"), ComputerID: inventory.NodeID,
				Status: value.Status,
			})
		}
		for _, pkg := range inventory.Packages {
			if !isProductSoftwarePackage(pkg) {
				continue
			}
			value := v1CapabilityFromPackage(pkg, inventory.NodeID)
			values = append(values, value)
			reasons[value.ID] = append(reasons[value.ID], V1CapabilityReason{
				Type: "observation", Message: capabilityObservationReason(value.Status, "Package was observed on this Computer"), PackageID: pkg.ID,
				ComputerID: inventory.NodeID, Status: value.Status,
			})
		}
	}
	return values, reasons, nil
}

func (s *Server) resolveV1Capability(control *ControlPlane, value V1Capability) (packagekernel.ResolutionTrail, error) {
	if control == nil {
		return packagekernel.ResolutionTrail{}, errors.New("xallet control plane is unavailable")
	}
	candidates := []packagekernel.ResolutionCandidate{}
	for _, manifest := range s.activePluginManifests() {
		if value.ID != "plugin:"+manifest.ID {
			continue
		}
		roles := make([]packageprotocol.Role, 0, len(manifest.EffectiveRoles()))
		for _, role := range manifest.EffectiveRoles() {
			roles = append(roles, packageprotocol.Role(role))
		}
		candidates = append(candidates, packagekernel.ResolutionCandidate{
			PackageID: manifest.ID, PackageRoles: roles,
			Capabilities: uniqueSortedStrings(append(append([]string(nil), manifest.Capabilities...), value.ID)), Status: "available",
		})
	}
	inventories, err := control.ListHostRuntimeInventories()
	if err != nil {
		return packagekernel.ResolutionTrail{}, err
	}
	for _, inventory := range inventories {
		for _, pkg := range inventory.Packages {
			if !v1CapabilityMatchesPackage(value.ID, pkg, inventory.NodeID) {
				continue
			}
			managerID, builderID, containerID, workerID := resolutionPackageChain(inventory, pkg)
			candidates = append(candidates, packagekernel.ResolutionCandidate{
				PackageID: pkg.ID, PackageRoles: packageRoles(pkg), NodeID: inventory.NodeID,
				ManagerPackageID: managerID, BuilderPackageID: builderID, ContainerID: containerID, WorkerID: workerID,
				Capabilities: uniqueSortedStrings(append(append([]string(nil), pkg.Capabilities...), value.ID)), Status: pkg.Status,
				Trust: observedPackageTrust(pkg),
			})
		}
	}
	return packagekernel.ResolveCapability(packagekernel.CapabilityResolutionRequest{
		ID: value.ID, Capability: value.ID, NodeID: value.ComputerID,
	}, candidates)
}

func v1CapabilityMatchesPackage(capabilityID string, pkg HostRuntimePackage, nodeID string) bool {
	for _, prefix := range []string{"package:", "organizer:"} {
		if !strings.HasPrefix(capabilityID, prefix) {
			continue
		}
		packageID, capabilityNode, ok := splitScopedCapabilityID(capabilityID, prefix)
		return ok && packageID == pkg.ID && capabilityNode == nodeID
	}
	if strings.HasPrefix(capabilityID, "runtime:") {
		engineID, capabilityNode, ok := splitScopedCapabilityID(capabilityID, "runtime:")
		return ok && capabilityNode == nodeID && string(pkg.RuntimeID) == engineID
	}
	return false
}

func splitScopedCapabilityID(value, prefix string) (string, string, bool) {
	raw := strings.TrimPrefix(value, prefix)
	separator := strings.LastIndex(raw, ":")
	if separator <= 0 || separator == len(raw)-1 {
		return "", "", false
	}
	return raw[:separator], raw[separator+1:], true
}

func packageRoles(pkg HostRuntimePackage) []packageprotocol.Role {
	roles := make([]packageprotocol.Role, 0, len(pkg.Roles))
	for _, role := range pkg.Roles {
		roles = append(roles, packageprotocol.Role(role))
	}
	return roles
}

func observedPackageTrust(pkg HostRuntimePackage) string {
	if strings.EqualFold(strings.TrimSpace(pkg.Ownership), "untrusted") {
		return "untrusted"
	}
	return ""
}

func resolutionPackageChain(inventory HostRuntimeInventory, pkg HostRuntimePackage) (managerID, builderID, containerID, workerID string) {
	if packageHasRole(pkg, PackageRoleManager) {
		managerID = pkg.ID
	}
	if packageHasRole(pkg, PackageRoleBuilder) {
		builderID = pkg.ID
	}
	managerID = firstNonEmpty(managerID, pkg.InstalledBy)
	for _, worker := range inventory.Workers {
		if worker.PackageID != pkg.ID {
			continue
		}
		workerID = worker.ID
		containerID = worker.ContainerID
		builderID = firstNonEmpty(builderID, worker.BuilderPackageID)
		managerID = firstNonEmpty(managerID, worker.ManagerPackageID)
		break
	}
	for _, relation := range inventory.Relations {
		if relation.Kind == packageRelationHosts && relation.To == pkg.ID {
			builderID = firstNonEmpty(builderID, relation.From)
		}
	}
	if builderID != "" && managerID == "" {
		for _, relation := range inventory.Relations {
			if relation.Kind == packageRelationHosts && relation.To == builderID {
				managerID = relation.From
				break
			}
		}
	}
	return managerID, builderID, containerID, workerID
}

func v1CapabilityResolutionFromKernel(trail packagekernel.ResolutionTrail) V1CapabilityResolution {
	steps := make([]V1ResolutionStep, 0, len(trail.Steps))
	for _, step := range trail.Steps {
		steps = append(steps, V1ResolutionStep{Kind: string(step.Kind), ID: step.ID, Role: string(step.Role), Status: step.Status, Outcome: step.Outcome, Message: step.Message})
	}
	return V1CapabilityResolution{Status: string(trail.Status), SelectedPackageID: trail.SelectedPackageID, SelectedNodeID: trail.SelectedNodeID, Steps: steps}
}

func (s *Server) handleV1Activity(w http.ResponseWriter, r *http.Request, parts []string) {
	if len(parts) != 1 || r.Method != http.MethodGet {
		v1MethodNotAllowed(w)
		return
	}
	control, ok := s.routing()
	if !ok {
		v1Error(w, http.StatusServiceUnavailable, "unavailable", "xallet control plane is unavailable", nil)
		return
	}
	audit, err := control.ListAudit()
	if err != nil {
		v1ControlError(w, err)
		return
	}
	operations, err := control.ListOperations(100)
	if err != nil {
		v1ControlError(w, err)
		return
	}
	values := make([]V1Activity, 0, len(audit)+len(operations))
	for _, entry := range audit {
		values = append(values, v1ActivityFromAudit(entry))
	}
	for _, operation := range operations {
		values = append(values, v1ActivityFromOperation(operation))
	}
	sort.Slice(values, func(i, j int) bool { return values[i].OccurredAt.After(values[j].OccurredAt) })
	v1Collection(w, values)
}

func v1CapabilityFromPlugin(plugin PluginManifest) V1Capability {
	kind := "plugin"
	title := plugin.Name
	if title == "" {
		title = plugin.ID
	}
	summary := "Xallet can use this registered extension when a Pocket needs it."
	for _, pluginKind := range plugin.Kinds {
		if pluginKind == "organizer" {
			kind = "organizer"
			summary = "This Organizer can apply a Pocket's desired outcome through its provider."
			break
		}
	}
	return V1Capability{ID: "plugin:" + plugin.ID, Kind: kind, Name: title, Status: "available", Title: title + " is available", Summary: summary, NextAction: "create_pocket", Capabilities: append([]string(nil), plugin.Capabilities...), UpdatedAt: time.Now().UTC()}
}

func v1CapabilityFromVirtualizerPackage(pkg HostRuntimePackage, computerID string) V1Capability {
	status := capabilityStatus(pkg.Status, "available")
	return V1Capability{
		ID: "organizer:" + pkg.ID + ":" + computerID, Kind: "organizer", Name: pkg.Name,
		Status: status, Title: pkg.Name + " is available",
		Summary:    capabilityStatusSummary(status, "This local Organizer can create and manage isolated Computers for a Pocket."),
		NextAction: "create_pocket", ComputerID: computerID,
		Capabilities: append([]string(nil), pkg.Capabilities...), UpdatedAt: pkg.ObservedAt,
	}
}

func v1CapabilityFromEngine(engine EngineInventory, computerID string) V1Capability {
	status, title, summary, action := "ready", "Container runtime ready", "Xallet can run container Pockets on this Computer.", "create_pocket"
	if !engine.Available {
		status, title, summary, action = "unavailable", "Container runtime unavailable", "Install or start this container runtime before using container Pockets.", "set_up_runtime"
	} else if !engineReadyForPlacement(engine) {
		status, title, summary, action = "needs_attention", "Container runtime needs attention", "This runtime was found but is not ready for new work.", "check_computer"
	}
	return V1Capability{ID: "runtime:" + string(engine.EngineID) + ":" + computerID, Kind: "runtime", Name: string(engine.EngineID), Status: status, Title: title, Summary: summary, NextAction: action, ComputerID: computerID, Capabilities: append([]string(nil), engine.Capabilities...), UpdatedAt: engine.ObservedAt}
}

func v1CapabilityFromPackage(pkg HostRuntimePackage, computerID string) V1Capability {
	title, summary, action := pkg.Name+" is available", "Xallet can use this Package when a Pocket needs it.", "create_pocket"
	if containsStringValue(pkg.Capabilities, "browser.runtime") {
		title, summary, action = pkg.Name+" is available", "Connect a browser context when a Pocket needs browser work.", "connect_browser"
	} else if containsStringValue(pkg.Capabilities, "oci.containers") {
		title, summary = "Container runtime available", "Xallet can use this runtime for container Pockets."
	}
	status := capabilityStatus(pkg.Status, "ready")
	return V1Capability{ID: "package:" + pkg.ID + ":" + computerID, Kind: "package", Name: pkg.Name, Status: status, Title: title, Summary: capabilityStatusSummary(status, summary), NextAction: action, ComputerID: computerID, Capabilities: append([]string(nil), pkg.Capabilities...), UpdatedAt: pkg.ObservedAt}
}

func capabilityStatus(value, fallback string) string {
	value = strings.ToLower(strings.TrimSpace(value))
	if value == "" {
		return fallback
	}
	return value
}

func capabilityStatusSummary(status, readySummary string) string {
	switch status {
	case "blocked":
		return "This Package was observed but is currently blocked."
	case "approval-required", "approval_required":
		return "This Package was observed but needs approval before it can be used."
	case "failed", "unavailable":
		return "This Package was observed but is not currently available."
	default:
		return readySummary
	}
}

func capabilityObservationReason(status, readyReason string) string {
	switch status {
	case "blocked":
		return "Package was observed on this Computer but is blocked"
	case "approval-required", "approval_required":
		return "Package was observed on this Computer but requires approval"
	case "failed", "unavailable":
		return "Package was observed on this Computer but is unavailable"
	default:
		return readyReason
	}
}

func v1ActivityFromAudit(entry AuditEntry) V1Activity {
	value := V1Activity{ID: "audit:" + entry.ID, Kind: "system.activity", Title: "Xallet recorded activity", Summary: "A change was recorded safely in this Xallet.", Subject: entry.ResourceID, OccurredAt: entry.OccurredAt}
	switch entry.Kind {
	case "PROFILE_ESTABLISHED":
		value.Kind, value.Title, value.Summary, value.Action = "entity.established", "Your Xallet was created", "Your Profile and owner Identity are ready.", "view_entity"
	case "HOST_RUNTIME_INVENTORY_UPDATED":
		value.Kind, value.Title, value.Summary, value.Action = "computer.updated", "This Computer was checked", "Xallet refreshed the capabilities available on this Computer.", "view_computer"
	case "COMPUTER_REGISTRATION_DEFERRED":
		value.Kind, value.Title, value.Summary, value.Action = "computer.needs_attention", "This Computer still needs checking", "Xallet will retry its local capability check shortly.", "refresh_computer"
	case "COMPUTER_HEALTH_CHANGED":
		value.Kind, value.Title, value.Summary, value.Action = "computer.health_changed", "Computer health changed", "One or more capabilities may need attention.", "view_computer"
	}
	return value
}

func v1ActivityFromOperation(operation Operation) V1Activity {
	value := V1Activity{ID: "operation:" + operation.ID, Kind: "operation.updated", Title: "Xallet updated a request", Summary: "A requested action changed state.", Subject: operation.Subject, OccurredAt: operation.UpdatedAt}
	switch operation.Status {
	case OperationCompleted:
		value.Kind, value.Title, value.Summary = "operation.completed", "Requested action completed", "Xallet completed the requested action."
	case OperationBlocked, OperationRequiresApproval:
		value.Kind, value.Title, value.Summary, value.Action = "operation.needs_attention", "Requested action needs attention", "Xallet needs a decision or a missing requirement before it can continue.", "view_operation"
	case OperationFailed:
		value.Kind, value.Title, value.Summary, value.Action = "operation.failed", "Requested action could not finish", "Review the action to decide what to do next.", "view_operation"
	case OperationRunning, OperationAccepted:
		value.Kind, value.Title, value.Summary = "operation.running", "Requested action is in progress", "Xallet is working on the requested action."
	}
	return value
}

func (s *Server) handleV1Operations(w http.ResponseWriter, r *http.Request, parts []string) {
	if len(parts) != 2 || r.Method != http.MethodGet {
		v1MethodNotAllowed(w)
		return
	}
	control, ok := s.routing()
	if !ok {
		v1Error(w, http.StatusServiceUnavailable, "unavailable", "xallet control plane is unavailable", nil)
		return
	}
	value, err := control.GetOperation(parts[1])
	if err != nil {
		v1ControlError(w, err)
		return
	}
	v1Write(w, value, http.StatusOK)
}

func (s *Server) v1Connections(control *ControlPlane) ([]V1Connection, error) {
	accounts, err := control.ListAccountLinks()
	if err != nil {
		return nil, err
	}
	entity, err := control.GetEntity()
	if err != nil {
		return nil, err
	}
	values := make([]V1Connection, 0, len(accounts)+len(s.store.ListNodeTopologies()))
	for _, account := range accounts {
		values = append(values, v1ConnectionFromAccount(account))
	}
	for _, node := range s.store.ListNodeTopologies() {
		if node.EntityID == entity.ID {
			values = append(values, v1ConnectionFromNodeTopology(node))
		}
	}
	sort.Slice(values, func(i, j int) bool { return values[i].ID < values[j].ID })
	return values, nil
}

func (s *Server) v1Connection(control *ControlPlane, id string) (V1Connection, error) {
	values, err := s.v1Connections(control)
	if err != nil {
		return V1Connection{}, err
	}
	for _, value := range values {
		if value.ID == id {
			return value, nil
		}
	}
	return V1Connection{}, ErrRoutingResourceNotFound
}

func (s *Server) v1Account(control *ControlPlane, id string) (AccountLink, error) {
	values, err := control.ListAccountLinks()
	if err != nil {
		return AccountLink{}, err
	}
	for _, value := range values {
		if value.ID == id {
			return value, nil
		}
	}
	return AccountLink{}, ErrRoutingResourceNotFound
}

func v1ConnectionFromAccount(account AccountLink) V1Connection {
	return V1Connection{ID: "account:" + account.ID, Kind: "account", Name: account.Label, Status: string(account.Status), Provider: account.Provider, UpdatedAt: account.UpdatedAt}
}
func v1ConnectionFromNodeTopology(node NodeTopology) V1Connection {
	kind := "device"
	if node.NodeKind == NodeKindHost || node.NodeKind == NodeKindGuest {
		kind = "computer"
	}
	capabilities := map[string]bool{}
	for _, peer := range node.Peers {
		for _, capability := range peer.Capabilities {
			capabilities[capability] = true
		}
	}
	values := make([]string, 0, len(capabilities))
	for capability := range capabilities {
		values = append(values, capability)
	}
	sort.Strings(values)
	return V1Connection{ID: kind + ":" + node.NodeID, Kind: kind, Name: node.Platform, Status: string(node.TrustLevel), ComputerID: node.NodeID, Capabilities: values, UpdatedAt: node.UpdatedAt}
}

func (s *Server) v1Loads() []Load {
	values := []Load{}
	for _, pocket := range s.store.ListPocketViews("") {
		values = append(values, pocket.Loads...)
	}
	return values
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

func v1Decode(w http.ResponseWriter, r *http.Request, value any) bool {
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(value); err != nil {
		v1Error(w, http.StatusBadRequest, "invalid_request", "invalid request: "+err.Error(), nil)
		return false
	}
	return true
}
func v1Write(w http.ResponseWriter, value any, status int) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v1Envelope{Data: value})
}
func v1Collection(w http.ResponseWriter, values any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(v1CollectionEnvelope{Data: values})
}
func v1Error(w http.ResponseWriter, status int, code, message string, details any) {
	payload := v1ErrorEnvelope{}
	payload.Error.Code, payload.Error.Message, payload.Error.Details = code, message, details
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}
func v1MethodNotAllowed(w http.ResponseWriter) {
	v1Error(w, http.StatusMethodNotAllowed, "method_not_allowed", "method not allowed", nil)
}
func v1ControlError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, ErrControlPlaneNotConfigured):
		v1Error(w, http.StatusNotFound, "profile_not_configured", "create a Profile before using this resource", nil)
	case errors.Is(err, ErrOperationNotFound), errors.Is(err, ErrRoutingResourceNotFound), errors.Is(err, ErrWorkerHandoffNotFound):
		v1Error(w, http.StatusNotFound, "not_found", "resource not found", nil)
	default:
		v1Error(w, http.StatusBadRequest, "invalid_request", err.Error(), nil)
	}
}
