package runtime

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"

	secretdelivery "github.com/xallet/xallet/protocol/secretdelivery"
)

const runtimeSecretDeliveryTTL = time.Minute

// runtimeSecretDeliveryBroker is an in-memory, one-time secret hand-off
// service. It intentionally has no persistence, list operation, or public
// API: it bridges a kernel-held ephemeral value into one selected Package
// process without serializing that value through xallet.plugin.v1.
type runtimeSecretDeliveryBroker struct {
	mu         sync.Mutex
	now        func() time.Time
	random     func([]byte) error
	sessions   map[string]string
	deliveries map[string]runtimeSecretDelivery
}

type runtimeSecretDelivery struct {
	packageID string
	value     string
	expiresAt time.Time
}

func newRuntimeSecretDeliveryBroker() *runtimeSecretDeliveryBroker {
	return &runtimeSecretDeliveryBroker{
		now:      func() time.Time { return time.Now().UTC() },
		random:   randomSecretDeliveryBytes,
		sessions: map[string]string{}, deliveries: map[string]runtimeSecretDelivery{},
	}
}

func randomSecretDeliveryBytes(bytes []byte) error {
	_, err := rand.Read(bytes)
	return err
}

// RegisterPackage creates the process-startup session used to authenticate a
// Package to the private delivery endpoint. Registering again invalidates all
// outstanding handles for the Package, so a replaced Package process cannot
// consume a hand-off intended for the current process.
func (broker *runtimeSecretDeliveryBroker) RegisterPackage(packageID string) (string, error) {
	if broker == nil {
		return "", errors.New("secret delivery broker is unavailable")
	}
	packageID = strings.TrimSpace(packageID)
	if packageID == "" {
		return "", errors.New("secret delivery Package identity is required")
	}
	session, err := broker.newOpaqueValue()
	if err != nil {
		return "", err
	}
	broker.mu.Lock()
	for handle, delivery := range broker.deliveries {
		if strings.EqualFold(delivery.packageID, packageID) {
			delete(broker.deliveries, handle)
		}
	}
	broker.sessions[packageID] = session
	broker.mu.Unlock()
	return session, nil
}

// IssueEnvironment binds one or more in-memory secret values to an exact
// selected Package. The returned references contain only opaque handles and
// environment-key names; values never enter a Package invocation payload.
func (broker *runtimeSecretDeliveryBroker) IssueEnvironment(packageID string, values map[string]string) ([]secretdelivery.Reference, error) {
	if broker == nil {
		return nil, errors.New("secret delivery broker is unavailable")
	}
	packageID = strings.TrimSpace(packageID)
	if packageID == "" {
		return nil, errors.New("secret delivery Package identity is required")
	}
	if len(values) == 0 {
		return nil, nil
	}
	keys := make([]string, 0, len(values))
	for key := range values {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	for _, key := range keys {
		if err := (secretdelivery.Reference{EnvironmentKey: key, Handle: "placeholder"}).Validate(); err != nil {
			return nil, err
		}
	}
	broker.mu.Lock()
	defer broker.mu.Unlock()
	if _, found := broker.sessions[packageID]; !found {
		return nil, fmt.Errorf("secret delivery Package %s has no active session", packageID)
	}
	now := broker.clock()
	broker.pruneExpiredLocked(now)
	references := make([]secretdelivery.Reference, 0, len(keys))
	for _, key := range keys {
		handle, err := broker.newOpaqueValueLocked()
		if err != nil {
			return nil, err
		}
		broker.deliveries[handle] = runtimeSecretDelivery{
			packageID: packageID, value: values[key], expiresAt: now.Add(runtimeSecretDeliveryTTL),
		}
		references = append(references, secretdelivery.Reference{EnvironmentKey: key, Handle: handle})
	}
	return references, nil
}

func (broker *runtimeSecretDeliveryBroker) Resolve(_ context.Context, request secretdelivery.Request) secretdelivery.Response {
	if err := request.Validate(); err != nil {
		return secretdelivery.ErrorResponse(request, "invalid secret delivery request")
	}
	if broker == nil {
		return secretdelivery.ErrorResponse(request, "secret delivery is unavailable")
	}
	broker.mu.Lock()
	defer broker.mu.Unlock()
	now := broker.clock()
	broker.pruneExpiredLocked(now)
	session, found := broker.sessions[request.PackageID]
	if !found || subtle.ConstantTimeCompare([]byte(session), []byte(request.Session)) != 1 {
		return secretdelivery.ErrorResponse(request, "secret delivery is not authorized")
	}
	delivery, found := broker.deliveries[request.Handle]
	if !found || !strings.EqualFold(delivery.packageID, request.PackageID) {
		return secretdelivery.ErrorResponse(request, "secret delivery handle is unavailable")
	}
	if !delivery.expiresAt.After(now) {
		delete(broker.deliveries, request.Handle)
		return secretdelivery.ErrorResponse(request, "secret delivery handle has expired")
	}
	// Consume before returning. A transport retry after an uncertain response
	// cannot retrieve the same value again; the kernel must issue a new handle.
	delete(broker.deliveries, request.Handle)
	return secretdelivery.NewResponse(request, delivery.value)
}

func (broker *runtimeSecretDeliveryBroker) Clear() {
	if broker == nil {
		return
	}
	broker.mu.Lock()
	broker.sessions = map[string]string{}
	broker.deliveries = map[string]runtimeSecretDelivery{}
	broker.mu.Unlock()
}

func (broker *runtimeSecretDeliveryBroker) clock() time.Time {
	if broker == nil || broker.now == nil {
		return time.Now().UTC()
	}
	return broker.now().UTC()
}

func (broker *runtimeSecretDeliveryBroker) newOpaqueValue() (string, error) {
	broker.mu.Lock()
	defer broker.mu.Unlock()
	return broker.newOpaqueValueLocked()
}

func (broker *runtimeSecretDeliveryBroker) newOpaqueValueLocked() (string, error) {
	bytes := make([]byte, 32)
	if broker.random == nil {
		broker.random = randomSecretDeliveryBytes
	}
	if err := broker.random(bytes); err != nil {
		return "", fmt.Errorf("generate secret delivery handle: %w", err)
	}
	return base64.RawURLEncoding.EncodeToString(bytes), nil
}

func (broker *runtimeSecretDeliveryBroker) pruneExpiredLocked(now time.Time) {
	for handle, delivery := range broker.deliveries {
		if !delivery.expiresAt.After(now) {
			delete(broker.deliveries, handle)
		}
	}
}
