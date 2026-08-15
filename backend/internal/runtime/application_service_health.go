package runtime

import (
	"context"
	"sort"
	"time"
)

// PocketItemHealthView is a structured per-Item health summary derived from the
// observed Loads in a Pocket. It collapses the Loads of an Item into a single
// readiness signal.
type PocketItemHealthView struct {
	PocketID   string           `json:"pocketId"`
	ItemID     string           `json:"itemId"`
	Status     PocketItemHealth `json:"status"`
	Desired    int              `json:"desired"`
	Running    int              `json:"running"`
	Ready      int              `json:"ready"`
	Failed     int              `json:"failed"`
	Stopped    int              `json:"stopped"`
	Order      int              `json:"order"`
	DependsOn  []DependencyView `json:"dependsOn,omitempty"`
	Message    string           `json:"message,omitempty"`
	Loads      []LoadView       `json:"loads"`
	ObservedAt time.Time        `json:"observedAt,omitempty"`
}

// DependencyView describes an Item dependency and the readiness condition
// that must be satisfied before the dependent Item is created or updated.
type DependencyView struct {
	ItemID    string `json:"itemId"`
	Condition string `json:"condition,omitempty"`
}

type PocketItemHealth string

const (
	PocketItemHealthUnknown  PocketItemHealth = "unknown"
	PocketItemHealthStarting PocketItemHealth = "starting"
	PocketItemHealthDegraded PocketItemHealth = "degraded"
	PocketItemHealthHealthy  PocketItemHealth = "healthy"
	PocketItemHealthFailed   PocketItemHealth = "failed"
)

type LoadView struct {
	ID         string     `json:"id"`
	Replica    int        `json:"replica"`
	EngineID   EngineID   `json:"engineId"`
	Status     LoadStatus `json:"status"`
	Health     string     `json:"health,omitempty"`
	Healthy    bool       `json:"healthy"`
	LastError  string     `json:"lastError,omitempty"`
	ObservedAt time.Time  `json:"observedAt,omitempty"`
}

// ItemHealth observes a Pocket, then returns one health view per planned Item,
// aggregating the status of that Item's Loads.
func (c *PocketController) ItemHealth(ctx context.Context, id string) ([]PocketItemHealthView, error) {
	record, err := c.Observe(ctx, id)
	if err != nil {
		return nil, err
	}
	views := buildItemHealthViews(record)
	if len(views) == 0 {
		views = buildPlannedItemViews(record)
	}
	return views, nil
}

// ItemHealthForPocket reports Item health for the canonical Pocket resource.
// Application-level composition records use a separate observation path; this
// adapter keeps the public Pocket API independent of that legacy record shape.
func (c *PocketController) ItemHealthForPocket(_ context.Context, pocketID string) ([]PocketItemHealthView, error) {
	view, ok := c.store.GetPocketView(pocketID)
	if !ok {
		return nil, ErrPocketNotFound
	}
	items := make(map[string]PocketItem, len(view.Items))
	for _, item := range view.Items {
		items[item.ID] = item
	}
	loads := append([]Load(nil), view.Loads...)
	for index := range loads {
		if loads[index].Status == "" {
			loads[index].Status = loads[index].Observation.Status
		}
		if loads[index].ServiceID == "" {
			loads[index].ServiceID = loads[index].ItemID
		}
	}
	record := PocketRuntimeRecord{
		ID:      pocketID,
		Status:  PocketStatus(view.Status),
		Desired: PocketStatus(view.DesiredStatus),
		Spec:    PocketSpec{Items: items},
		Loads:   loads,
	}
	views := buildItemHealthViews(record)
	if len(views) == 0 {
		views = buildPlannedItemViews(record)
	}
	return views, nil
}

