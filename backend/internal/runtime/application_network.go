package runtime

import (
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"
)

type PocketNetworkStatus string

const (
	PocketNetworkPlanned  PocketNetworkStatus = "planned"
	PocketNetworkReady    PocketNetworkStatus = "ready"
	PocketNetworkAttached PocketNetworkStatus = "attached"
	PocketNetworkReleased PocketNetworkStatus = "released"
	PocketNetworkFailed   PocketNetworkStatus = "failed"
)

// PocketNetworkRecord is Xallet-owned network state. The XNI provider owns
// native network mechanics; Xallet owns this stable identity, policy, engine
// placement, and attachment history.
type PocketNetworkRecord struct {
	ID            string                    `json:"id"`
	ApplicationID string                    `json:"applicationId"`
	ManifestID    string                    `json:"manifestId"`
	Driver        string                    `json:"driver"`
	Scope         string                    `json:"scope"`
	Internal      bool                      `json:"internal,omitempty"`
	Status        PocketNetworkStatus       `json:"status"`
	EngineIDs     []EngineID                `json:"engineIds,omitempty"`
	NativeNames   map[string]string         `json:"nativeNames,omitempty"`
	Attachments   []PocketNetworkAttachment `json:"attachments"`
	LastError     string                    `json:"lastError,omitempty"`
	CreatedAt     time.Time                 `json:"createdAt"`
	UpdatedAt     time.Time                 `json:"updatedAt"`
}

type PocketNetworkAttachment struct {
	PocketID   string    `json:"pocketId"`
	InstanceID string    `json:"instanceId"`
	ServiceID  string    `json:"serviceId"`
	EngineID   EngineID  `json:"engineId"`
	Network    string    `json:"network"`
	Aliases    []string  `json:"aliases,omitempty"`
	AttachedAt time.Time `json:"attachedAt"`
}

func normalizePocketNetworkSpec(spec NetworkSpec) NetworkSpec {
	if strings.TrimSpace(spec.Driver) == "" {
		spec.Driver = "xallet"
	}
	if strings.TrimSpace(spec.Scope) == "" {
		spec.Scope = "engine"
	}
	return spec
}

func reconcilePocketNetworkRecords(
	applicationID string,
	existing []PocketNetworkRecord,
	spec PocketSpec,
	plan PocketPlan,
	now time.Time,
) []PocketNetworkRecord {
	previous := make(map[string]PocketNetworkRecord, len(existing))
	for _, record := range existing {
		previous[record.ManifestID] = record
	}
	names := make([]string, 0, len(spec.Networks))
	for name := range spec.Networks {
		names = append(names, name)
	}
	sort.Strings(names)
	records := make([]PocketNetworkRecord, 0, len(names))
	for _, name := range names {
		network := normalizePocketNetworkSpec(spec.Networks[name])
		record, ok := previous[name]
		if !ok {
			record = PocketNetworkRecord{
				ID: uuid.NewString(), ApplicationID: applicationID, ManifestID: name,
				Status: PocketNetworkPlanned, Attachments: []PocketNetworkAttachment{},
				CreatedAt: now,
			}
		}
		record.ApplicationID = applicationID
		record.ManifestID = name
		record.Driver = network.Driver
		record.Scope = network.Scope
		record.Internal = network.Internal
		record.EngineIDs = plannedNetworkEngineIDs(spec, plan, name)
		if record.Attachments == nil {
			record.Attachments = []PocketNetworkAttachment{}
		}
		if record.NativeNames == nil {
			record.NativeNames = map[string]string{}
		}
		record.UpdatedAt = now
		records = append(records, record)
	}
	return records
}

func plannedNetworkEngineIDs(spec PocketSpec, plan PocketPlan, manifestID string) []EngineID {
	plannedByItem := make(map[string]PlannedItem, len(plan.Items))
	for _, item := range plan.Items {
		plannedByItem[item.ItemID] = item
	}
	seen := map[EngineID]bool{}
	for serviceID, item := range spec.Items {
		if !applicationContainsString(item.Networks, manifestID) {
			continue
		}
		planned, ok := plannedByItem[serviceID]
		if ok {
			seen[planned.EngineID] = true
		}
	}
	ids := make([]EngineID, 0, len(seen))
	for id := range seen {
		ids = append(ids, id)
	}
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
	return ids
}

func (s *Store) SetPocketNetworks(id string, networks []PocketNetworkRecord) (PocketRuntimeRecord, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	record, ok := s.pocketRuntimes[id]
	if !ok {
		return PocketRuntimeRecord{}, ErrPocketNotFound
	}
	record.Networks = append([]PocketNetworkRecord(nil), networks...)
	s.pocketRuntimes[id] = clonePocketRuntimeRecord(record)
	if err := s.persistLocked(); err != nil {
		return PocketRuntimeRecord{}, err
	}
	return clonePocketRuntimeRecord(record), nil
}

func (c *PocketController) attachApplicationNetworks(
	applicationID string,
	serviceID string,
	instance Load,
	networks []string,
	aliases []string,
) error {
	if len(networks) == 0 {
		return nil
	}
	record, err := c.store.GetPocketRuntime(applicationID)
	if err != nil {
		return err
	}
	changed := false
	for _, manifestID := range networks {
		for index := range record.Networks {
			network := &record.Networks[index]
			if network.ManifestID != manifestID {
				continue
			}
			attachments := network.Attachments[:0]
			for _, attachment := range network.Attachments {
				if attachment.InstanceID != instance.ID {
					attachments = append(attachments, attachment)
				}
			}
			network.Attachments = append(attachments, PocketNetworkAttachment{
				PocketID: instance.PocketID, InstanceID: instance.ID, ServiceID: serviceID, EngineID: instance.EngineID,
				Network: managedNetworkName(applicationID, manifestID),
				Aliases: append([]string(nil), aliases...), AttachedAt: time.Now().UTC(),
			})
			network.Status = PocketNetworkAttached
			network.LastError = ""
			network.UpdatedAt = time.Now().UTC()
			changed = true
		}
	}
	if !changed {
		return nil
	}
	_, err = c.store.SetPocketNetworks(applicationID, record.Networks)
	return err
}

func (c *PocketController) detachApplicationNetworks(applicationID string, loads []Load) error {
	if len(loads) == 0 {
		return nil
	}
	instanceIDs := make(map[string]bool, len(loads))
	for _, load := range loads {
		instanceIDs[load.ID] = true
	}
	record, err := c.store.GetPocketRuntime(applicationID)
	if err != nil {
		return err
	}
	changed := false
	for index := range record.Networks {
		network := &record.Networks[index]
		kept := network.Attachments[:0]
		for _, attachment := range network.Attachments {
			if instanceIDs[attachment.InstanceID] {
				changed = true
				continue
			}
			kept = append(kept, attachment)
		}
		network.Attachments = kept
		if len(kept) == 0 && network.Status == PocketNetworkAttached {
			network.Status = PocketNetworkReady
		}
		network.UpdatedAt = time.Now().UTC()
	}
	if !changed {
		return nil
	}
	_, err = c.store.SetPocketNetworks(applicationID, record.Networks)
	return err
}
