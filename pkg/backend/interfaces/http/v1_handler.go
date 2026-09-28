package httpinterface

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strings"
)

// V1CompositionSource is the narrow host projection used by the HTTP
// Interface Package for the active composition endpoint. It deliberately
// returns a public wire model rather than a runtime or kernel record.
type V1CompositionSource interface {
	V1Composition() V1CompositionView
}

// V1StatusSource exposes the ownership boundary used by the Interface Package
// to keep a fresh install safely read-only until an Entity claims it.
type V1StatusSource interface {
	V1Status() (V1Status, error)
}

// V1ActivitySource is the narrow host projection used by the HTTP Interface
// Package for the user-facing activity endpoint.
type V1ActivitySource interface {
	V1Activity() ([]V1Activity, error)
}

// V1CapabilitySource is the narrow host projection used by the HTTP
// Interface Package for capability discovery and explanation.
type V1CapabilitySource interface {
	V1Capabilities() ([]V1Capability, error)
	V1CapabilityExplanation(string) (V1CapabilityExplanation, bool, error)
}

// V1OperationSource is the narrow host projection used by the HTTP Interface
// Package for reading a user-visible operation.
type V1OperationSource interface {
	V1Operation(string) (V1Operation, bool, error)
}

// V1ConnectionSource is the narrow host projection used by the HTTP
// Interface Package for reading account and Computer connections.
type V1ConnectionSource interface {
	V1Connections() ([]V1Connection, error)
	V1Connection(string) (V1Connection, bool, error)
}

// V1ConnectionMutationSource is the narrow host command surface for account
// connection mutations. Pairing actions use the separate action contract
// below.
type V1ConnectionMutationSource interface {
	V1CreateConnection(V1ConnectionInput) (V1Connection, error)
	V1UpdateConnection(string, V1ConnectionInput) (V1Connection, bool, error)
}

// V1ConnectionActionSource is the public pairing command surface. The nested
// pairing payload remains opaque until runtime validates the selected action.
type V1ConnectionActionSource interface {
	V1ConnectionAction(V1ActionInput) (V1PairingActionResult, error)
}

// V1PocketSource is the public Pocket projection surface.
type V1PocketSource interface {
	V1Pockets(string) ([]V1Pocket, error)
	V1Pocket(string) (V1Pocket, bool, error)
}

// V1PocketMutationSource is the public Pocket intent mutation surface.
type V1PocketMutationSource interface {
	V1CreatePocket(V1PocketInput) (V1Pocket, error)
	V1UpdatePocket(string, V1PocketInput) (V1Pocket, bool, error)
}

// V1PocketActionSource is the asynchronous Pocket lifecycle command surface.
type V1PocketActionSource interface {
	V1PocketAction(string, V1ActionInput) (V1Operation, error)
}

// V1LoadSource is the public live Load projection surface.
type V1LoadSource interface {
	V1Loads() ([]V1Load, error)
	V1Load(string) (V1Load, bool, error)
}

// V1LoadActionSource is the asynchronous Load lifecycle command surface.
type V1LoadActionSource interface {
	V1LoadAction(string, V1ActionInput) (V1Operation, error)
}

// V1WorkerHandoffSource is the public durable Worker Handoff projection
// surface.
type V1WorkerHandoffSource interface {
	V1WorkerHandoffs() ([]V1WorkerHandoff, error)
	V1WorkerHandoff(string) (V1WorkerHandoff, bool, error)
}

// V1WorkerHandoffActionSource owns cancellation and resume commands while the
// runtime keeps signed admission and target reconciliation behind the facade.
type V1WorkerHandoffActionSource interface {
	V1WorkerHandoffAction(context.Context, string, V1ActionInput) (V1WorkerHandoff, error)
}

// V1ComputerSource is the public Computer monitor and detail projection
// surface.
type V1ComputerSource interface {
	V1Computers() ([]V1ComputerMonitorEntry, error)
	V1Computer(string) (V1ComputerDetail, bool, error)
}

// V1ComputerActionSource owns explicit Computer refresh commands.
type V1ComputerActionSource interface {
	V1ComputerAction(string, V1ActionInput) (V1Operation, error)
}

// V1EntitySource is the public Entity and Profile setup surface. Recovery
// material is accepted only as a setup command and is never part of ordinary
// Entity reads.
type V1EntitySource interface {
	V1Entity() (V1ProfileSetup, error)
	V1EstablishEntity(context.Context, V1ProfileSetupInput) (V1ProfileSetup, error)
	V1RecoverEntity(context.Context, V1EntityRecoveryInput) (V1ProfileSetup, error)
}

