package runtime

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base32"
	"encoding/base64"
	"errors"
	"fmt"
	"reflect"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	packagekernel "github.com/xallet/xallet/kernel"
)

var _ packagekernel.ControlEventStore = (*Store)(nil)

var (
	ErrNodeNotFound               = errors.New("node not found")
	ErrNodeNotTrusted             = errors.New("node is not trusted for sync")
	ErrInvalidControlEvent        = packagekernel.ErrInvalidControlEvent
	ErrPairingTokenNotFound       = errors.New("pairing token not found")
	ErrPairingTokenExpired        = errors.New("pairing token expired")
	ErrPairingTokenUsed           = errors.New("pairing token already used")
	ErrPairingRoleNotAllowed      = errors.New("pairing token does not allow node role")
	ErrPairingEntityMismatch      = errors.New("pairing token entity does not match node")
	ErrPairingSignatureInvalid    = errors.New("pairing claim signature is invalid")
	ErrPairingCertificateInvalid  = errors.New("pairing Node RPC certificate is invalid")
	ErrRuntimeCompositionConflict = errors.New("runtime composition revision conflict")
)

type Store struct {
	host                         HostKind
	catalog                      Catalog
	mu                           sync.RWMutex
	states                       map[string]State
	manifests                    map[string]Manifest
	events                       []ChannelEvent
	nodes                        map[string]NodeRecord
	control                      []ControlEvent
	controlWake                  chan struct{}
	pocketRuntimes               map[string]PocketRuntimeRecord
	pockets                      map[string]PocketRecord
	disks                        map[string]DiskRecord
	drives                       map[string]DriveRecord
	driveMounts                  map[string]DriveMountRecord
	pairingTokens                map[string]PairingToken
	localIdentity                *LocalNodeIdentity
	eventSeq                     int64
	nodeSeq                      int64
	syncSeq                      int64
	statePath                    string
	snapshot                     stateSnapshotStore
	controlPlane                 *ControlPlane
	nodeKeyStore                 NodeKeyStore
	runtimeComposition           RuntimeComposition
	hasRuntimeComposition        bool
	runtimeCompositionTransition *RuntimeCompositionTransition
}

func NewStore(host HostKind, catalog Catalog) *Store {
	states := make(map[string]State)
	manifests := make(map[string]Manifest)
	now := time.Now().UTC()
	for _, load := range catalog.List() {
		states[load.ID] = newLoadState(host, load, now)
		manifests[load.ID] = load
	}
	store := &Store{
		host:           host,
		catalog:        catalog,
		states:         states,
		manifests:      manifests,
		events:         []ChannelEvent{},
		nodes:          map[string]NodeRecord{},
		control:        []ControlEvent{},
		controlWake:    make(chan struct{}),
		pocketRuntimes: map[string]PocketRuntimeRecord{},
		pockets:        map[string]PocketRecord{},
		disks:          map[string]DiskRecord{},
		drives:         map[string]DriveRecord{},
		driveMounts:    map[string]DriveMountRecord{},
		pairingTokens:  map[string]PairingToken{},
		nodeKeyStore:   newMemoryNodeKeyStore(),
	}
	for _, load := range catalog.List() {
		store.ensureManifestPocketLocked(load)
	}
	return store
}

