package runtime

import (
	"context"
	"sort"
	"time"
)

// ServiceHealthView is a structured per-service health summary derived from the
// observed instances of a multi-service application. It collapses the replicas
// of a service into a single readiness signal so callers can reason about the
// application one service at a time rather than container by container.
type ServiceHealthView struct {
	ApplicationID string                    `json:"applicationId"`
	ServiceID     string                    `json:"serviceId"`
	Status        ApplicationServiceHealth  `json:"status"`
	Desired       int                       `json:"desired"`
	Running       int                       `json:"running"`
	Ready         int                       `json:"ready"`
	Failed        int                       `json:"failed"`
	Stopped       int                       `json:"stopped"`
	Order         int                       `json:"order"`
	DependsOn     []DependencyView          `json:"dependsOn,omitempty"`
	Message       string                    `json:"message,omitempty"`
	Replicas      []ApplicationInstanceView `json:"replicas"`
	ObservedAt    time.Time                 `json:"observedAt,omitempty"`
}

// DependencyView describes a service dependency and the readiness condition
// that must be satisfied before the dependent service is created or updated.
type DependencyView struct {
	ServiceID string `json:"serviceId"`
	Condition string `json:"condition,omitempty"`
}

type ApplicationServiceHealth string

const (
	ServiceHealthUnknown  ApplicationServiceHealth = "unknown"
	ServiceHealthStarting ApplicationServiceHealth = "starting"
	ServiceHealthDegraded ApplicationServiceHealth = "degraded"
	ServiceHealthHealthy  ApplicationServiceHealth = "healthy"
	ServiceHealthFailed   ApplicationServiceHealth = "failed"
)

type ApplicationInstanceView struct {
	ID         string                    `json:"id"`
	Replica    int                       `json:"replica"`
	EngineID   EngineID                  `json:"engineId"`
	Status     ApplicationInstanceStatus `json:"status"`
	Health     string                    `json:"health,omitempty"`
	Healthy    bool                      `json:"healthy"`
	LastError  string                    `json:"lastError,omitempty"`
	ObservedAt time.Time                 `json:"observedAt,omitempty"`
}

// ServiceHealth observes the application, then returns one health view per
// planned service, aggregating the status of that service's replicas.
func (c *ApplicationController) ServiceHealth(ctx context.Context, id string) ([]ServiceHealthView, error) {
	record, err := c.Observe(ctx, id)
	if err != nil {
		return nil, err
	}
	views := buildServiceHealthViews(record)
	if len(views) == 0 {
		views = buildPlannedServiceViews(record)
	}
	return views, nil
}

func buildServiceHealthViews(record ApplicationRecord) []ServiceHealthView {
	grouped := make(map[string][]ApplicationInstance)
	order := []string{}
	for _, instance := range record.Instances {
		if _, ok := grouped[instance.ServiceID]; !ok {
			order = append(order, instance.ServiceID)
		}
		grouped[instance.ServiceID] = append(grouped[instance.ServiceID], instance)
	}
	sort.Strings(order)
	orderIndex := serviceOrderIndex(record)
	views := make([]ServiceHealthView, 0, len(order))
	for _, serviceID := range order {
		instances := grouped[serviceID]
		view := ServiceHealthView{
			ApplicationID: record.ID,
			ServiceID:     serviceID,
			Desired:       desiredReplicas(record, serviceID),
			Replicas:      make([]ApplicationInstanceView, 0, len(instances)),
			Order:         orderIndex[serviceID],
			DependsOn:     dependencyViews(record.Spec, serviceID),
		}
		healthy, running, failed, stopped := 0, 0, 0, 0
		message := ""
		for _, instance := range instances {
			view.Replicas = append(view.Replicas, ApplicationInstanceView{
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
			case InstanceRunning:
				running++
				if instance.Healthy {
					healthy++
				} else {
					failed++
					if message == "" {
						message = instance.LastError
					}
				}
			case InstanceFailed:
				failed++
				if message == "" {
					message = instance.LastError
				}
			case InstanceStopped:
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
		view.Status = summarizeServiceHealth(view, record)
		view.Message = message
		views = append(views, view)
	}
	return views
}

func desiredReplicas(record ApplicationRecord, serviceID string) int {
	for _, planned := range record.Plan.Services {
		if planned.ServiceID == serviceID {
			return planned.Replicas
		}
	}
	if service, ok := record.Spec.Services[serviceID]; ok && service.Replicas > 0 {
		return service.Replicas
	}
	return 1
}

func summarizeServiceHealth(view ServiceHealthView, record ApplicationRecord) ApplicationServiceHealth {
	if view.Running == 0 && view.Ready == 0 && view.Failed == 0 {
		return ServiceHealthUnknown
	}
	switch record.Status {
	case ApplicationStarting:
		return ServiceHealthStarting
	case ApplicationFailed:
		return ServiceHealthFailed
	}
	if view.Ready > 0 && view.Failed == 0 && view.Running == view.Desired {
		return ServiceHealthHealthy
	}
	if view.Ready > 0 && view.Failed == 0 {
		return ServiceHealthDegraded
	}
	if view.Failed > 0 && view.Ready == 0 {
		return ServiceHealthFailed
	}
	return ServiceHealthDegraded
}

func buildPlannedServiceViews(record ApplicationRecord) []ServiceHealthView {
	serviceIDs := sortedServiceIDs(record.Spec.Services)
	orderIndex := serviceOrderIndex(record)
	views := make([]ServiceHealthView, 0, len(serviceIDs))
	for _, serviceID := range serviceIDs {
		views = append(views, ServiceHealthView{
			ApplicationID: record.ID,
			ServiceID:     serviceID,
			Status:        ServiceHealthUnknown,
			Desired:       desiredReplicas(record, serviceID),
			Replicas:      []ApplicationInstanceView{},
			Order:         orderIndex[serviceID],
			DependsOn:     dependencyViews(record.Spec, serviceID),
		})
	}
	return views
}

// serviceOrderIndex maps service IDs to their topological startup position
// (0 = started first). Services with no dependencies sort by stable name.
func serviceOrderIndex(record ApplicationRecord) map[string]int {
	index := make(map[string]int, len(record.Plan.Services))
	for position, planned := range record.Plan.Services {
		index[planned.ServiceID] = position
	}
	if len(index) == 0 {
		for position, serviceID := range sortedServiceIDs(record.Spec.Services) {
			index[serviceID] = position
		}
	}
	return index
}

func dependencyViews(spec ApplicationSpec, serviceID string) []DependencyView {
	service, ok := spec.Services[serviceID]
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
			ServiceID: dependency,
			Condition: service.DependsOn[dependency].Condition,
		})
	}
	return views
}