func buildItemHealthViews(record PocketRuntimeRecord) []PocketItemHealthView {
	grouped := make(map[string][]Load)
	order := []string{}
	for _, instance := range record.Loads {
		if _, ok := grouped[instance.ServiceID]; !ok {
			order = append(order, instance.ServiceID)
		}
		grouped[instance.ServiceID] = append(grouped[instance.ServiceID], instance)
	}
	sort.Strings(order)
	orderIndex := itemOrderIndex(record)
	views := make([]PocketItemHealthView, 0, len(order))
	for _, serviceID := range order {
		loads := grouped[serviceID]
		view := PocketItemHealthView{
			PocketID:  record.ID,
			ItemID:    serviceID,
			Desired:   desiredReplicas(record, serviceID),
			Loads:     make([]LoadView, 0, len(loads)),
			Order:     orderIndex[serviceID],
			DependsOn: dependencyViews(record.Spec, serviceID),
		}
		healthy, running, failed, stopped := 0, 0, 0, 0
		message := ""
		for _, instance := range loads {
			view.Loads = append(view.Loads, LoadView{
				ID:         instance.ID,
				Replica:    instance.Replica,
				EngineID:   instance.EngineID,
				Status:     instance.Status,
				Health:     instance.Health,
				Healthy:    instance.Healthy,
				LastError:  instance.LastError,
				ObservedAt: instance.ObservedAt,
			})
			switch instance.Status {
			case LoadRunning:
				running++
				if instance.Healthy {
					healthy++
				} else {
					failed++
					if message == "" {
						message = instance.LastError
					}
				}
			case LoadFailed:
				failed++
				if message == "" {
					message = instance.LastError
				}
			case LoadStopped:
				stopped++
			default:
			}
			if instance.ObservedAt.After(view.ObservedAt) {
				view.ObservedAt = instance.ObservedAt
			}
		}
		view.Running = running
		view.Ready = healthy
		view.Failed = failed
		view.Stopped = stopped
		view.Status = summarizeItemHealth(view, record)
		view.Message = message
		views = append(views, view)
	}
	return views
}

func desiredReplicas(record PocketRuntimeRecord, serviceID string) int {
	for _, planned := range record.Plan.Items {
		if planned.ItemID == serviceID {
			return planned.Replicas
		}
	}
	if service, ok := record.Spec.Items[serviceID]; ok && service.Replicas > 0 {
		return service.Replicas
	}
	return 1
}

func summarizeItemHealth(view PocketItemHealthView, record PocketRuntimeRecord) PocketItemHealth {
	if view.Running == 0 && view.Ready == 0 && view.Failed == 0 {
		return PocketItemHealthUnknown
	}
	switch record.Status {
	case PocketStarting:
		return PocketItemHealthStarting
	case PocketFailed:
		return PocketItemHealthFailed
	}
	if view.Ready > 0 && view.Failed == 0 && view.Running == view.Desired {
		return PocketItemHealthHealthy
	}
	if view.Ready > 0 && view.Failed == 0 {
		return PocketItemHealthDegraded
	}
	if view.Failed > 0 && view.Ready == 0 {
		return PocketItemHealthFailed
	}
	return PocketItemHealthDegraded
}

func buildPlannedItemViews(record PocketRuntimeRecord) []PocketItemHealthView {
	serviceIDs := sortedItemIDs(record.Spec.Items)
	orderIndex := itemOrderIndex(record)
	views := make([]PocketItemHealthView, 0, len(serviceIDs))
	for _, serviceID := range serviceIDs {
		views = append(views, PocketItemHealthView{
			PocketID:  record.ID,
			ItemID:    serviceID,
			Status:    PocketItemHealthUnknown,
			Desired:   desiredReplicas(record, serviceID),
			Loads:     []LoadView{},
			Order:     orderIndex[serviceID],
			DependsOn: dependencyViews(record.Spec, serviceID),
		})
	}
	return views
}

// itemOrderIndex maps Item IDs to their topological startup position
// (0 = started first). Items with no dependencies sort by stable name.
func itemOrderIndex(record PocketRuntimeRecord) map[string]int {
	index := make(map[string]int, len(record.Plan.Items))
	for position, planned := range record.Plan.Items {
		index[planned.ItemID] = position
	}
	if len(index) == 0 {
		for position, serviceID := range sortedItemIDs(record.Spec.Items) {
			index[serviceID] = position
		}
	}
	return index
}

func dependencyViews(spec PocketSpec, serviceID string) []DependencyView {
	service, ok := spec.Items[serviceID]
	if !ok {
		return nil
	}
	ids := make([]string, 0, len(service.DependsOn))
	for dependency := range service.DependsOn {
		ids = append(ids, dependency)
	}
	sort.Strings(ids)
	views := make([]DependencyView, 0, len(ids))
	for _, dependency := range ids {
		views = append(views, DependencyView{
			ItemID:    dependency,
			Condition: service.DependsOn[dependency].Condition,
		})
	}
	return views
}