// V1EntitySecuritySource is the public security and passkey command surface.
// Action results retain their endpoint-specific payload shape through the
// transport metadata in V1EntityActionResult.
type V1EntitySecuritySource interface {
	V1EntitySecurity() (V1EntitySecurityView, error)
	V1EntitySecurityAction(V1EntitySecurityActionInput) (V1EntityActionResult, error)
	V1EntityAuthenticationAction(V1EntitySecurityActionInput) (V1EntityActionResult, error)
}

// V1PermissionSource is the public permission policy CRUD surface. Permission
// actions use a distinct asynchronous contract and are not included here.
type V1PermissionSource interface {
	V1Permissions() ([]V1Permission, error)
	V1Permission(string) (V1Permission, bool, error)
	V1CreatePermission(V1PermissionInput) (V1Permission, error)
	V1UpdatePermission(string, V1PermissionInput) (V1Permission, bool, error)
}

// V1PermissionActionSource handles asynchronous approval decisions and
// standing-policy lifecycle changes. It returns the durable operation accepted
// by the host.
type V1PermissionActionSource interface {
	V1PermissionAction(string, V1ActionInput) (V1Operation, error)
}

type v1ResponseEnvelope struct {
	Data any `json:"data"`
}

type v1InterfaceErrorEnvelope struct {
	Error struct {
		Code    string `json:"code"`
		Message string `json:"message"`
	} `json:"error"`
}

var v1Resources = []string{"status", "entity", "connections", "pockets", "loads", "worker-handoffs", "permissions", "computers", "composition", "capabilities", "activity", "operations"}

