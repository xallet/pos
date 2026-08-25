package kernel

import (
	"context"
	"fmt"
	"sync"
	"time"

	"github.com/akive/xallet/backend/protocol"
)

// StateStore is the kernel-owned persistence boundary for Package state. A
// concrete implementation may use SQLite or another store, but Packages only
// see protocol.StateRequest and protocol.StateValue.
type StateStore interface {
	HandleState(context.Context, protocol.StateRequest) protocol.StateResponse
}

// StateBroker binds a state client to one Package identity before forwarding
// requests to the kernel store. The transport or process host supplies the
// binding; the Package cannot change it in a request payload.
type StateBroker struct {
	packageID string
	store     StateStore
}

func NewStateBroker(packageID string, store StateStore) (*StateBroker, error) {
	if err := validateBoundPackageID(packageID); err != nil {
		return nil, err
	}
	if store == nil {
		return nil, fmt.Errorf("state broker requires a store")
	}
	return &StateBroker{packageID: packageID, store: store}, nil
}

func (broker *StateBroker) HandleState(ctx context.Context, request protocol.StateRequest) protocol.StateResponse {
	if broker == nil || broker.store == nil {
		return protocol.NewStateErrorResponse(request, "state.unavailable", "state broker is unavailable", true)
	}
	if request.PackageID != broker.packageID {
		return protocol.NewStateErrorResponse(request, "state.forbidden", "Package is not authorized for this state namespace", false)
	}
	return broker.store.HandleState(ctx, request)
}

// HandlePackageRequest adapts the state contract to the normal Package IPC or
// RPC envelope, allowing the existing transports to carry state without
// exposing a second database-facing channel.
func (broker *StateBroker) HandlePackageRequest(ctx context.Context, request protocol.Request) protocol.Response {
	stateRequest, err := protocol.StateRequestFromPackage(request)
	if err != nil {
		return protocol.Response{Protocol: protocol.PackageProtocolVersion, RequestID: request.RequestID, Error: &protocol.Error{Code: "invalid_request", Message: err.Error()}}
	}
	stateResponse := broker.HandleState(ctx, stateRequest)
	response, err := protocol.NewStatePackageResponse(request, stateResponse)
	if err != nil {
		return protocol.Response{Protocol: protocol.PackageProtocolVersion, RequestID: request.RequestID, Error: &protocol.Error{Code: "state.encode_error", Message: err.Error()}}
	}
	return response
}

type memoryStateKey struct {
	packageID string
	namespace string
	key       string
}

type MemoryStateStore struct {
	mu      sync.RWMutex
	values  map[memoryStateKey]protocol.StateValue
	version map[memoryStateKey]uint64
	now     func() time.Time
}

func NewMemoryStateStore() *MemoryStateStore {
	return &MemoryStateStore{values: make(map[memoryStateKey]protocol.StateValue), version: make(map[memoryStateKey]uint64), now: func() time.Time { return time.Now().UTC() }}
}

func (store *MemoryStateStore) HandleState(ctx context.Context, request protocol.StateRequest) protocol.StateResponse {
	if err := ctxErr(ctx); err != nil {
		return protocol.NewStateErrorResponse(request, "state.cancelled", err.Error(), true)
	}
	if err := protocol.ValidateStateRequest(request); err != nil {
		return protocol.NewStateErrorResponse(request, "state.invalid_request", err.Error(), false)
	}
	if store == nil {
		return protocol.NewStateErrorResponse(request, "state.unavailable", "state store is unavailable", true)
	}
	identity := memoryStateKey{packageID: request.PackageID, namespace: request.Namespace, key: request.Key}
	switch request.Operation {
	case protocol.StateGet:
		store.mu.RLock()
		value, found := store.values[identity]
		store.mu.RUnlock()
		if !found {
			return protocol.NewStateErrorResponse(request, "state.not_found", "state value was not found", false)
		}
		return protocol.NewStateResponse(request, &value)
	case protocol.StatePut:
		store.mu.Lock()
		defer store.mu.Unlock()
		if !stateVersionMatches(store.values, identity, request.ExpectedVersion) {
			return protocol.NewStateErrorResponse(request, "state.conflict", "state value changed since the expected version", true)
		}
		version := store.version[identity] + 1
		value := protocol.StateValue{
			PackageID: request.PackageID,
			Namespace: request.Namespace,
			Key:       request.Key,
			Version:   version,
			Value:     append([]byte(nil), request.Value...),
			UpdatedAt: store.now(),
		}
		store.values[identity] = value
		store.version[identity] = version
		return protocol.NewStateResponse(request, &value)
	case protocol.StateDelete:
		store.mu.Lock()
		defer store.mu.Unlock()
		value, found := store.values[identity]
		if !found {
			return protocol.NewStateErrorResponse(request, "state.not_found", "state value was not found", false)
		}
		if request.ExpectedVersion != nil && value.Version != *request.ExpectedVersion {
			return protocol.NewStateErrorResponse(request, "state.conflict", "state value changed since the expected version", true)
		}
		delete(store.values, identity)
		return protocol.NewStateResponse(request, &value)
	default:
		return protocol.NewStateErrorResponse(request, "state.invalid_request", "unsupported state operation", false)
	}
}

func stateVersionMatches(values map[memoryStateKey]protocol.StateValue, key memoryStateKey, expected *uint64) bool {
	if expected == nil {
		return true
	}
	value, found := values[key]
	if !found {
		return *expected == 0
	}
	return value.Version == *expected
}

func validateBoundPackageID(packageID string) error {
	request := protocol.StateRequest{Protocol: protocol.StateProtocolVersion, RequestID: "broker", Operation: protocol.StateGet, PackageID: packageID, Namespace: "default", Key: "probe"}
	if err := protocol.ValidateStateRequest(request); err != nil {
		return fmt.Errorf("invalid state broker Package: %w", err)
	}
	return nil
}

func ctxErr(ctx context.Context) error {
	if ctx == nil {
		return nil
	}
	select {
	case <-ctx.Done():
		return ctx.Err()
	default:
		return nil
	}
}