func (s *Store) RegisterRuntimeManifest(load Manifest) (State, error) {
	if load.ID == "" || load.ServiceID == "" {
		return State{}, errors.New("runtime manifest requires loadId and service id")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	previous, hadPrevious := s.manifests[load.ID]
	s.manifests[load.ID] = load
	s.ensureManifestPocketLocked(load)
	if existing, ok := s.states[load.ID]; ok {
		if err := s.persistLocked(); err != nil {
			if hadPrevious {
				s.manifests[load.ID] = previous
			} else {
				delete(s.manifests, load.ID)
			}
			return State{}, err
		}
		return cloneState(existing), nil
	}
	state := newLoadState(s.host, load, time.Now().UTC())
	s.states[load.ID] = state
	if err := s.persistLocked(); err != nil {
		delete(s.states, load.ID)
		if hadPrevious {
			s.manifests[load.ID] = previous
		} else {
			delete(s.manifests, load.ID)
		}
		return State{}, err
	}
	return cloneState(state), nil
}

// DesiredRuntimeComposition returns the last composition accepted through the
// control plane. It is deliberately separate from the catalog: the catalog is
// what is available, while this is what the host intends to activate.
func (s *Store) DesiredRuntimeComposition() (RuntimeComposition, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if !s.hasRuntimeComposition {
		return RuntimeComposition{}, false
	}
	return cloneRuntimeComposition(s.runtimeComposition), true
}

// SetDesiredRuntimeComposition persists a new Package composition revision.
// Worker and Load records are not recreated or deleted when this changes.
func (s *Store) SetDesiredRuntimeComposition(composition RuntimeComposition, expectedRevision *uint64) (RuntimeComposition, error) {
	composition.Configured = true
	if err := validateRuntimeComposition(composition); err != nil {
		return RuntimeComposition{}, err
	}
	if strings.TrimSpace(composition.ID) == "" {
		return RuntimeComposition{}, errors.New("runtime composition id is required")
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	if s.runtimeCompositionTransition != nil {
		return RuntimeComposition{}, errors.New("runtime composition transition is already in progress")
	}
	if expectedRevision != nil {
		currentRevision := uint64(0)
		if s.hasRuntimeComposition {
			currentRevision = s.runtimeComposition.Revision
		}
		if *expectedRevision != currentRevision {
			return RuntimeComposition{}, fmt.Errorf("%w: expected %d, current %d", ErrRuntimeCompositionConflict, *expectedRevision, currentRevision)
		}
	}
	previous, hadPrevious := s.runtimeComposition, s.hasRuntimeComposition
	currentRevision := uint64(0)
	if hadPrevious {
		currentRevision = previous.Revision
	}
	composition.Revision = currentRevision + 1
	s.runtimeComposition = cloneRuntimeComposition(composition)
	s.hasRuntimeComposition = true
	if err := s.persistSnapshotLocked(); err != nil {
		s.runtimeComposition, s.hasRuntimeComposition = previous, hadPrevious
		return RuntimeComposition{}, err
	}
	return cloneRuntimeComposition(composition), nil
}

// PrepareRuntimeCompositionTransition durably records that the runtime is
// about to replace its active Package generation. It does not change the
// desired composition yet, so a restart before Commit can safely retain the
// previous selection.
func (s *Store) PrepareRuntimeCompositionTransition(next RuntimeComposition, expectedRevision uint64) error {
	if s == nil {
		return errors.New("runtime store is unavailable")
	}
	next.Configured = true
	if err := validateRuntimeComposition(next); err != nil {
		return err
	}
	if strings.TrimSpace(next.ID) == "" {
		return errors.New("runtime composition id is required")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.runtimeCompositionTransition != nil {
		return errors.New("runtime composition transition is already in progress")
	}
	currentRevision := uint64(0)
	if s.hasRuntimeComposition {
		currentRevision = s.runtimeComposition.Revision
	}
	if currentRevision != expectedRevision {
		return fmt.Errorf("%w: expected %d, current %d", ErrRuntimeCompositionConflict, expectedRevision, currentRevision)
	}
	next.Revision = currentRevision + 1
	transition := RuntimeCompositionTransition{
		Next: next, ExpectedRevision: expectedRevision,
		Phase: runtimeCompositionTransitionPrepared,
	}
	if s.hasRuntimeComposition {
		previous := cloneRuntimeComposition(s.runtimeComposition)
		transition.Previous = &previous
		transition.HadPrevious = true
	}
	s.runtimeCompositionTransition = &transition
	if err := s.persistSnapshotLocked(); err != nil {
		s.runtimeCompositionTransition = nil
		return err
	}
	return nil
}

// CommitRuntimeCompositionTransition makes the prepared composition the
// durable desired state. The phase and composition are persisted together so
// a crash cannot leave a new desired composition without a recovery marker.
func (s *Store) CommitRuntimeCompositionTransition(composition RuntimeComposition, expectedRevision uint64) (RuntimeComposition, error) {
	if s == nil {
		return RuntimeComposition{}, errors.New("runtime store is unavailable")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	transition := s.runtimeCompositionTransition
	if transition == nil || transition.Phase != runtimeCompositionTransitionPrepared {
		return RuntimeComposition{}, errors.New("runtime composition transition is not prepared")
	}
	if transition.ExpectedRevision != expectedRevision || !sameRuntimeCompositionIntent(composition, transition.Next) {
		return RuntimeComposition{}, errors.New("runtime composition transition does not match the prepared selection")
	}
	composition.Configured = true
	composition.Revision = transition.Next.Revision
	if err := validateRuntimeComposition(composition); err != nil {
		return RuntimeComposition{}, err
	}
	// Keep the prepared selection's complete declarative content authoritative;
	// the caller's object may have arrived with an unset revision only.
	composition = cloneRuntimeComposition(transition.Next)
	previousComposition, previousHasComposition := s.runtimeComposition, s.hasRuntimeComposition
	previousPhase := transition.Phase
	s.runtimeComposition = composition
	s.hasRuntimeComposition = true
	transition.Phase = runtimeCompositionTransitionDurable
	if err := s.persistSnapshotLocked(); err != nil {
		s.runtimeComposition, s.hasRuntimeComposition = previousComposition, previousHasComposition
		transition.Phase = previousPhase
		return RuntimeComposition{}, err
	}
	return cloneRuntimeComposition(composition), nil
}

// AbortRuntimeCompositionTransition clears an interrupted transition. If the
// new desired state was already durable, it restores the previous desired
// selection in the same snapshot write before returning control to the caller.
func (s *Store) AbortRuntimeCompositionTransition() error {
	if s == nil {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	transition := s.runtimeCompositionTransition
	if transition == nil {
		return nil
	}
	previousComposition, previousHasComposition := s.runtimeComposition, s.hasRuntimeComposition
	if transition.Phase == runtimeCompositionTransitionDurable {
		if transition.HadPrevious && transition.Previous != nil {
			s.runtimeComposition = cloneRuntimeComposition(*transition.Previous)
			s.hasRuntimeComposition = true
		} else {
			s.runtimeComposition = RuntimeComposition{}
			s.hasRuntimeComposition = false
		}
	}
	s.runtimeCompositionTransition = nil
	if err := s.persistSnapshotLocked(); err != nil {
		s.runtimeComposition, s.hasRuntimeComposition = previousComposition, previousHasComposition
		s.runtimeCompositionTransition = transition
		return err
	}
	return nil
}

// FinalizeRuntimeCompositionTransition removes a completed marker. If a
// daemon crashes before this best-effort cleanup, startup still has a durable
// composition and can safely clear the marker itself.
func (s *Store) FinalizeRuntimeCompositionTransition() error {
	if s == nil {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.runtimeCompositionTransition == nil {
		return nil
	}
	transition := s.runtimeCompositionTransition
	s.runtimeCompositionTransition = nil
	if err := s.persistSnapshotLocked(); err != nil {
		s.runtimeCompositionTransition = transition
		return err
	}
	return nil
}

// ListRuntimeManifestsForPackage identifies Worker Loads whose process driver
// is supplied by one Package. The manifest and state remain owned by Xallet;
// this only provides the lifecycle set that a Package change must address.
func (s *Store) ListRuntimeManifestsForPackage(packageID string) []Manifest {
	packageID = strings.TrimSpace(packageID)
	if packageID == "" {
		return nil
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	values := []Manifest{}
	for _, manifest := range s.manifests {
		if manifestUsesPackage(manifest, packageID) {
			values = append(values, manifest)
		}
	}
	sort.Slice(values, func(i, j int) bool { return values[i].ID < values[j].ID })
	return values
}

// QuarantinePackageWorkers pauses Workers supplied by a removed Package while
// retaining desired state, Worker identity, logs, and restart history.
func (s *Store) QuarantinePackageWorkers(packageID, reason string) []State {
	packageID = strings.TrimSpace(packageID)
	if packageID == "" {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	now := time.Now().UTC()
	values := []State{}
	for loadID, manifest := range s.manifests {
		if !manifestUsesPackage(manifest, packageID) {
			continue
		}
		state, ok := s.states[loadID]
		if !ok || state.DesiredStatus != StatusRunning {
			continue
		}
		state.Status = StatusFailed
		state.Message = reason
		state.Reconcile.Quarantined = true
		state.Reconcile.QuarantineReason = reason
		state.Reconcile.NextRestartAt = nil
		state.UpdatedAt = now
		s.states[loadID] = state
		values = append(values, cloneState(state))
	}
	_ = s.persistLocked()
	return values
}

// ResumePackageWorkers removes the Package-unavailable quarantine without
// changing the desired running intent. The next reconciliation can then start
// the same Worker ID against the newly active Package.
func (s *Store) ResumePackageWorkers(packageID string) []State {
	packageID = strings.TrimSpace(packageID)
	if packageID == "" {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	values := []State{}
	for loadID, manifest := range s.manifests {
		if !manifestUsesPackage(manifest, packageID) {
			continue
		}
		state, ok := s.states[loadID]
		if !ok || !state.Reconcile.Quarantined || state.Reconcile.QuarantineReason == "" {
			continue
		}
		state.Reconcile.Quarantined = false
		state.Reconcile.QuarantineReason = ""
		state.Reconcile.NextRestartAt = nil
		state.Message = "Worker Package is active; awaiting reconciliation"
		state.UpdatedAt = time.Now().UTC()
		s.states[loadID] = state
		values = append(values, cloneState(state))
	}
	_ = s.persistLocked()
	return values
}

func manifestUsesPackage(manifest Manifest, packageID string) bool {
	for _, target := range manifest.Hosts {
		if target.Enabled && target.Driver != nil && strings.TrimSpace(target.Driver.Package) == packageID {
			return true
		}
	}
	return false
}

func (s *Store) ensurePocketLocked(pocketID, applicationID, name string) PocketRecord {
	pocket := s.pockets[pocketID]
	if pocket.PocketID == "" {
		pocket = PocketRecord{PocketID: pocketID, Items: []PocketItem{}, LoadIDs: []string{}}
	}
	if applicationID != "" {
		pocket.ApplicationID = applicationID
	}
	if name != "" {
		pocket.Name = name
	}
	s.pockets[pocketID] = pocket
	return pocket
}

func (s *Store) ensureManifestPocketLocked(manifest Manifest) PocketRecord {
	for _, existing := range s.pockets {
		if containsPocketString(existing.LoadIDs, manifest.ID) {
			return existing
		}
		for _, item := range existing.Items {
			if containsPocketString(item.LoadIDs, manifest.ID) {
				return existing
			}
		}
	}
	pocket := s.ensurePocketLocked(uuid.NewString(), "", manifest.ServiceID)
	item := itemForManifest(manifest, manifest.ID)
	for index := range pocket.Items {
		if pocket.Items[index].ID == item.ID {
			if !containsPocketString(pocket.Items[index].LoadIDs, manifest.ID) {
				pocket.Items[index].LoadIDs = append(pocket.Items[index].LoadIDs, manifest.ID)
			}
			s.pockets[pocket.PocketID] = pocket
			return pocket
		}
	}
	pocket.Items = append(pocket.Items, item)
	if !containsPocketString(pocket.LoadIDs, manifest.ID) {
		pocket.LoadIDs = append(pocket.LoadIDs, manifest.ID)
	}
	s.pockets[pocket.PocketID] = pocket
	return pocket
}

func (s *Store) PocketIDForLoad(loadID string) string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	for pocketID, pocket := range s.pockets {
		if containsPocketString(pocket.LoadIDs, loadID) {
			return pocketID
		}
		for _, item := range pocket.Items {
			if containsPocketString(item.LoadIDs, loadID) {
				return pocketID
			}
		}
	}
	return ""
}

func containsPocketString(values []string, target string) bool {
	for _, value := range values {
		if value == target {
			return true
		}
	}
	return false
}

func (s *Store) UpsertPocket(input PocketInput) (PocketRecord, error) {
	return s.upsertPocket(input, false)
}

func (s *Store) upsertPocket(input PocketInput, replicated bool) (PocketRecord, error) {
	items, err := normalizePocketItems(input.Items, nil)
	if err != nil {
		return PocketRecord{}, err
	}
	composition, err := normalizePocketComposition(input.Composition)
	if err != nil {
		return PocketRecord{}, err
	}
	if err := validateDistributedPocketItems(composition, items); err != nil {
		return PocketRecord{}, err
	}
	pocketID := strings.TrimSpace(input.ID)
	if pocketID == "" {
		pocketID = uuid.NewString()
	}
	if _, err := uuid.Parse(pocketID); err != nil {
		return PocketRecord{}, errors.New("pocket id must be a UUID")
	}
	if err := validateKernelPocket(pocketID, items); err != nil {
		return PocketRecord{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	pocket := s.ensurePocketLocked(pocketID, strings.TrimSpace(input.ApplicationID), strings.TrimSpace(input.Name))
	if input.Composition != nil {
		pocket.Composition = composition
	}
	if input.Items != nil {
		previousItems := make(map[string]PocketItem, len(pocket.Items))
		for _, previous := range pocket.Items {
			previousItems[previous.ID] = previous
		}
		retired := map[string]bool{}
		for index := range items {
			if previous, ok := previousItems[items[index].ID]; ok {
				if previous.Kind == PocketItemOrganizer && items[index].Kind == PocketItemOrganizer && previous.OrganizerState != nil {
					state := clonePocketOrganizerState(*previous.OrganizerState)
					items[index].OrganizerState = &state
				}
				if previous.Runtime != nil {
					items[index].Runtime = clonePocketItemRuntime(previous.Runtime)
				}
				if pocketItemsEquivalent(previous, items[index]) {
					items[index].LoadIDs = append([]string(nil), previous.LoadIDs...)
					if !replicated {
						for _, loadID := range previous.LoadIDs {
							if state, exists := s.states[loadID]; exists {
								state.DesiredStatus = itemDesiredStatus(items[index])
								state.Message = "desired state follows pocket item"
								state.UpdatedAt = time.Now().UTC()
								s.states[loadID] = state
							}
						}
					}
				} else {
					for _, loadID := range previous.LoadIDs {
						s.retireLoadLocked(loadID, "pocket item changed; load is being replaced")
						retired[loadID] = true
					}
				}
			}
		}
		for _, previous := range pocket.Items {
			found := false
			for _, next := range items {
				if next.ID == previous.ID {
					found = true
					break
				}
			}
			if !found {
				for _, loadID := range previous.LoadIDs {
					s.retireLoadLocked(loadID, "pocket item removed; load is being stopped")
					retired[loadID] = true
				}
			}
		}
		filteredLoadIDs := pocket.LoadIDs[:0]
		for _, loadID := range pocket.LoadIDs {
			if !retired[loadID] {
				filteredLoadIDs = append(filteredLoadIDs, loadID)
			}
		}
		pocket.LoadIDs = filteredLoadIDs
		pocket.Items = items
	}
	for index := range pocket.Items {
		pocket.Items[index].LoadIDs = append([]string(nil), pocket.Items[index].LoadIDs...)
	}
	if err := s.materializePocketItemsLocked(&pocket, replicated); err != nil {
		return PocketRecord{}, err
	}
	s.pockets[pocketID] = pocket
	if err := s.persistLocked(); err != nil {
		return PocketRecord{}, err
	}
	pocket.Items = clonePocketItems(pocket.Items)
	pocket.LoadIDs = append([]string(nil), pocket.LoadIDs...)
	return pocket, nil
}

// ApplyReplicatedPocketIntent accepts only portable Pocket declaration from a
// peer. It preserves the declared desired state on the Item, but holds the
// receiving Computer's materialized Loads stopped until a signed placement
// command authorizes execution on that Computer.
func (s *Store) ApplyReplicatedPocketIntent(intent PocketIntent) (PocketRecord, error) {
	input, err := pocketInputFromIntent(intent)
	if err != nil {
		return PocketRecord{}, err
	}
	return s.upsertPocket(input, true)
}

func pocketItemsEquivalent(previous, next PocketItem) bool {
	previous.LoadIDs = nil
	next.LoadIDs = nil
	previous.Runtime = nil
	next.Runtime = nil
	// Replica count is reconciled independently so scaling preserves the
	// identities of existing replicas and only creates or retires the delta.
	previous.Replicas = 0
	next.Replicas = 0
	return reflect.DeepEqual(previous, next)
}

func (s *Store) retireLoadLocked(loadID, message string) {
	if state, ok := s.states[loadID]; ok {
		state.DesiredStatus = StatusStopped
		state.Message = message
		state.UpdatedAt = time.Now().UTC()
		s.states[loadID] = state
	}
}

func (s *Store) MaterializePocketItems() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for pocketID, pocket := range s.pockets {
		if err := s.materializePocketItemsLocked(&pocket, false); err != nil {
			return err
		}
		s.pockets[pocketID] = pocket
	}
	return s.persistLocked()
}

func (s *Store) EnsurePocketGroups(applicationID, name string, pockets []PlannedPocket) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, planned := range pockets {
		if planned.PocketID == "" {
			continue
		}
		s.ensurePocketLocked(planned.PocketID, applicationID, name)
	}
	return s.persistLocked()
}

func (s *Store) AttachLoadToPocket(pocketID, loadID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	pocket := s.ensurePocketLocked(pocketID, "", "")
	for _, existing := range pocket.LoadIDs {
		if existing == loadID {
			return nil
		}
	}
	pocket.LoadIDs = append(pocket.LoadIDs, loadID)
	for index := range pocket.Items {
		if containsPocketString(pocket.Items[index].LoadIDs, loadID) {
			break
		}
		if pocket.Items[index].ID == loadID {
			pocket.Items[index].LoadIDs = append(pocket.Items[index].LoadIDs, loadID)
			break
		}
	}
	s.pockets[pocketID] = pocket
	return s.persistLocked()
}

func (s *Store) ReplacePocketLoads(applicationID string, instances []Load) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	application, applicationExists := s.pocketRuntimes[applicationID]
	if !applicationExists {
		return ErrPocketNotFound
	}
	s.syncApplicationPocketsLocked(application)
	instancesByLoad := map[string]Load{}
	for _, instance := range instances {
		loadID := instance.LoadID
		if loadID == "" {
			loadID = pocketLoadID(applicationID, instance.ServiceID, instance.Replica)
		}
		instancesByLoad[loadID] = instance
	}
	for pocketID, pocket := range s.pockets {
		if pocket.ApplicationID != applicationID {
			continue
		}
		for _, item := range pocket.Items {
			for _, loadID := range item.LoadIDs {
				state, ok := s.states[loadID]
				if !ok {
					continue
				}
				instance, running := instancesByLoad[loadID]
				if !running {
					state.Status = StatusStopped
					state.Message = "application service Load is not running"
				} else {
					switch instance.Status {
					case LoadRunning:
						state.Status = StatusRunning
					case LoadCreated:
						state.Status = StatusStarting
					case LoadFailed:
						state.Status = StatusFailed
					default:
						state.Status = StatusStopped
					}
					state.Message = instance.LastError
					if state.Message == "" {
						state.Message = "application service Load observed"
					}
					if instance.Health != "" {
						if instance.Healthy {
							state.Health.Status = HealthHealthy
						} else {
							state.Health.Status = HealthUnhealthy
						}
						state.Health.Message = instance.Health
					}
				}
				state.UpdatedAt = time.Now().UTC()
				s.states[loadID] = state
			}
		}
		s.pockets[pocketID] = pocket
	}
	return s.persistLocked()
}

func (s *Store) ListPocketRecords() []PocketRecord {
	s.mu.RLock()
	defer s.mu.RUnlock()
	values := make([]PocketRecord, 0, len(s.pockets))
	for _, pocket := range s.pockets {
		pocket.LoadIDs = append([]string(nil), pocket.LoadIDs...)
		pocket.Items = clonePocketItems(pocket.Items)
		values = append(values, pocket)
	}
	sort.Slice(values, func(i, j int) bool { return values[i].PocketID < values[j].PocketID })
	return values
}

func (s *Store) GetPocketRecord(pocketID string) (PocketRecord, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	pocket, ok := s.pockets[pocketID]
	if !ok {
		return PocketRecord{}, false
	}
	pocket.Items = clonePocketItems(pocket.Items)
	pocket.LoadIDs = append([]string(nil), pocket.LoadIDs...)
	return pocket, true
}

func (s *Store) SetPocketItemOrganizerState(pocketID, itemID string, state PocketOrganizerState) (PocketRecord, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	pocket, ok := s.pockets[pocketID]
	if !ok {
		return PocketRecord{}, ErrPocketNotFound
	}
	itemIndex := -1
	for index := range pocket.Items {
		if pocket.Items[index].ID == itemID && pocket.Items[index].Kind == PocketItemOrganizer {
			itemIndex = index
			break
		}
	}
	if itemIndex < 0 {
		return PocketRecord{}, errors.New("organizer Item not found")
	}
	pocket.Items[itemIndex].OrganizerState = func() *PocketOrganizerState {
		cloned := clonePocketOrganizerState(state)
		return &cloned
	}()
	s.pockets[pocketID] = pocket
	if err := s.persistLocked(); err != nil {
		return PocketRecord{}, err
	}
	pocket.Items = clonePocketItems(pocket.Items)
	pocket.LoadIDs = append([]string(nil), pocket.LoadIDs...)
	return pocket, nil
}

func (s *Store) SetPocketItemState(pocketID, itemID string, state PocketItemState) (PocketRecord, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	pocket, ok := s.pockets[pocketID]
	if !ok {
		return PocketRecord{}, ErrPocketNotFound
	}
	for index := range pocket.Items {
		if pocket.Items[index].ID != itemID {
			continue
		}
		copy := state
		pocket.Items[index].State = &copy
		s.pockets[pocketID] = pocket
		if err := s.persistLocked(); err != nil {
			return PocketRecord{}, err
		}
		pocket.Items = clonePocketItems(pocket.Items)
		return pocket, nil
	}
	return PocketRecord{}, errors.New("pocket item not found")
}

// SetPocketItemContainerRuntime records the selected Computer execution
// foundation for a container Item. This is runtime observation, not authored
// Pocket intent, so it does not replace or re-identify its materialized Loads.
func (s *Store) SetPocketItemContainerRuntime(pocketID, itemID string, state PocketContainerRuntime) (PocketRecord, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	pocket, ok := s.pockets[pocketID]
	if !ok {
		return PocketRecord{}, ErrPocketNotFound
	}
	for index := range pocket.Items {
		item := &pocket.Items[index]
		if item.ID != itemID || item.Kind != PocketItemContainer {
			continue
		}
		if item.Runtime == nil {
			item.Runtime = &PocketItemRuntime{}
		}
		if item.Runtime.Container != nil && reflect.DeepEqual(*item.Runtime.Container, state) {
			pocket.Items = clonePocketItems(pocket.Items)
			pocket.LoadIDs = append([]string(nil), pocket.LoadIDs...)
			return pocket, nil
		}
		copy := state
		item.Runtime.Container = &copy
		s.pockets[pocketID] = pocket
		if err := s.persistLocked(); err != nil {
			return PocketRecord{}, err
		}
		pocket.Items = clonePocketItems(pocket.Items)
		pocket.LoadIDs = append([]string(nil), pocket.LoadIDs...)
		return pocket, nil
	}
	return PocketRecord{}, errors.New("container Pocket item not found")
}

// SetPocketItemVirtualizerRuntime records the local Organizer selection and the
// observed guest Computer for a virtualizer Item. Neither is portable Pocket
// intent and neither exposes guest-private connection data.
func (s *Store) SetPocketItemVirtualizerRuntime(pocketID, itemID string, state PocketVirtualizerRuntime) (PocketRecord, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	pocket, ok := s.pockets[pocketID]
	if !ok {
		return PocketRecord{}, ErrPocketNotFound
	}
	for index := range pocket.Items {
		item := &pocket.Items[index]
		if item.ID != itemID || item.Kind != PocketItemVirtualizer {
			continue
		}
		if item.Runtime == nil {
			item.Runtime = &PocketItemRuntime{}
		}
		if item.Runtime.Virtualizer != nil && reflect.DeepEqual(*item.Runtime.Virtualizer, state) {
			pocket.Items = clonePocketItems(pocket.Items)
			pocket.LoadIDs = append([]string(nil), pocket.LoadIDs...)
			return pocket, nil
		}
		copy := state
		item.Runtime.Virtualizer = &copy
		s.pockets[pocketID] = pocket
		if err := s.persistLocked(); err != nil {
			return PocketRecord{}, err
		}
		pocket.Items = clonePocketItems(pocket.Items)
		pocket.LoadIDs = append([]string(nil), pocket.LoadIDs...)
		return pocket, nil
	}
	return PocketRecord{}, errors.New("virtualizer Pocket item not found")
}

func (s *Store) DecidePocketItemOrganizerApproval(pocketID, itemID, approvalID string, approve bool) (PocketRecord, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	pocket, ok := s.pockets[pocketID]
	if !ok {
		return PocketRecord{}, ErrPocketNotFound
	}
	itemIndex := -1
	for index := range pocket.Items {
		if pocket.Items[index].ID == itemID && pocket.Items[index].Kind == PocketItemOrganizer {
			itemIndex = index
			break
		}
	}
	if itemIndex < 0 || pocket.Items[itemIndex].OrganizerState == nil {
		return PocketRecord{}, errors.New("organizer Item approval is not pending")
	}
	state := *pocket.Items[itemIndex].OrganizerState
	if state.ApprovalStatus != OrganizerApprovalPending {
		return PocketRecord{}, errors.New("organizer Item approval is not pending")
	}
	if strings.TrimSpace(approvalID) != "" && approvalID != state.ApprovalID {
		return PocketRecord{}, errors.New("organizer Item approval does not match")
	}
	if approve {
		state.ApprovalStatus = OrganizerApprovalApproved
		state.Message = "organizer change approved; awaiting reconciliation"
	} else {
		state.ApprovalStatus = OrganizerApprovalRejected
		state.Message = "organizer change rejected"
	}
	state.UpdatedAt = time.Now().UTC()
	pocket.Items[itemIndex].OrganizerState = &state
	s.pockets[pocketID] = pocket
	if err := s.persistLocked(); err != nil {
		return PocketRecord{}, err
	}
	pocket.Items = clonePocketItems(pocket.Items)
	pocket.LoadIDs = append([]string(nil), pocket.LoadIDs...)
	return pocket, nil
}

func newLoadState(host HostKind, load Manifest, now time.Time) State {
	status := StatusStopped
	healthStatus := HealthNotConfigured
	if load.Health != nil && (load.Health.URL != "" || load.Health.Command != "") {
		healthStatus = HealthUnknown
	}
	if target, ok := load.Hosts[host]; !ok || !target.Enabled {
		status = StatusUnsupported
	}
	return State{
		LoadID:        load.ID,
		ServiceID:     load.ServiceID,
		Host:          host,
		DesiredStatus: StatusStopped,
		Status:        status,
		Logs:          []string{},
		Health:        HealthState{Status: healthStatus},
		UpdatedAt:     now,
	}
}

func (s *Store) GetRuntimeManifest(loadID string) (Manifest, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	value, ok := s.manifests[loadID]
	return value, ok
}

func (s *Store) WorkerIDForLoad(loadID string) string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if manifest, ok := s.manifests[loadID]; ok && strings.TrimSpace(manifest.WorkerID) != "" {
		return manifest.WorkerID
	}
	return "worker:process/" + runtimeIdentifierSegment(loadID)
}

func (s *Store) GetRuntimeManifestByServiceID(serviceID string) (Manifest, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	var fallback Manifest
	for loadID, manifest := range s.manifests {
		if manifest.ServiceID != serviceID {
			continue
		}
		state := s.states[loadID]
		if state.DesiredStatus == StatusRunning || state.Status == StatusRunning || state.Status == StatusStarting {
			return manifest, true
		}
		if fallback.ID == "" || manifest.ID < fallback.ID {
			fallback = manifest
		}
	}
	return fallback, fallback.ID != ""
}

func (s *Store) ListRuntimeManifestsForHost(host HostKind) []Manifest {
	s.mu.RLock()
	defer s.mu.RUnlock()
	values := []Manifest{}
	for _, manifest := range s.manifests {
		if target, ok := manifest.Hosts[host]; ok && target.Enabled {
			values = append(values, manifest)
		}
	}
	sort.Slice(values, func(i, j int) bool { return values[i].ID < values[j].ID })
	return values
}

func (s *Store) LocalIdentity() (LocalNodeIdentityView, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	identity, err := s.ensureLocalIdentityMetadataLocked()
	if err != nil {
		return LocalNodeIdentityView{}, err
	}
	if err := s.persistLocked(); err != nil {
		return LocalNodeIdentityView{}, err
	}
	return localIdentityView(identity), nil
}

// ensureLocalIdentityMetadataLocked returns the stable, public portion of the
// local peer identity without requiring access to its private signing key.
// This keeps observe-mode inventory available when a platform credential
// store cannot be unlocked. New and legacy identities still need their key
// material once so they can be created or migrated into a protected store.
func (s *Store) ensureLocalIdentityMetadataLocked() (LocalNodeIdentity, error) {
	if s.localIdentity == nil || s.localIdentity.KeyReference == "" || s.localIdentity.KeyProvider == "" {
		return s.ensureLocalIdentityLocked()
	}
	return cloneLocalIdentity(*s.localIdentity), nil
}

func (s *Store) List() []State {
	s.mu.RLock()
	defer s.mu.RUnlock()

	states := make([]State, 0, len(s.states))
	for _, state := range s.states {
		states = append(states, cloneState(state))
	}
	return states
}

func (s *Store) Get(loadID string) (State, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	state, ok := s.states[loadID]
	return cloneState(state), ok
}

func (s *Store) SetStatus(loadID string, status LoadStatus, message string) State {
	s.mu.Lock()
	defer s.mu.Unlock()

	state := s.ensure(loadID)
	state.Status = status
	state.Message = message
	state.UpdatedAt = time.Now().UTC()
	s.states[loadID] = state
	_ = s.persistLocked()
	return cloneState(state)
}

// SetBuilderPackageID records the Builder selected for a Worker Load. The
// identity is part of runtime state so Computer inventory can explain which
// Builder currently hosts the Worker without exposing executable details.
func (s *Store) SetBuilderPackageID(loadID, builderPackageID string) State {
	s.mu.Lock()
	defer s.mu.Unlock()

	state := s.ensure(loadID)
	state.BuilderPackageID = strings.TrimSpace(builderPackageID)
	state.UpdatedAt = time.Now().UTC()
	s.states[loadID] = state
	_ = s.persistLocked()
	return cloneState(state)
}

// SetRemoteLoadObservation records a Load realized outside xalletd. Remote
// Loads are updated by their organizer rather than by a local process, OCI, or
// virtualizer adapter.
func (s *Store) SetRemoteLoadObservation(loadID string, status LoadStatus, message, nativeID, endpoint, health string) State {
	s.mu.Lock()
	defer s.mu.Unlock()
	state := s.ensure(loadID)
	state.Status = status
	state.Message = message
	if nativeID != "" {
		state.NativeID = nativeID
	}
	if endpoint != "" {
		state.Endpoint = endpoint
	}
	if health != "" {
		state.Health.Message = health
		state.Health.Status = HealthHealthy
	}
	state.UpdatedAt = time.Now().UTC()
	s.states[loadID] = state
	_ = s.persistLocked()
	return cloneState(state)
}

func (s *Store) SetDesiredStatus(loadID string, status LoadStatus) State {
	s.mu.Lock()
	defer s.mu.Unlock()

	state := s.ensure(loadID)
	state.DesiredStatus = status
	state.UpdatedAt = time.Now().UTC()
	s.states[loadID] = state
	_ = s.persistLocked()
	return cloneState(state)
}

func (s *Store) RecordHealth(loadID string, status HealthStatus, message string) State {
	s.mu.Lock()
	defer s.mu.Unlock()

	now := time.Now().UTC()
	state := s.ensure(loadID)
	state.Health.Status = status
	state.Health.Message = message
	state.Health.CheckedAt = &now
	switch status {
	case HealthHealthy:
		state.Health.ConsecutiveSuccesses++
		state.Health.ConsecutiveFailures = 0
	case HealthUnhealthy:
		state.Health.ConsecutiveFailures++
		state.Health.ConsecutiveSuccesses = 0
	default:
		state.Health.ConsecutiveFailures = 0
		state.Health.ConsecutiveSuccesses = 0
	}
	state.Reconcile.LastObservedAt = &now
	state.UpdatedAt = now
	s.states[loadID] = state
	_ = s.persistLocked()
	return cloneState(state)
}

func (s *Store) ScheduleRestart(loadID string, message string, next time.Time) State {
	s.mu.Lock()
	defer s.mu.Unlock()

	now := time.Now().UTC()
	state := s.ensure(loadID)
	state.Status = StatusFailed
	state.Message = message
	state.Reconcile.RestartAttempts++
	state.Reconcile.NextRestartAt = &next
	state.Reconcile.LastObservedAt = &now
	state.UpdatedAt = now
	s.states[loadID] = state
	_ = s.persistLocked()
	return cloneState(state)
}

func (s *Store) ResetRestart(loadID string) State {
	s.mu.Lock()
	defer s.mu.Unlock()

	state := s.ensure(loadID)
	state.Reconcile.RestartAttempts = 0
	state.Reconcile.NextRestartAt = nil
	state.UpdatedAt = time.Now().UTC()
	s.states[loadID] = state
	_ = s.persistLocked()
	return cloneState(state)
}

// Quarantine pauses automatic reconciliation after a Worker exhausts its
// configured retry policy. Desired state remains intact so the operator can
// see what Xallet still intends; an explicit Start or Stop clears the pause.
func (s *Store) Quarantine(loadID, reason string) State {
	s.mu.Lock()
	defer s.mu.Unlock()

	state := s.ensure(loadID)
	state.Status = StatusFailed
	state.Message = reason
	state.Reconcile.Quarantined = true
	state.Reconcile.QuarantineReason = reason
	state.Reconcile.NextRestartAt = nil
	state.UpdatedAt = time.Now().UTC()
	s.states[loadID] = state
	_ = s.persistLocked()
	return cloneState(state)
}

func (s *Store) ClearQuarantine(loadID string) State {
	s.mu.Lock()
	defer s.mu.Unlock()

	state := s.ensure(loadID)
	state.Reconcile.Quarantined = false
	state.Reconcile.QuarantineReason = ""
	state.UpdatedAt = time.Now().UTC()
	s.states[loadID] = state
	_ = s.persistLocked()
	return cloneState(state)
}

func (s *Store) SetProcessStarted(loadID string, pid int, identity string, command []string) State {
	s.mu.Lock()
	defer s.mu.Unlock()

	now := time.Now().UTC()
	state := s.ensure(loadID)
	state.Status = StatusRunning
	state.Message = "managed process running"
	state.Process = &ProcessState{
		PID:       pid,
		Identity:  identity,
		Command:   append([]string(nil), command...),
		StartedAt: now,
	}
	state.UpdatedAt = now
	s.states[loadID] = state
	_ = s.persistLocked()
	return cloneState(state)
}

func (s *Store) SetProcessExited(loadID string, status LoadStatus, message string, exitCode *int) State {
	s.mu.Lock()
	defer s.mu.Unlock()

	now := time.Now().UTC()
	state := s.ensure(loadID)
	state.Status = status
	state.Message = message
	if state.Process != nil {
		state.Process.ExitedAt = &now
		if exitCode != nil {
			value := *exitCode
			state.Process.ExitCode = &value
		}
	}
	state.UpdatedAt = now
	s.states[loadID] = state
	_ = s.persistLocked()
	return cloneState(state)
}

func (s *Store) AppendLog(loadID string, format string, args ...any) State {
	s.mu.Lock()
	defer s.mu.Unlock()

	state := s.ensure(loadID)
	state.Logs = append(state.Logs, fmt.Sprintf(format, args...))
	if len(state.Logs) > 500 {
		state.Logs = state.Logs[len(state.Logs)-500:]
	}
	state.UpdatedAt = time.Now().UTC()
	s.states[loadID] = state
	return cloneState(state)
}

func (s *Store) SetVirtualMachineStarted(
	loadID string,
	pid int,
	identity string,
	command []string,
	hypervisor VMHypervisor,
	image, disk string,
) State {
	return s.setVirtualMachineStarted(loadID, pid, identity, command, hypervisor, image, disk, "", "")
}

// SetVirtualMachineStartedForPackage persists the Package and machine
// identities required to recover a selected Organizer-owned guest. The
// ProcessState remains a diagnostic projection for older/fallback adapters;
// Package recovery never uses it as an authority.
func (s *Store) SetVirtualMachineStartedForPackage(
	loadID string,
	pid int,
	identity string,
	command []string,
	hypervisor VMHypervisor,
	image, disk, packageID, machineID string,
) State {
	return s.setVirtualMachineStarted(loadID, pid, identity, command, hypervisor, image, disk, packageID, machineID)
}

func (s *Store) setVirtualMachineStarted(
	loadID string,
	pid int,
	identity string,
	command []string,
	hypervisor VMHypervisor,
	image, disk, packageID, machineID string,
) State {
	s.mu.Lock()
	defer s.mu.Unlock()

	now := time.Now().UTC()
	state := s.ensure(loadID)
	state.Status = StatusRunning
	state.Message = "virtual machine running"
	state.VirtualMachine = &VirtualMachineState{
		PackageID: packageID,
		MachineID: machineID,
		Process: &ProcessState{
			PID:       pid,
			Identity:  identity,
			Command:   append([]string(nil), command...),
			StartedAt: now,
		},
		Hypervisor: hypervisor,
		Image:      image,
		Disk:       disk,
	}
	state.UpdatedAt = now
	s.states[loadID] = state
	_ = s.persistLocked()
	return cloneState(state)
}

func (s *Store) SetVirtualMachineExited(loadID string, status LoadStatus, message string, exitCode *int) State {
	s.mu.Lock()
	defer s.mu.Unlock()

	now := time.Now().UTC()
	state := s.ensure(loadID)
	state.Status = status
	state.Message = message
	if state.VirtualMachine != nil && state.VirtualMachine.Process != nil {
		state.VirtualMachine.Process.ExitedAt = &now
		if exitCode != nil {
			value := *exitCode
			state.VirtualMachine.Process.ExitCode = &value
		}
	}
	state.UpdatedAt = now
	s.states[loadID] = state
	_ = s.persistLocked()
	return cloneState(state)
}

func (s *Store) IngestEvent(input ChannelEventInput) ChannelEvent {
	s.mu.Lock()
	defer s.mu.Unlock()

	s.eventSeq++
	receivedAt := input.ReceivedAt
	if receivedAt.IsZero() {
		receivedAt = time.Now().UTC()
	}
	eventType := input.EventType
	if eventType == "" {
		eventType = "message"
	}
	id := input.ID
	if id == "" {
		id = fmt.Sprintf("evt_%d_%06d", receivedAt.UnixNano(), s.eventSeq)
	}

	event := ChannelEvent{
		ID:                id,
		AdapterID:         input.AdapterID,
		Provider:          input.Provider,
		ProviderAccountID: input.ProviderAccountID,
		ProviderEventID:   input.ProviderEventID,
		UpstreamKey:       input.UpstreamKey,
		Identity:          clonePayload(input.Identity),
		SourceNodeID:      input.SourceNodeID,
		AccountBindingID:  input.AccountBindingID,
		ChannelID:         input.ChannelID,
		ChannelName:       input.ChannelName,
		SenderID:          input.SenderID,
		SenderName:        input.SenderName,
		EventType:         eventType,
		Text:              input.Text,
		Payload:           clonePayload(input.Payload),
		OccurredAt:        input.OccurredAt,
		ReceivedAt:        receivedAt,
	}
	s.events = append([]ChannelEvent{event}, s.events...)
	if len(s.events) > 1000 {
		s.events = s.events[:1000]
	}
	return cloneEvent(event)
}

func (s *Store) ControlPlane() *ControlPlane { return s.controlPlane }

func (s *Store) ListEvents(limit int) []ChannelEvent {
	s.mu.RLock()
	defer s.mu.RUnlock()

	if limit <= 0 || limit > len(s.events) {
		limit = len(s.events)
	}
	events := make([]ChannelEvent, 0, limit)
	for _, event := range s.events[:limit] {
		events = append(events, cloneEvent(event))
	}
	return events
}

func (s *Store) GetEvent(id string) (ChannelEvent, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	for _, event := range s.events {
		if event.ID == id {
			return cloneEvent(event), true
		}
	}
	return ChannelEvent{}, false
}

func (s *Store) annotateEventIdentity(id, contentID, payloadCID string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for index := range s.events {
		if s.events[index].ID == id {
			s.events[index].ContentID = contentID
			s.events[index].PayloadCID = payloadCID
			return
		}
	}
}

func (s *Store) UpsertNode(input NodeRecordInput) (NodeRecord, error) {
	s.mu.Lock()
	node, err := s.upsertNodeLocked(input)
	if err != nil {
		s.mu.Unlock()
		return node, err
	}
	if err := s.persistLocked(); err != nil {
		s.mu.Unlock()
		return cloneNode(node), err
	}
	s.mu.Unlock()
	if s.controlPlane != nil {
		s.controlPlane.recordReplicationValue("NODE_UPDATED", node.NodeID, node.EntityID, node)
	}
	return cloneNode(node), nil
}

func (s *Store) upsertNodeLocked(input NodeRecordInput) (NodeRecord, error) {

	now := time.Now().UTC()
	nodeID := input.NodeID
	if nodeID == "" {
		s.nodeSeq++
		nodeID = fmt.Sprintf("node_%d_%06d", now.UnixNano(), s.nodeSeq)
	}

	trustLevel := input.TrustLevel
	if trustLevel == "" {
		trustLevel = NodeTrustUntrusted
	}

	lastSeen := input.LastSeen
	if lastSeen.IsZero() {
		lastSeen = now
	}

	registeredAt := now
	eventKind := ControlEventNodeRegistered
	if existing, ok := s.nodes[nodeID]; ok {
		registeredAt = existing.RegisteredAt
		eventKind = ControlEventNodeSeen
	}

	nodeKind, peerRole, parentNodeID := normalizeNodeTopology(input.NodeKind, input.PeerRole, input.ParentNodeID)
	node := NodeRecord{
		NodeID:         nodeID,
		EntityID:       input.EntityID,
		NodeKind:       nodeKind,
		PeerRole:       peerRole,
		ParentNodeID:   parentNodeID,
		Placement:      normalizeNodePlacement(input.Placement),
		Platform:       input.Platform,
		Capabilities:   append([]string(nil), input.Capabilities...),
		PublicKey:      input.PublicKey,
		RPCCertificate: input.RPCCertificate,
		TrustLevel:     trustLevel,
		LastSeen:       lastSeen,
		SyncCursor:     input.SyncCursor,
		RegisteredAt:   registeredAt,
		UpdatedAt:      now,
	}
	var controlEvent *ControlEvent
	if strings.TrimSpace(node.EntityID) != "" {
		planned, selected, err := packagekernel.PlanControlEvent(ControlEvent{
			EntityID: node.EntityID,
			NodeID:   node.NodeID,
			Kind:     eventKind,
			Payload: map[string]any{
				"nodeKind":     node.NodeKind,
				"peerRole":     node.PeerRole,
				"parentNodeId": node.ParentNodeID,
				"placement":    node.Placement,
				"platform":     node.Platform,
				"capabilities": append([]string(nil), node.Capabilities...),
				"trustLevel":   node.TrustLevel,
				"syncCursor":   node.SyncCursor,
			},
			OccurredAt: now,
		})
		if err != nil {
			return NodeRecord{}, err
		}
		if !selected {
			return NodeRecord{}, fmt.Errorf("kernel does not select %s control events", eventKind)
		}
		controlEvent = &planned
	}
	s.nodes[nodeID] = node
	if controlEvent != nil {
		s.appendControlEventLocked(*controlEvent)
	}
	return cloneNode(node), nil
}

func (s *Store) CreatePairingToken(input PairingTokenInput) (PairingToken, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	now := time.Now().UTC()
	allowedPeerRoles := append([]PeerRole(nil), input.AllowedPeerRoles...)
	if len(allowedPeerRoles) == 0 {
		allowedPeerRoles = []PeerRole{PeerRoleMain, PeerRoleSync, PeerRoleLink}
	}
	ttl := time.Duration(input.TTLSeconds) * time.Second
	if ttl <= 0 {
		ttl = 10 * time.Minute
	}
	if ttl > time.Hour {
		ttl = time.Hour
	}

	tokenValue, err := newPairingTokenValue()
	if err != nil {
		return PairingToken{}, err
	}
	token := PairingToken{
		Token:            tokenValue,
		EntityID:         input.EntityID,
		AllowedPeerRoles: allowedPeerRoles,
		Purpose:          strings.TrimSpace(input.Purpose),
		ParentNodeID:     strings.TrimSpace(input.ParentNodeID),
		GuestComputerID:  strings.TrimSpace(input.GuestComputerID),
		CreatedAt:        now,
		ExpiresAt:        now.Add(ttl),
	}
	if s.localIdentity != nil {
		token.GatewayNodeID = s.localIdentity.NodeID
	}
	s.pairingTokens[token.Token] = token
	if err := s.persistLocked(); err != nil {
		delete(s.pairingTokens, token.Token)
		return PairingToken{}, err
	}
	return clonePairingToken(token), nil
}

// pairingToken returns an active token only for internal claim processing.
// The public API never lists tokens, since their value is the enrollment
// secret itself.
func (s *Store) pairingToken(value string) (PairingToken, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	token, found := s.pairingTokens[value]
	if !found || !token.UsedAt.IsZero() || !token.ExpiresAt.After(time.Now().UTC()) {
		return PairingToken{}, false
	}
	return clonePairingToken(token), true
}

// hasActivePairingTokenPurpose reports whether a narrowly scoped bootstrap
// ceremony is currently pending. It is used only at the TLS admission edge:
// an otherwise unknown guest certificate may reach the Node-control claim
// handler while a one-time guest enrollment token is live, but it gains no
// authority until that handler verifies and consumes the exact token.
func (s *Store) hasActivePairingTokenPurpose(purpose string) bool {
	purpose = strings.TrimSpace(purpose)
	if purpose == "" {
		return false
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	now := time.Now().UTC()
	for _, token := range s.pairingTokens {
		if token.Purpose == purpose && token.UsedAt.IsZero() && token.ExpiresAt.After(now) {
			return true
		}
	}
	return false
}

func (s *Store) ClaimPairingToken(input PairingClaimInput) (NodeRecord, error) {
	s.mu.Lock()
	node, err := func() (NodeRecord, error) {
		token, ok := s.pairingTokens[input.Token]
		if !ok {
			return NodeRecord{}, ErrPairingTokenNotFound
		}
		if !token.UsedAt.IsZero() {
			return NodeRecord{}, ErrPairingTokenUsed
		}
		if time.Now().UTC().After(token.ExpiresAt) {
			return NodeRecord{}, ErrPairingTokenExpired
		}
		if input.Node.EntityID != token.EntityID {
			return NodeRecord{}, ErrPairingEntityMismatch
		}
		if input.Node.PeerRole == "" {
			return NodeRecord{}, ErrPairingRoleNotAllowed
		}
		if !peerRoleAllowed(input.Node.PeerRole, token.AllowedPeerRoles) {
			return NodeRecord{}, ErrPairingRoleNotAllowed
		}
		if err := verifyPairingClaimSignature(input); err != nil {
			return NodeRecord{}, err
		}
		if token.Purpose == guestEnrollmentPurpose {
			input.Node.NodeKind = NodeKindGuest
			input.Node.PeerRole = PeerRoleSync
			input.Node.ParentNodeID = token.ParentNodeID
		} else if input.Node.PeerRole == "" || input.Node.PeerRole == PeerRoleLink {
			input.Node.PeerRole = PeerRoleLink
			if input.Node.ParentNodeID == "" {
				input.Node.ParentNodeID = token.GatewayNodeID
			}
		}
		if err := validateRuntimeNodeRPCCertificate(input.Node); err != nil {
			return NodeRecord{}, fmt.Errorf("%w: %v", ErrPairingCertificateInvalid, err)
		}

		input.Node.TrustLevel = NodeTrustPaired
		node, err := s.upsertNodeLocked(input.Node)
		if err != nil {
			return node, err
		}

		now := time.Now().UTC()
		token.UsedAt = now
		token.PairedNodeID = node.NodeID
		s.pairingTokens[token.Token] = token

		if err := s.persistLocked(); err != nil {
			return cloneNode(node), err
		}
		return cloneNode(node), nil
	}()
	s.mu.Unlock()
	if err == nil && s.controlPlane != nil {
		s.controlPlane.recordReplicationValue("NODE_UPDATED", node.NodeID, node.EntityID, node)
	}
	return node, err
}

func (s *Store) GetNode(nodeID string) (NodeRecord, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	node, ok := s.nodes[nodeID]
	return cloneNode(node), ok
}

func (s *Store) ListNodes() []NodeRecord {
	s.mu.RLock()
	defer s.mu.RUnlock()

	nodes := make([]NodeRecord, 0, len(s.nodes))
	for _, node := range s.nodes {
		nodes = append(nodes, cloneNode(node))
	}
	return nodes
}

// ListNodeTopologies turns the durable peer registry into the physical Node
// graph exposed to clients. Main and Sync peers establish Nodes; Link peers
// join the Node referenced by parentNodeId.
func (s *Store) ListNodeTopologies() []NodeTopology {
	return nodeTopologies(s.ListNodes())
}

func (s *Store) GetNodeTopology(id string) (NodeTopology, bool) {
	for _, topology := range s.ListNodeTopologies() {
		if topology.NodeID == id {
			return topology, true
		}
		for _, peer := range topology.Peers {
			if peer.PeerID == id {
				return topology, true
			}
		}
	}
	return NodeTopology{}, false
}

func nodeTopologies(records []NodeRecord) []NodeTopology {
	type group struct {
		nodeID  string
		primary *NodeRecord
		peers   []NodeRecord
	}
	groups := map[string]*group{}
	for _, record := range records {
		nodeID := record.NodeID
		if record.PeerRole == PeerRoleLink && record.ParentNodeID != "" {
			nodeID = record.ParentNodeID
		}
		current := groups[nodeID]
		if current == nil {
			current = &group{nodeID: nodeID}
			groups[nodeID] = current
		}
		copy := cloneNode(record)
		current.peers = append(current.peers, copy)
		if record.NodeID == nodeID && record.PeerRole != PeerRoleLink {
			current.primary = &copy
		}
	}

	result := make([]NodeTopology, 0, len(groups))
	for _, current := range groups {
		if len(current.peers) == 0 {
			continue
		}
		primary := current.peers[0]
		if current.primary != nil {
			primary = *current.primary
		}
		topology := NodeTopology{
			NodeID:       current.nodeID,
			EntityID:     primary.EntityID,
			NodeKind:     primary.NodeKind,
			Placement:    primary.Placement,
			Platform:     primary.Platform,
			TrustLevel:   primary.TrustLevel,
			LastSeen:     primary.LastSeen,
			RegisteredAt: primary.RegisteredAt,
			UpdatedAt:    primary.UpdatedAt,
			Peers:        make([]NodePeer, 0, len(current.peers)),
		}
		for _, peer := range current.peers {
			if peer.LastSeen.After(topology.LastSeen) {
				topology.LastSeen = peer.LastSeen
			}
			if topology.RegisteredAt.IsZero() || (!peer.RegisteredAt.IsZero() && peer.RegisteredAt.Before(topology.RegisteredAt)) {
				topology.RegisteredAt = peer.RegisteredAt
			}
			if peer.UpdatedAt.After(topology.UpdatedAt) {
				topology.UpdatedAt = peer.UpdatedAt
			}
			topology.Peers = append(topology.Peers, NodePeer{
				PeerID:       peer.NodeID,
				PeerRole:     peer.PeerRole,
				Platform:     peer.Platform,
				Capabilities: append([]string(nil), peer.Capabilities...),
				PublicKey:    peer.PublicKey,
				TrustLevel:   peer.TrustLevel,
				LastSeen:     peer.LastSeen,
				SyncCursor:   peer.SyncCursor,
				RegisteredAt: peer.RegisteredAt,
				UpdatedAt:    peer.UpdatedAt,
			})
		}
		sort.Slice(topology.Peers, func(i, j int) bool {
			roleOrder := map[PeerRole]int{PeerRoleMain: 0, PeerRoleSync: 0, PeerRoleLink: 1}
			left, right := roleOrder[topology.Peers[i].PeerRole], roleOrder[topology.Peers[j].PeerRole]
			if left == right {
				return topology.Peers[i].PeerID < topology.Peers[j].PeerID
			}
			return left < right
		})
		result = append(result, topology)
	}
	sort.Slice(result, func(i, j int) bool { return result[i].NodeID < result[j].NodeID })
	return result
}

func (s *Store) ListControlEvents(afterID string, limit int) []ControlEvent {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.listControlEventsLocked(afterID, limit)
}

func (s *Store) listControlEventsLocked(afterID string, limit int) []ControlEvent {

	start := 0
	if afterID != "" {
		for index, event := range s.control {
			if event.ID == afterID {
				start = index + 1
				break
			}
		}
	}

	if start >= len(s.control) {
		return []ControlEvent{}
	}

	end := len(s.control)
	if limit > 0 && start+limit < end {
		end = start + limit
	}

	events := make([]ControlEvent, 0, end-start)
	for _, event := range s.control[start:end] {
		events = append(events, cloneControlEvent(event))
	}
	return events
}

// WaitForControlEvents provides a bounded cursor subscription for Interfaces
// and Link peers. It wakes only when a new durable control event is appended;
// callers still receive the same cursor-ordered batch as ListControlEvents.
func (s *Store) WaitForControlEvents(ctx context.Context, afterID string, limit int) ([]ControlEvent, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	for {
		s.mu.RLock()
		events := s.listControlEventsLocked(afterID, limit)
		wake := s.controlWake
		if wake == nil {
			wake = make(chan struct{})
		}
		s.mu.RUnlock()
		if len(events) > 0 {
			return events, nil
		}
		select {
		case <-ctx.Done():
			return []ControlEvent{}, ctx.Err()
		case <-wake:
		}
	}
}

func (s *Store) IngestControlEvents(input SyncEventBatchInput) (SyncEventBatchResult, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	source, ok := s.nodes[input.SourceNodeID]
	if !ok {
		return SyncEventBatchResult{}, ErrNodeNotFound
	}
	known := make([]string, 0, len(s.control))
	for _, event := range s.control {
		if event.SourceNodeID == input.SourceNodeID && event.SourceEventID != "" {
			known = append(known, event.SourceEventID)
		}
	}
	plan, err := packagekernel.PlanControlEventIngestion(packagekernel.ControlEventIngestionRequest{
		Source: source, Batch: input, KnownSourceEventIDs: known, Now: time.Now().UTC(),
	})
	if errors.Is(err, packagekernel.ErrNodeTrustInsufficient) {
		return SyncEventBatchResult{}, ErrNodeNotTrusted
	}
	if err != nil {
		return SyncEventBatchResult{}, err
	}
	result := SyncEventBatchResult{
		Ingested:   []ControlEvent{},
		Duplicates: append([]string(nil), plan.Duplicates...),
	}
	for _, event := range plan.Events {
		result.Ingested = append(result.Ingested, s.appendControlEventLocked(event))
	}
	s.nodes[plan.Source.NodeID] = plan.Source

	if len(result.Ingested) > 0 {
		result.NextCursor = result.Ingested[len(result.Ingested)-1].ID
	} else if len(s.control) > 0 {
		result.NextCursor = s.control[len(s.control)-1].ID
	}

	if err := s.persistLocked(); err != nil {
		return result, err
	}
	return result, nil
}

func (s *Store) appendControlEventLocked(event ControlEvent) ControlEvent {
	s.syncSeq++
	if event.OccurredAt.IsZero() {
		event.OccurredAt = time.Now().UTC()
	}
	if event.ID == "" {
		event.ID = fmt.Sprintf("ctl_%012d", s.syncSeq)
	}
	event.Payload = clonePayload(event.Payload)
	s.control = append(s.control, event)
	if len(s.control) > 5000 {
		s.control = s.control[len(s.control)-5000:]
	}
	if s.controlWake == nil {
		s.controlWake = make(chan struct{})
	}
	close(s.controlWake)
	s.controlWake = make(chan struct{})
	return cloneControlEvent(event)
}

func newPairingTokenValue() (string, error) {
	var raw [16]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return "", fmt.Errorf("generate pairing token: %w", err)
	}
	encoded := base32.StdEncoding.WithPadding(base32.NoPadding).EncodeToString(raw[:])
	return strings.ToLower(encoded), nil
}

func (s *Store) ensureLocalIdentityLocked() (LocalNodeIdentity, error) {
	if s.localIdentity != nil {
		if s.localIdentity.PrivateKey == "" {
			if s.nodeKeyStore == nil || s.localIdentity.KeyReference == "" {
				return LocalNodeIdentity{}, errors.New("local node signing key is unavailable")
			}
			privateKey, err := s.nodeKeyStore.Load(s.localIdentity.KeyReference)
			if err != nil {
				return LocalNodeIdentity{}, fmt.Errorf("load local node signing key: %w", err)
			}
			s.localIdentity.PrivateKey = base64.RawStdEncoding.EncodeToString(privateKey)
			if s.localIdentity.KeyProvider != s.nodeKeyStore.Provider() {
				if err := s.nodeKeyStore.Save(s.localIdentity.KeyReference, privateKey); err != nil {
					return LocalNodeIdentity{}, fmt.Errorf("migrate local node signing key provider: %w", err)
				}
				s.localIdentity.KeyProvider = s.nodeKeyStore.Provider()
			}
		}
		if s.localIdentity.KeyReference == "" || s.localIdentity.KeyProvider == "" {
			if err := s.migrateLegacyLocalIdentityLocked(); err != nil {
				return LocalNodeIdentity{}, err
			}
		}
		if err := ensureLocalNodeRPCCertificate(s.localIdentity, time.Now().UTC()); err != nil {
			return LocalNodeIdentity{}, fmt.Errorf("ensure local Node RPC certificate: %w", err)
		}
		return cloneLocalIdentity(*s.localIdentity), nil
	}
	now := time.Now().UTC()
	publicKey, privateKey, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return LocalNodeIdentity{}, fmt.Errorf("generate local node identity: %w", err)
	}
	if s.nodeKeyStore == nil {
		return LocalNodeIdentity{}, errors.New("local node key store is unavailable")
	}
	nodeID := fmt.Sprintf("local_%d", now.UnixNano())
	keyReference := "node-" + nodeID
	if err := s.nodeKeyStore.Save(keyReference, privateKey); err != nil {
		return LocalNodeIdentity{}, fmt.Errorf("store local node signing key: %w", err)
	}
	identity := LocalNodeIdentity{
		NodeID:       nodeID,
		PublicKey:    base64.RawStdEncoding.EncodeToString(publicKey),
		KeyProvider:  s.nodeKeyStore.Provider(),
		KeyReference: keyReference,
		PrivateKey:   base64.RawStdEncoding.EncodeToString(privateKey),
		CreatedAt:    now,
	}
	if err := ensureLocalNodeRPCCertificate(&identity, now); err != nil {
		return LocalNodeIdentity{}, fmt.Errorf("create local Node RPC certificate: %w", err)
	}
	s.localIdentity = &identity
	return cloneLocalIdentity(identity), nil
}

func (s *Store) migrateLegacyLocalIdentityLocked() error {
	if s.localIdentity == nil || s.localIdentity.PrivateKey == "" {
		return errors.New("local node signing key is unavailable")
	}
	if s.nodeKeyStore == nil {
		return errors.New("local node key store is unavailable")
	}
	privateKey, err := base64.RawStdEncoding.DecodeString(s.localIdentity.PrivateKey)
	if err != nil || len(privateKey) != ed25519.PrivateKeySize {
		return errors.New("legacy local node signing key is invalid")
	}
	publicKey := ed25519.PrivateKey(privateKey).Public().(ed25519.PublicKey)
	if s.localIdentity.PublicKey != "" && s.localIdentity.PublicKey != base64.RawStdEncoding.EncodeToString(publicKey) {
		return errors.New("legacy local node signing key does not match its public key")
	}
	if s.localIdentity.NodeID == "" {
		return errors.New("legacy local node identity is missing its node ID")
	}
	reference := s.localIdentity.KeyReference
	if reference == "" {
		reference = "node-" + s.localIdentity.NodeID
	}
	if err := s.nodeKeyStore.Save(reference, ed25519.PrivateKey(privateKey)); err != nil {
		return fmt.Errorf("migrate local node signing key: %w", err)
	}
	s.localIdentity.KeyProvider = s.nodeKeyStore.Provider()
	s.localIdentity.KeyReference = reference
	return nil
}

func localIdentityView(identity LocalNodeIdentity) LocalNodeIdentityView {
	return LocalNodeIdentityView{
		NodeID:         identity.NodeID,
		PublicKey:      identity.PublicKey,
		RPCCertificate: identity.RPCCertificate,
		CreatedAt:      identity.CreatedAt,
	}
}

func verifyPairingClaimSignature(input PairingClaimInput) error {
	if input.Node.PublicKey == "" {
		return fmt.Errorf("%w: publicKey is required", ErrPairingSignatureInvalid)
	}
	if input.Signature == "" {
		return fmt.Errorf("%w: signature is required", ErrPairingSignatureInvalid)
	}
	publicKey, err := base64.RawStdEncoding.DecodeString(input.Node.PublicKey)
	if err != nil || len(publicKey) != ed25519.PublicKeySize {
		return fmt.Errorf("%w: publicKey must be base64url Ed25519 public key", ErrPairingSignatureInvalid)
	}
	signature, err := base64.RawStdEncoding.DecodeString(input.Signature)
	if err != nil || len(signature) != ed25519.SignatureSize {
		return fmt.Errorf("%w: signature must be base64url Ed25519 signature", ErrPairingSignatureInvalid)
	}
	if !ed25519.Verify(ed25519.PublicKey(publicKey), []byte(pairingClaimSigningPayload(input.Token, input.Node)), signature) {
		return ErrPairingSignatureInvalid
	}
	return nil
}

func pairingClaimSigningPayload(token string, node NodeRecordInput) string {
	return strings.Join([]string{
		"xallet-pairing-v2",
		token,
		node.NodeID,
		node.EntityID,
		string(node.NodeKind),
		string(node.PeerRole),
		node.ParentNodeID,
		string(node.Placement),
		node.Platform,
		node.PublicKey,
		node.RPCCertificate,
	}, "\n")
}

func peerRoleAllowed(role PeerRole, allowed []PeerRole) bool {
	for _, allowedRole := range allowed {
		if role == allowedRole {
			return true
		}
	}
	return false
}

func (s *Store) ensure(loadID string) State {
	state, ok := s.states[loadID]
	if !ok {
		serviceID := ""
		if load, found := s.catalog.Get(loadID); found {
			serviceID = load.ServiceID
		}
		state = State{
			LoadID:        loadID,
			ServiceID:     serviceID,
			Host:          s.host,
			DesiredStatus: StatusStopped,
			Status:        StatusStopped,
			Logs:          []string{},
			Health:        HealthState{Status: HealthNotConfigured},
			UpdatedAt:     time.Now().UTC(),
		}
	}
	return state
}

func cloneState(state State) State {
	state.Logs = append([]string(nil), state.Logs...)
	if state.Process != nil {
		process := *state.Process
		process.Command = append([]string(nil), state.Process.Command...)
		if state.Process.ExitedAt != nil {
			value := *state.Process.ExitedAt
			process.ExitedAt = &value
		}
		if state.Process.ExitCode != nil {
			value := *state.Process.ExitCode
			process.ExitCode = &value
		}
		state.Process = &process
	}
	if state.VirtualMachine != nil {
		virtualMachine := *state.VirtualMachine
		if virtualMachine.Process != nil {
			process := *virtualMachine.Process
			process.Command = append([]string(nil), virtualMachine.Process.Command...)
			if virtualMachine.Process.ExitedAt != nil {
				value := *virtualMachine.Process.ExitedAt
				process.ExitedAt = &value
			}
			if virtualMachine.Process.ExitCode != nil {
				value := *virtualMachine.Process.ExitCode
				process.ExitCode = &value
			}
			virtualMachine.Process = &process
		}
		state.VirtualMachine = &virtualMachine
	}
	if state.Health.CheckedAt != nil {
		value := *state.Health.CheckedAt
		state.Health.CheckedAt = &value
	}
	if state.Reconcile.NextRestartAt != nil {
		value := *state.Reconcile.NextRestartAt
		state.Reconcile.NextRestartAt = &value
	}
	if state.Reconcile.LastObservedAt != nil {
		value := *state.Reconcile.LastObservedAt
		state.Reconcile.LastObservedAt = &value
	}
	return state
}

func cloneEvent(event ChannelEvent) ChannelEvent {
	event.Payload = clonePayload(event.Payload)
	event.Identity = clonePayload(event.Identity)
	return event
}

func cloneNode(node NodeRecord) NodeRecord {
	node.Capabilities = append([]string(nil), node.Capabilities...)
	return node
}

func cloneControlEvent(event ControlEvent) ControlEvent {
	event.Payload = clonePayload(event.Payload)
	return event
}

func clonePairingToken(token PairingToken) PairingToken {
	token.AllowedPeerRoles = append([]PeerRole(nil), token.AllowedPeerRoles...)
	return token
}

func cloneLocalIdentity(identity LocalNodeIdentity) LocalNodeIdentity {
	return identity
}

func clonePayload(payload map[string]any) map[string]any {
	if payload == nil {
		return nil
	}
	next := make(map[string]any, len(payload))
	for key, value := range payload {
		next[key] = value
	}
	return next
}