// NewV1Handler owns the HTTP-specific dispatch that has been extracted from
// the runtime. Unmigrated V1 routes are delegated to the host's legacy V1
// handler until each route receives its own public facade method.
func NewV1Handler(facade Facade) http.Handler {
	if facade == nil {
		return nil
	}
	fallback := facade.V1Handler()
	if fallback == nil {
		fallback = http.NotFoundHandler()
	}
	composition, _ := facade.(V1CompositionSource)
	statusSource, _ := facade.(V1StatusSource)
	activity, _ := facade.(V1ActivitySource)
	capabilities, _ := facade.(V1CapabilitySource)
	operations, _ := facade.(V1OperationSource)
	connections, _ := facade.(V1ConnectionSource)
	connectionMutations, _ := facade.(V1ConnectionMutationSource)
	connectionActions, _ := facade.(V1ConnectionActionSource)
	pockets, _ := facade.(V1PocketSource)
	pocketMutations, _ := facade.(V1PocketMutationSource)
	pocketActions, _ := facade.(V1PocketActionSource)
	loads, _ := facade.(V1LoadSource)
	loadActions, _ := facade.(V1LoadActionSource)
	workerHandoffs, _ := facade.(V1WorkerHandoffSource)
	workerHandoffActions, _ := facade.(V1WorkerHandoffActionSource)
	computers, _ := facade.(V1ComputerSource)
	computerActions, _ := facade.(V1ComputerActionSource)
	entity, _ := facade.(V1EntitySource)
	entitySecurity, _ := facade.(V1EntitySecuritySource)
	permissions, _ := facade.(V1PermissionSource)
	permissionActions, _ := facade.(V1PermissionActionSource)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path := strings.Trim(strings.TrimPrefix(r.URL.Path, "/v1"), "/")
		if path == "" {
			if r.Method != http.MethodGet {
				writeV1InterfaceError(w, http.StatusMethodNotAllowed, "method_not_allowed", "method not allowed")
				return
			}
			writeV1Response(w, map[string]any{"api": "xallet-api-v1", "resources": append([]string(nil), v1Resources...)}, http.StatusOK)
			return
		}
		if path == "openapi.json" {
			if r.Method != http.MethodGet {
				writeV1InterfaceError(w, http.StatusMethodNotAllowed, "method_not_allowed", "method not allowed")
				return
			}
			w.Header().Set("Content-Type", "application/vnd.oai.openapi+json;version=3.1")
			_, _ = w.Write(OpenAPIV1())
			return
		}
		var runtimeStatus V1Status
		if statusSource != nil {
			var err error
			runtimeStatus, err = statusSource.V1Status()
			if err != nil {
				writeV1InterfaceError(w, http.StatusServiceUnavailable, "unavailable", "runtime status is unavailable")
				return
			}
		}
		if path == "status" && statusSource != nil {
			if r.Method != http.MethodGet {
				writeV1InterfaceError(w, http.StatusMethodNotAllowed, "method_not_allowed", "method not allowed")
				return
			}
			writeV1Response(w, runtimeStatus, http.StatusOK)
			return
		}
		if statusSource != nil && runtimeStatus.Ownership == "unowned" {
			if path == "entity" && r.Method == http.MethodGet {
				writeV1InterfaceError(w, http.StatusNotFound, "entity_not_established", "this Computer is observing locally; establish an Entity to enable control")
				return
			}
			if !v1AllowedBeforeOwnership(path, r.Method) {
				writeV1InterfaceError(w, http.StatusConflict, "ownership_required", "establish an Entity before using control, pairing, permissions, or remote features")
				return
			}
		}
		if path == "entity" && entity != nil {
			switch r.Method {
			case http.MethodGet:
				value, err := entity.V1Entity()
				if err != nil {
					writeV1InterfaceError(w, http.StatusServiceUnavailable, "unavailable", "Entity is unavailable")
					return
				}
				writeV1Response(w, value, http.StatusOK)
			case http.MethodPut:
				var input V1ProfileSetupInput
				if !decodeV1Request(w, r, &input) {
					return
				}
				value, err := entity.V1EstablishEntity(r.Context(), input)
				if err != nil {
					writeV1InterfaceError(w, http.StatusBadRequest, "invalid_request", err.Error())
					return
				}
				writeV1Response(w, value, http.StatusOK)
			default:
				writeV1InterfaceError(w, http.StatusMethodNotAllowed, "method_not_allowed", "method not allowed")
			}
			return
		}
		if path == "entity/recovery" && entity != nil {
			if r.Method != http.MethodPost {
				writeV1InterfaceError(w, http.StatusMethodNotAllowed, "method_not_allowed", "method not allowed")
				return
			}
			var input V1EntityRecoveryInput
			if !decodeV1Request(w, r, &input) {
				return
			}
			value, err := entity.V1RecoverEntity(r.Context(), input)
			if err != nil {
				writeV1InterfaceError(w, http.StatusBadRequest, "invalid_request", err.Error())
				return
			}
			writeV1Response(w, value, http.StatusCreated)
			return
		}
		if path == "entity/security" && entitySecurity != nil {
			if r.Method != http.MethodGet {
				writeV1InterfaceError(w, http.StatusMethodNotAllowed, "method_not_allowed", "method not allowed")
				return
			}
			value, err := entitySecurity.V1EntitySecurity()
			if err != nil {
				writeV1InterfaceError(w, http.StatusServiceUnavailable, "unavailable", "Entity security is unavailable")
				return
			}
			writeV1Response(w, value, http.StatusOK)
			return
		}
		if path == "entity/security/actions" && entitySecurity != nil {
			if r.Method != http.MethodPost {
				writeV1InterfaceError(w, http.StatusMethodNotAllowed, "method_not_allowed", "method not allowed")
				return
			}
			var input V1EntitySecurityActionInput
			if !decodeV1Request(w, r, &input) {
				return
			}
			value, err := entitySecurity.V1EntitySecurityAction(input)
			if err != nil {
				writeV1InterfaceError(w, http.StatusBadRequest, "invalid_action", err.Error())
				return
			}
			status := value.Status
			if status == 0 {
				status = http.StatusOK
			}
			writeV1Response(w, value.Value, status)
			return
		}
		if path == "entity/security/authentication" && entitySecurity != nil {
			if r.Method != http.MethodPost {
				writeV1InterfaceError(w, http.StatusMethodNotAllowed, "method_not_allowed", "method not allowed")
				return
			}
			var input V1EntitySecurityActionInput
			if !decodeV1Request(w, r, &input) {
				return
			}
			value, err := entitySecurity.V1EntityAuthenticationAction(input)
			if err != nil {
				writeV1InterfaceError(w, http.StatusBadRequest, "invalid_action", err.Error())
				return
			}
			status := value.Status
			if status == 0 {
				status = http.StatusOK
			}
			writeV1Response(w, value.Value, status)
			return
		}
		if path == "composition" && composition != nil {
			if r.Method != http.MethodGet {
				writeV1InterfaceError(w, http.StatusMethodNotAllowed, "method_not_allowed", "method not allowed")
				return
			}
			writeV1Response(w, composition.V1Composition(), http.StatusOK)
			return
		}
		if path == "activity" && activity != nil {
			if r.Method != http.MethodGet {
				writeV1InterfaceError(w, http.StatusMethodNotAllowed, "method_not_allowed", "method not allowed")
				return
			}
			values, err := activity.V1Activity()
			if err != nil {
				writeV1InterfaceError(w, http.StatusServiceUnavailable, "unavailable", "activity is unavailable")
				return
			}
			writeV1Collection(w, values)
			return
		}
		if path == "capabilities" && capabilities != nil {
			if r.Method != http.MethodGet {
				writeV1InterfaceError(w, http.StatusMethodNotAllowed, "method_not_allowed", "method not allowed")
				return
			}
			values, err := capabilities.V1Capabilities()
			if err != nil {
				writeV1InterfaceError(w, http.StatusServiceUnavailable, "unavailable", "capabilities are unavailable")
				return
			}
			writeV1Collection(w, values)
			return
		}
		if path == "capabilities/explain" && capabilities != nil {
			if r.Method != http.MethodGet {
				writeV1InterfaceError(w, http.StatusMethodNotAllowed, "method_not_allowed", "method not allowed")
				return
			}
			id := strings.TrimSpace(r.URL.Query().Get("id"))
			if id == "" {
				writeV1InterfaceError(w, http.StatusBadRequest, "missing_id", "capability id is required")
				return
			}
			value, found, err := capabilities.V1CapabilityExplanation(id)
			if err != nil {
				writeV1InterfaceError(w, http.StatusServiceUnavailable, "unavailable", "capability explanation is unavailable")
				return
			}
			if !found {
				writeV1InterfaceError(w, http.StatusNotFound, "not_found", "capability was not found")
				return
			}
			writeV1Response(w, value, http.StatusOK)
			return
		}
		if strings.HasPrefix(path, "operations/") && operations != nil {
			id := strings.TrimPrefix(path, "operations/")
			if id != "" && !strings.Contains(id, "/") {
				if r.Method != http.MethodGet {
					writeV1InterfaceError(w, http.StatusMethodNotAllowed, "method_not_allowed", "method not allowed")
					return
				}
				value, found, err := operations.V1Operation(id)
				if err != nil {
					writeV1InterfaceError(w, http.StatusServiceUnavailable, "unavailable", "operation is unavailable")
					return
				}
				if !found {
					writeV1InterfaceError(w, http.StatusNotFound, "not_found", "operation was not found")
					return
				}
				writeV1Response(w, value, http.StatusOK)
				return
			}
		}
		if path == "connections" && connections != nil && r.Method == http.MethodGet {
			values, err := connections.V1Connections()
			if err != nil {
				writeV1InterfaceError(w, http.StatusServiceUnavailable, "unavailable", "connections are unavailable")
				return
			}
			writeV1Collection(w, values)
			return
		}
		if path == "connections" && connectionMutations != nil && r.Method == http.MethodPost {
			var input V1ConnectionInput
			if !decodeV1Request(w, r, &input) {
				return
			}
			value, err := connectionMutations.V1CreateConnection(input)
			if err != nil {
				writeV1InterfaceError(w, http.StatusBadRequest, "invalid_connection", err.Error())
				return
			}
			writeV1Response(w, value, http.StatusCreated)
			return
		}
		if path == "connections/actions" && connectionActions != nil && r.Method == http.MethodPost {
			var input V1ActionInput
			if !decodeV1Request(w, r, &input) {
				return
			}
			value, err := connectionActions.V1ConnectionAction(input)
			if err != nil {
				writeV1InterfaceError(w, http.StatusBadRequest, "invalid_action", err.Error())
				return
			}
			writeV1Response(w, value, http.StatusAccepted)
			return
		}
		if path == "pockets" && pockets != nil && r.Method == http.MethodGet {
			values, err := pockets.V1Pockets(strings.TrimSpace(r.URL.Query().Get("serviceId")))
			if err != nil {
				writeV1InterfaceError(w, http.StatusServiceUnavailable, "unavailable", "pockets are unavailable")
				return
			}
			writeV1Collection(w, values)
			return
		}
		if path == "pockets" && pocketMutations != nil && r.Method == http.MethodPost {
			var input V1PocketInput
			if !decodeV1Request(w, r, &input) {
				return
			}
			value, err := pocketMutations.V1CreatePocket(input)
			if err != nil {
				writeV1InterfaceError(w, http.StatusBadRequest, "invalid_pocket", err.Error())
				return
			}
			writeV1Response(w, value, http.StatusCreated)
			return
		}
		if strings.HasPrefix(path, "pockets/") && strings.HasSuffix(path, "/actions") && pocketActions != nil && r.Method == http.MethodPost {
			id := strings.TrimSuffix(strings.TrimPrefix(path, "pockets/"), "/actions")
			if id != "" && !strings.Contains(id, "/") {
				var input V1ActionInput
				if !decodeV1Request(w, r, &input) {
					return
				}
				value, err := pocketActions.V1PocketAction(id, input)
				if err != nil {
					writeV1InterfaceError(w, http.StatusBadRequest, "invalid_action", err.Error())
					return
				}
				writeV1Response(w, value, http.StatusAccepted)
				return
			}
		}
		if strings.HasPrefix(path, "pockets/") && pockets != nil && r.Method == http.MethodGet {
			id := strings.TrimPrefix(path, "pockets/")
			if id != "" && !strings.Contains(id, "/") {
				value, found, err := pockets.V1Pocket(id)
				if err != nil {
					writeV1InterfaceError(w, http.StatusServiceUnavailable, "unavailable", "pocket is unavailable")
					return
				}
				if !found {
					writeV1InterfaceError(w, http.StatusNotFound, "not_found", "pocket was not found")
					return
				}
				writeV1Response(w, value, http.StatusOK)
				return
			}
		}
		if strings.HasPrefix(path, "pockets/") && pocketMutations != nil && r.Method == http.MethodPatch {
			id := strings.TrimPrefix(path, "pockets/")
			if id != "" && !strings.Contains(id, "/") {
				var input V1PocketInput
				if !decodeV1Request(w, r, &input) {
					return
				}
				value, found, err := pocketMutations.V1UpdatePocket(id, input)
				if err != nil {
					writeV1InterfaceError(w, http.StatusBadRequest, "invalid_pocket", err.Error())
					return
				}
				if !found {
					writeV1InterfaceError(w, http.StatusNotFound, "not_found", "pocket was not found")
					return
				}
				writeV1Response(w, value, http.StatusOK)
				return
			}
		}
		if path == "loads" && loads != nil && r.Method == http.MethodGet {
			values, err := loads.V1Loads()
			if err != nil {
				writeV1InterfaceError(w, http.StatusServiceUnavailable, "unavailable", "loads are unavailable")
				return
			}
			writeV1Collection(w, values)
			return
		}
		if strings.HasPrefix(path, "loads/") && strings.HasSuffix(path, "/actions") && loadActions != nil && r.Method == http.MethodPost {
			id := strings.TrimSuffix(strings.TrimPrefix(path, "loads/"), "/actions")
			if id != "" && !strings.Contains(id, "/") {
				var input V1ActionInput
				if !decodeV1Request(w, r, &input) {
					return
				}
				value, err := loadActions.V1LoadAction(id, input)
				if err != nil {
					writeV1InterfaceError(w, http.StatusBadRequest, "invalid_action", err.Error())
					return
				}
				writeV1Response(w, value, http.StatusAccepted)
				return
			}
		}
		if strings.HasPrefix(path, "loads/") && loads != nil && r.Method == http.MethodGet {
			id := strings.TrimPrefix(path, "loads/")
			if id != "" && !strings.Contains(id, "/") {
				value, found, err := loads.V1Load(id)
				if err != nil {
					writeV1InterfaceError(w, http.StatusServiceUnavailable, "unavailable", "load is unavailable")
					return
				}
				if !found {
					writeV1InterfaceError(w, http.StatusNotFound, "not_found", "load was not found")
					return
				}
				writeV1Response(w, value, http.StatusOK)
				return
			}
		}
		if path == "worker-handoffs" && workerHandoffs != nil && r.Method == http.MethodGet {
			values, err := workerHandoffs.V1WorkerHandoffs()
			if err != nil {
				writeV1InterfaceError(w, http.StatusServiceUnavailable, "unavailable", "Worker handoffs are unavailable")
				return
			}
			writeV1Collection(w, values)
			return
		}
		if strings.HasPrefix(path, "worker-handoffs/") && strings.HasSuffix(path, "/actions") && workerHandoffActions != nil && r.Method == http.MethodPost {
			id := strings.TrimSuffix(strings.TrimPrefix(path, "worker-handoffs/"), "/actions")
			if id != "" && !strings.Contains(id, "/") {
				var input V1ActionInput
				if !decodeV1Request(w, r, &input) {
					return
				}
				value, err := workerHandoffActions.V1WorkerHandoffAction(r.Context(), id, input)
				if err != nil {
					writeV1InterfaceError(w, http.StatusBadRequest, "invalid_action", err.Error())
					return
				}
				writeV1Response(w, value, http.StatusOK)
				return
			}
		}
		if strings.HasPrefix(path, "worker-handoffs/") && workerHandoffs != nil && r.Method == http.MethodGet {
			id := strings.TrimPrefix(path, "worker-handoffs/")
			if id != "" && !strings.Contains(id, "/") {
				value, found, err := workerHandoffs.V1WorkerHandoff(id)
				if err != nil {
					writeV1InterfaceError(w, http.StatusServiceUnavailable, "unavailable", "Worker handoff is unavailable")
					return
				}
				if !found {
					writeV1InterfaceError(w, http.StatusNotFound, "not_found", "Worker handoff was not found")
					return
				}
				writeV1Response(w, value, http.StatusOK)
				return
			}
		}
		if path == "computers" && computers != nil && r.Method == http.MethodGet {
			values, err := computers.V1Computers()
			if err != nil {
				writeV1InterfaceError(w, http.StatusServiceUnavailable, "unavailable", "Computers are unavailable")
				return
			}
			writeV1Collection(w, values)
			return
		}
		if strings.HasPrefix(path, "computers/") && strings.HasSuffix(path, "/actions") && computerActions != nil && r.Method == http.MethodPost {
			id := strings.TrimSuffix(strings.TrimPrefix(path, "computers/"), "/actions")
			if id != "" && !strings.Contains(id, "/") {
				var input V1ActionInput
				if !decodeV1Request(w, r, &input) {
					return
				}
				value, err := computerActions.V1ComputerAction(id, input)
				if err != nil {
					writeV1InterfaceError(w, http.StatusBadRequest, "invalid_action", err.Error())
					return
				}
				writeV1Response(w, value, http.StatusAccepted)
				return
			}
		}
		if strings.HasPrefix(path, "computers/") && computers != nil && r.Method == http.MethodGet {
			segments, segmentErr := v1RequestPathSegments(r)
			if segmentErr != nil || len(segments) < 2 || segments[0] != "computers" || segments[1] == "" {
				writeV1InterfaceError(w, http.StatusBadRequest, "invalid_path", "Computer path is invalid")
				return
			}
			value, found, err := computers.V1Computer(segments[1])
			if err != nil {
				writeV1InterfaceError(w, http.StatusServiceUnavailable, "unavailable", "Computer is unavailable")
				return
			}
			if !found {
				writeV1InterfaceError(w, http.StatusNotFound, "not_found", "Computer was not found")
				return
			}
			if len(segments) == 2 {
				writeV1Response(w, value, http.StatusOK)
				return
			}
			if writeV1ComputerHierarchy(w, r, value, segments[2:]) {
				return
			}
			writeV1InterfaceError(w, http.StatusNotFound, "not_found", "Computer hierarchy path was not found")
			return
		}
		if strings.HasPrefix(path, "connections/") && connections != nil && r.Method == http.MethodGet {
			id := strings.TrimPrefix(path, "connections/")
			if id != "" && !strings.Contains(id, "/") {
				value, found, err := connections.V1Connection(id)
				if err != nil {
					writeV1InterfaceError(w, http.StatusServiceUnavailable, "unavailable", "connection is unavailable")
					return
				}
				if !found {
					writeV1InterfaceError(w, http.StatusNotFound, "not_found", "connection was not found")
					return
				}
				writeV1Response(w, value, http.StatusOK)
				return
			}
		}
		if strings.HasPrefix(path, "connections/") && connectionMutations != nil && r.Method == http.MethodPatch {
			id := strings.TrimPrefix(path, "connections/")
			if id != "" && !strings.Contains(id, "/") {
				var input V1ConnectionInput
				if !decodeV1Request(w, r, &input) {
					return
				}
				value, found, err := connectionMutations.V1UpdateConnection(id, input)
				if err != nil {
					writeV1InterfaceError(w, http.StatusBadRequest, "invalid_connection", err.Error())
					return
				}
				if !found {
					writeV1InterfaceError(w, http.StatusNotFound, "not_found", "connection was not found")
					return
				}
				writeV1Response(w, value, http.StatusOK)
				return
			}
		}
		if path == "permissions" && permissions != nil && (r.Method == http.MethodGet || r.Method == http.MethodPost) {
			if r.Method == http.MethodGet {
				values, err := permissions.V1Permissions()
				if err != nil {
					writeV1InterfaceError(w, http.StatusServiceUnavailable, "unavailable", "permissions are unavailable")
					return
				}
				writeV1Collection(w, values)
				return
			}
			var input V1PermissionInput
			if !decodeV1Request(w, r, &input) {
				return
			}
			value, err := permissions.V1CreatePermission(input)
			if err != nil {
				writeV1InterfaceError(w, http.StatusBadRequest, "invalid_permission", err.Error())
				return
			}
			writeV1Response(w, value, http.StatusCreated)
			return
		}
		if strings.HasPrefix(path, "permissions/") && permissions != nil {
			id := strings.TrimPrefix(path, "permissions/")
			if id != "" && !strings.Contains(id, "/") && (r.Method == http.MethodGet || r.Method == http.MethodPatch) {
				if r.Method == http.MethodGet {
					value, found, err := permissions.V1Permission(id)
					if err != nil {
						writeV1InterfaceError(w, http.StatusServiceUnavailable, "unavailable", "permission is unavailable")
						return
					}
					if !found {
						writeV1InterfaceError(w, http.StatusNotFound, "not_found", "permission was not found")
						return
					}
					writeV1Response(w, value, http.StatusOK)
					return
				}
				var input V1PermissionInput
				if !decodeV1Request(w, r, &input) {
					return
				}
				value, found, err := permissions.V1UpdatePermission(id, input)
				if err != nil {
					writeV1InterfaceError(w, http.StatusBadRequest, "invalid_permission", err.Error())
					return
				}
				if !found {
					writeV1InterfaceError(w, http.StatusNotFound, "not_found", "permission was not found")
					return
				}
				writeV1Response(w, value, http.StatusOK)
				return
			}
		}
		if strings.HasPrefix(path, "permissions/") && strings.HasSuffix(path, "/actions") && permissionActions != nil && r.Method == http.MethodPost {
			id := strings.TrimSuffix(strings.TrimPrefix(path, "permissions/"), "/actions")
			if id != "" && !strings.Contains(id, "/") {
				var input V1ActionInput
				if !decodeV1Request(w, r, &input) {
					return
				}
				value, err := permissionActions.V1PermissionAction(id, input)
				if err != nil {
					writeV1InterfaceError(w, http.StatusBadRequest, "invalid_action", err.Error())
					return
				}
				writeV1Response(w, value, http.StatusAccepted)
				return
			}
		}
		fallback.ServeHTTP(w, r)
	})
}

func v1RequestPathSegments(r *http.Request) ([]string, error) {
	parts := strings.Split(strings.Trim(r.URL.EscapedPath(), "/"), "/")
	if len(parts) > 0 && parts[0] == "v1" {
		parts = parts[1:]
	}
	for index, part := range parts {
		decoded, err := url.PathUnescape(part)
		if err != nil {
			return nil, err
		}
		parts[index] = decoded
	}
	return parts, nil
}

func writeV1ComputerHierarchy(w http.ResponseWriter, r *http.Request, computer V1ComputerDetail, path []string) bool {
	if len(path) == 0 {
		return false
	}
	switch path[0] {
	case "packages":
		return writeV1ComputerPackages(w, r, computer, path[1:])
	case "packets":
		return writeV1ComputerPackets(w, computer, path[1:])
	default:
		return false
	}
}

func writeV1ComputerPackages(w http.ResponseWriter, r *http.Request, computer V1ComputerDetail, path []string) bool {
	if len(path) == 0 {
		packages := computer.Packages
		if role := strings.TrimSpace(r.URL.Query().Get("role")); role != "" {
			packages = make([]V1ComputerPackage, 0)
			for _, pkg := range computer.Packages {
				for _, candidate := range pkg.Roles {
					if candidate == role {
						packages = append(packages, pkg)
						break
					}
				}
			}
		}
		writeV1Collection(w, packages)
		return true
	}
	pkg, found := v1ComputerPackageByID(computer.Packages, path[0])
	if !found {
		writeV1InterfaceError(w, http.StatusNotFound, "not_found", "Package was not found on this Computer")
		return true
	}
	if len(path) == 1 {
		writeV1Response(w, pkg, http.StatusOK)
		return true
	}
	switch path[1] {
	case "workers":
		if len(path) == 2 {
			writeV1Collection(w, pkg.Workers)
			return true
		}
		worker, ok := v1WorkerByID(pkg.Workers, path[2])
		if !ok {
			writeV1InterfaceError(w, http.StatusNotFound, "not_found", "Worker was not found for this Package")
			return true
		}
		if len(path) == 3 {
			writeV1Response(w, worker, http.StatusOK)
			return true
		}
		if len(path) == 4 && path[3] == "packets" {
			writeV1Collection(w, v1PacketsUsedBy(computer, worker.ID))
			return true
		}
	case "containers":
		if len(path) == 2 {
			writeV1Collection(w, pkg.Containers)
			return true
		}
		container, ok := v1ContainerByID(pkg.Containers, path[2])
		if !ok {
			writeV1InterfaceError(w, http.StatusNotFound, "not_found", "Container was not found for this Manager Package")
			return true
		}
		if len(path) == 3 {
			writeV1Response(w, container, http.StatusOK)
			return true
		}
		if len(path) == 4 && path[3] == "workers" {
			writeV1Collection(w, v1WorkersInContainer(computer.Packages, container.ID))
			return true
		}
	case "packets":
		if len(path) == 2 {
			writeV1Collection(w, v1PacketsUsedBy(computer, pkg.ID))
			return true
		}
	}
	return false
}

func writeV1ComputerPackets(w http.ResponseWriter, computer V1ComputerDetail, path []string) bool {
	if len(path) == 0 {
		writeV1Response(w, computer.Packets, http.StatusOK)
		return true
	}
	collection, found := v1PacketCollection(computer.Packets, path[0])
	if !found {
		return false
	}
	if len(path) == 1 {
		writeV1Response(w, collection, http.StatusOK)
		return true
	}
	if len(path) == 2 {
		for _, packet := range collection.Items {
			if packet.ID == path[1] {
				writeV1Response(w, packet, http.StatusOK)
				return true
			}
		}
		writeV1InterfaceError(w, http.StatusNotFound, "not_found", "Packet was not found on this Computer")
		return true
	}
	return false
}

func v1ComputerPackageByID(packages []V1ComputerPackage, id string) (V1ComputerPackage, bool) {
	for _, pkg := range packages {
		if pkg.ID == id {
			return pkg, true
		}
	}
	return V1ComputerPackage{}, false
}

func v1WorkerByID(workers []V1SoftwareWorker, id string) (V1SoftwareWorker, bool) {
	for _, worker := range workers {
		if worker.ID == id {
			return worker, true
		}
	}
	return V1SoftwareWorker{}, false
}

func v1ContainerByID(containers []V1SoftwareContainer, id string) (V1SoftwareContainer, bool) {
	for _, container := range containers {
		if container.ID == id {
			return container, true
		}
	}
	return V1SoftwareContainer{}, false
}

func v1PacketCollection(packets V1ComputerPackets, kind string) (V1PacketCollection, bool) {
	switch kind {
	case "volumes":
		return packets.Volumes, true
	case "networks":
		return packets.Networks, true
	case "peripherals":
		return packets.Peripherals, true
	default:
		return V1PacketCollection{}, false
	}
}

func v1WorkersInContainer(packages []V1ComputerPackage, containerID string) []V1SoftwareWorker {
	workers := make([]V1SoftwareWorker, 0)
	for _, pkg := range packages {
		for _, worker := range pkg.Workers {
			if worker.ContainerID == containerID {
				workers = append(workers, worker)
			}
		}
	}
	return workers
}

func v1PacketsUsedBy(computer V1ComputerDetail, subjectID string) []V1Packet {
	packetIDs := make(map[string]struct{})
	for _, relation := range computer.Relations {
		if relation.From == subjectID && relation.Kind == "uses" {
			packetIDs[relation.To] = struct{}{}
		}
	}
	packets := make([]V1Packet, 0, len(packetIDs))
	for _, collection := range []V1PacketCollection{computer.Packets.Volumes, computer.Packets.Networks, computer.Packets.Peripherals} {
		for _, packet := range collection.Items {
			if _, ok := packetIDs[packet.ID]; ok {
				packets = append(packets, packet)
			}
		}
	}
	return packets
}

func v1AllowedBeforeOwnership(path, method string) bool {
	if path == "entity" && method == http.MethodPut {
		return true
	}
	if path == "entity/recovery" && method == http.MethodPost {
		return true
	}
	if method == http.MethodPost && strings.HasPrefix(path, "computers/") && strings.HasSuffix(path, "/actions") {
		return true
	}
	if method != http.MethodGet {
		return false
	}
	return path == "activity" || path == "capabilities" || path == "capabilities/explain" || path == "composition" ||
		path == "computers" || strings.HasPrefix(path, "computers/") || strings.HasPrefix(path, "operations/")
}

func writeV1Response(w http.ResponseWriter, value any, status int) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v1ResponseEnvelope{Data: value})
}

type v1CollectionEnvelope struct {
	Data       any    `json:"data"`
	NextCursor string `json:"nextCursor,omitempty"`
}

func writeV1Collection(w http.ResponseWriter, values any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(v1CollectionEnvelope{Data: values})
}

func decodeV1Request(w http.ResponseWriter, r *http.Request, value any) bool {
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(value); err != nil {
		writeV1InterfaceError(w, http.StatusBadRequest, "invalid_request", "invalid request: "+err.Error())
		return false
	}
	return true
}

func writeV1InterfaceError(w http.ResponseWriter, status int, code, message string) {
	payload := v1InterfaceErrorEnvelope{}
	payload.Error.Code, payload.Error.Message = code, message
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}
