package runtime

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"sort"
	"strings"
	"time"
)

var (
	ErrApplicationNotFound = errors.New("application not found")
	applicationNamePattern = regexp.MustCompile(`^[a-z0-9][a-z0-9.-]*$`)
)

type ApplicationSpec struct {
	Schema    string                        `json:"$schema,omitempty"`
	Name      string                        `json:"name"`
	Extension ApplicationExtension          `json:"x-xallet,omitempty"`
	Services  map[string]ApplicationService `json:"services"`
}

type ApplicationExtension struct {
	Mode      string `json:"mode,omitempty"`
	Domain    string `json:"domain,omitempty"`
	Placement struct {
		Strategy string `json:"strategy,omitempty"`
	} `json:"placement,omitempty"`
}

type ApplicationService struct {
	Image       string                      `json:"image"`
	Platform    string                      `json:"platform,omitempty"`
	Command     []string                    `json:"command,omitempty"`
	Environment map[string]string           `json:"environment,omitempty"`
	DependsOn   map[string]Dependency       `json:"depends_on,omitempty"`
	Extension   ApplicationServiceExtension `json:"x-xallet"`
}

type Dependency struct {
	Condition string `json:"condition,omitempty"`
}

type ApplicationServiceExtension struct {
	Engine    EnginePlacement         `json:"engine"`
	Endpoints map[string]EndpointSpec `json:"endpoints,omitempty"`
}

type EnginePlacement struct {
	Pin     EngineID   `json:"pin,omitempty"`
	Prefer  []EngineID `json:"prefer,omitempty"`
	Avoid   []EngineID `json:"avoid,omitempty"`
	Require []string   `json:"require,omitempty"`
}

type EndpointSpec struct {
	Target     int    `json:"target"`
	Protocol   string `json:"protocol"`
	Visibility string `json:"visibility,omitempty"`
}

type ApplicationPlan struct {
	ApplicationID string           `json:"applicationId"`
	Name          string           `json:"name"`
	Domain        string           `json:"domain"`
	Services      []PlannedService `json:"services"`
	Warnings      []string         `json:"warnings"`
	Fingerprint   string           `json:"fingerprint"`
	CreatedAt     time.Time        `json:"createdAt"`
}

type PlannedService struct {
	ServiceID    string            `json:"serviceId"`
	InstanceID   string            `json:"instanceId"`
	EngineID     EngineID          `json:"engineId"`
	Reason       string            `json:"reason"`
	Image        string            `json:"image"`
	Platform     string            `json:"platform,omitempty"`
	Capabilities []string          `json:"capabilities"`
	Endpoints    []PlannedEndpoint `json:"endpoints"`
}

type PlannedEndpoint struct {
	Name       string `json:"name"`
	Target     int    `json:"target"`
	Protocol   string `json:"protocol"`
	Visibility string `json:"visibility"`
	Hostname   string `json:"hostname"`
}

type ApplicationRecord struct {
	ID        string                `json:"id"`
	Revision  int                   `json:"revision"`
	Spec      ApplicationSpec       `json:"spec"`
	Plan      ApplicationPlan       `json:"plan"`
	Status    ApplicationStatus     `json:"status"`
	Instances []ApplicationInstance `json:"instances"`
	LastError string                `json:"lastError,omitempty"`
	CreatedAt time.Time             `json:"createdAt"`
	UpdatedAt time.Time             `json:"updatedAt"`
}

type ApplicationStatus string

const (
	ApplicationPlanned  ApplicationStatus = "planned"
	ApplicationStarting ApplicationStatus = "starting"
	ApplicationRunning  ApplicationStatus = "running"
	ApplicationStopping ApplicationStatus = "stopping"
	ApplicationStopped  ApplicationStatus = "stopped"
	ApplicationFailed   ApplicationStatus = "failed"
)

type ApplicationInstanceStatus string

const (
	InstanceCreated ApplicationInstanceStatus = "created"
	InstanceRunning ApplicationInstanceStatus = "running"
	InstanceStopped ApplicationInstanceStatus = "stopped"
	InstanceFailed  ApplicationInstanceStatus = "failed"
)

type ApplicationInstance struct {
	ID             string                    `json:"id"`
	ServiceID      string                    `json:"serviceId"`
	EngineID       EngineID                  `json:"engineId"`
	EngineNativeID string                    `json:"engineNativeId"`
	Status         ApplicationInstanceStatus `json:"status"`
	LastError      string                    `json:"lastError,omitempty"`
	CreatedAt      time.Time                 `json:"createdAt"`
	UpdatedAt      time.Time                 `json:"updatedAt"`
}

type ApplicationPlanner struct{}

func (ApplicationPlanner) Plan(spec ApplicationSpec, inventories []EngineInventory) (ApplicationPlan, error) {
	if err := validateApplicationSpec(spec); err != nil {
		return ApplicationPlan{}, err
	}

	available := make(map[EngineID]EngineInventory)
	for _, inventory := range inventories {
		if inventory.Available {
			available[inventory.EngineID] = cloneEngineInventory(inventory)
		}
	}
	if len(available) == 0 {
		return ApplicationPlan{}, errors.New("no container engines are available")
	}

	domain := strings.TrimSpace(spec.Extension.Domain)
	if domain == "" {
		domain = spec.Name + ".xallet"
	}
	serviceIDs := sortedServiceIDs(spec.Services)
	planned := make([]PlannedService, 0, len(serviceIDs))
	for _, serviceID := range serviceIDs {
		service := spec.Services[serviceID]
		inventory, reason, err := selectEngine(service, available)
		if err != nil {
			return ApplicationPlan{}, fmt.Errorf("service %s: %w", serviceID, err)
		}
		endpoints := plannedEndpoints(serviceID, domain, service.Extension.Endpoints)
		planned = append(planned, PlannedService{
			ServiceID:    serviceID,
			InstanceID:   spec.Name + "." + serviceID + ".1",
			EngineID:     inventory.EngineID,
			Reason:       reason,
			Image:        service.Image,
			Platform:     service.Platform,
			Capabilities: append([]string(nil), service.Extension.Engine.Require...),
			Endpoints:    endpoints,
		})
	}

	plan := ApplicationPlan{
		ApplicationID: spec.Name,
		Name:          spec.Name,
		Domain:        domain,
		Services:      planned,
		Warnings:      []string{},
		CreatedAt:     time.Now().UTC(),
	}
	fingerprint, err := planFingerprint(plan)
	if err != nil {
		return ApplicationPlan{}, err
	}
	plan.Fingerprint = fingerprint
	return plan, nil
}

func validateApplicationSpec(spec ApplicationSpec) error {
	if !applicationNamePattern.MatchString(spec.Name) {
		return errors.New("name must match ^[a-z0-9][a-z0-9.-]*$")
	}
	if len(spec.Services) == 0 {
		return errors.New("at least one service is required")
	}
	mode := spec.Extension.Mode
	if mode != "" && mode != "strict" && mode != "loose" {
		return errors.New("x-xallet.mode must be strict or loose")
	}
	strategy := spec.Extension.Placement.Strategy
	if strategy != "" && strategy != "prefer-local" {
		return errors.New("x-xallet.placement.strategy must be prefer-local")
	}
	for serviceID, service := range spec.Services {
		if !applicationNamePattern.MatchString(serviceID) {
			return fmt.Errorf("service %s has an invalid id", serviceID)
		}
		if strings.TrimSpace(service.Image) == "" {
			return fmt.Errorf("service %s requires image", serviceID)
		}
		placement := service.Extension.Engine
		if placement.Pin != "" && len(placement.Prefer) > 0 {
			return fmt.Errorf("service %s engine pin and prefer are mutually exclusive", serviceID)
		}
		if err := validateEngineIDs(placement); err != nil {
			return fmt.Errorf("service %s: %w", serviceID, err)
		}
		for dependency, policy := range service.DependsOn {
			if dependency == serviceID {
				return fmt.Errorf("service %s cannot depend on itself", serviceID)
			}
			if _, ok := spec.Services[dependency]; !ok {
				return fmt.Errorf("service %s depends on unknown service %s", serviceID, dependency)
			}
			switch policy.Condition {
			case "", "service_started", "service_healthy":
			default:
				return fmt.Errorf("service %s dependency %s has invalid condition", serviceID, dependency)
			}
		}
		for endpointName, endpoint := range service.Extension.Endpoints {
			if !applicationNamePattern.MatchString(endpointName) {
				return fmt.Errorf("service %s endpoint %s has an invalid name", serviceID, endpointName)
			}
			if endpoint.Target < 1 || endpoint.Target > 65535 {
				return fmt.Errorf("service %s endpoint %s target must be between 1 and 65535", serviceID, endpointName)
			}
			switch endpoint.Protocol {
			case "http", "ws", "tcp":
			default:
				return fmt.Errorf("service %s endpoint %s protocol must be http, ws, or tcp", serviceID, endpointName)
			}
			switch endpoint.Visibility {
			case "", "private", "application", "host", "entity":
			default:
				return fmt.Errorf("service %s endpoint %s has invalid visibility", serviceID, endpointName)
			}
		}
	}
	if _, err := applicationServiceOrder(spec); err != nil {
		return err
	}
	return nil
}

func validateEngineIDs(placement EnginePlacement) error {
	ids := append([]EngineID(nil), placement.Prefer...)
	ids = append(ids, placement.Avoid...)
	if placement.Pin != "" {
		ids = append(ids, placement.Pin)
	}
	for _, id := range ids {
		switch id {
		case EngineDocker, EnginePodman, EngineAppleContainer:
		default:
			return fmt.Errorf("unknown engine %q", id)
		}
	}
	return nil
}

func selectEngine(service ApplicationService, available map[EngineID]EngineInventory) (EngineInventory, string, error) {
	placement := service.Extension.Engine
	requirements := append([]string(nil), placement.Require...)
	if service.Platform != "" {
		platformRequirement, err := platformCapability(service.Platform)
		if err != nil {
			return EngineInventory{}, "", err
		}
		requirements = append(requirements, platformRequirement)
	}

	if placement.Pin != "" {
		inventory, ok := available[placement.Pin]
		if !ok {
			return EngineInventory{}, "", fmt.Errorf("pinned engine %s is unavailable", placement.Pin)
		}
		if missing := missingCapabilities(inventory, requirements); len(missing) > 0 {
			return EngineInventory{}, "", fmt.Errorf(
				"pinned engine %s is missing capabilities: %s",
				placement.Pin,
				strings.Join(missing, ", "),
			)
		}
		return inventory, "engine pinned by application", nil
	}

	candidates := make([]EngineInventory, 0, len(available))
	for _, inventory := range available {
		if len(missingCapabilities(inventory, requirements)) == 0 {
			candidates = append(candidates, inventory)
		}
	}
	if len(candidates) == 0 {
		return EngineInventory{}, "", fmt.Errorf(
			"no available engine satisfies capabilities: %s",
			strings.Join(requirements, ", "),
		)
	}

	byID := make(map[EngineID]EngineInventory, len(candidates))
	for _, candidate := range candidates {
		byID[candidate.EngineID] = candidate
	}
	for _, preferred := range placement.Prefer {
		if candidate, ok := byID[preferred]; ok && !containsEngine(placement.Avoid, preferred) {
			return candidate, "first available preferred engine", nil
		}
	}

	sort.Slice(candidates, func(i, j int) bool {
		leftAvoided := containsEngine(placement.Avoid, candidates[i].EngineID)
		rightAvoided := containsEngine(placement.Avoid, candidates[j].EngineID)
		if leftAvoided != rightAvoided {
			return !leftAvoided
		}
		return enginePriority(candidates[i].EngineID) < enginePriority(candidates[j].EngineID)
	})
	reason := "first compatible engine by default priority"
	if containsEngine(placement.Avoid, candidates[0].EngineID) {
		reason = "avoided engine selected because no compatible alternative is available"
	}
	return candidates[0], reason, nil
}

func platformCapability(platform string) (string, error) {
	parts := strings.Split(strings.ToLower(strings.TrimSpace(platform)), "/")
	if len(parts) < 2 || parts[0] == "" || parts[1] == "" {
		return "", fmt.Errorf("platform %q must use os/architecture syntax", platform)
	}
	return "platform." + parts[0] + "." + normalizeArchitecture(parts[1]), nil
}

func missingCapabilities(inventory EngineInventory, requirements []string) []string {
	capabilities := make(map[string]bool, len(inventory.Capabilities))
	for _, capability := range inventory.Capabilities {
		capabilities[capability] = true
	}
	missing := []string{}
	for _, requirement := range requirements {
		if !capabilities[requirement] {
			missing = append(missing, requirement)
		}
	}
	sort.Strings(missing)
	return missing
}

func plannedEndpoints(serviceID, domain string, endpoints map[string]EndpointSpec) []PlannedEndpoint {
	names := make([]string, 0, len(endpoints))
	for name := range endpoints {
		names = append(names, name)
	}
	sort.Strings(names)
	planned := make([]PlannedEndpoint, 0, len(names))
	for _, name := range names {
		endpoint := endpoints[name]
		visibility := endpoint.Visibility
		if visibility == "" {
			visibility = "application"
		}
		planned = append(planned, PlannedEndpoint{
			Name:       name,
			Target:     endpoint.Target,
			Protocol:   endpoint.Protocol,
			Visibility: visibility,
			Hostname:   serviceID + "." + domain,
		})
	}
	return planned
}

func sortedServiceIDs(services map[string]ApplicationService) []string {
	ids := make([]string, 0, len(services))
	for id := range services {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	return ids
}

func containsEngine(values []EngineID, wanted EngineID) bool {
	for _, value := range values {
		if value == wanted {
			return true
		}
	}
	return false
}

func planFingerprint(plan ApplicationPlan) (string, error) {
	plan.Fingerprint = ""
	plan.CreatedAt = time.Time{}
	payload, err := json.Marshal(plan)
	if err != nil {
		return "", fmt.Errorf("encode application plan fingerprint: %w", err)
	}
	sum := sha256.Sum256(payload)
	return "sha256:" + hex.EncodeToString(sum[:]), nil
}

func cloneApplicationRecord(record ApplicationRecord) ApplicationRecord {
	payload, _ := json.Marshal(record)
	var cloned ApplicationRecord
	_ = json.Unmarshal(payload, &cloned)
	return cloned
}

func (s *Store) SaveApplication(spec ApplicationSpec, plan ApplicationPlan) (ApplicationRecord, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := time.Now().UTC()
	record, exists := s.applications[spec.Name]
	if !exists {
		record = ApplicationRecord{
			ID:        spec.Name,
			Revision:  1,
			Status:    ApplicationPlanned,
			Instances: []ApplicationInstance{},
			CreatedAt: now,
		}
	} else {
		record.Revision++
		if record.Status == "" {
			record.Status = ApplicationPlanned
		}
	}
	record.Spec = spec
	record.Plan = plan
	record.UpdatedAt = now
	s.applications[record.ID] = cloneApplicationRecord(record)
	if err := s.persistLocked(); err != nil {
		return ApplicationRecord{}, err
	}
	return cloneApplicationRecord(record), nil
}

func (s *Store) SetApplicationRuntime(
	id string,
	status ApplicationStatus,
	instances []ApplicationInstance,
	lastError string,
) (ApplicationRecord, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	record, ok := s.applications[id]
	if !ok {
		return ApplicationRecord{}, ErrApplicationNotFound
	}
	record.Status = status
	record.Instances = append([]ApplicationInstance(nil), instances...)
	record.LastError = lastError
	record.UpdatedAt = time.Now().UTC()
	s.applications[id] = cloneApplicationRecord(record)
	if err := s.persistLocked(); err != nil {
		return ApplicationRecord{}, err
	}
	return cloneApplicationRecord(record), nil
}

func (s *Store) ListApplications() []ApplicationRecord {
	s.mu.RLock()
	defer s.mu.RUnlock()
	records := make([]ApplicationRecord, 0, len(s.applications))
	for _, record := range s.applications {
		records = append(records, cloneApplicationRecord(record))
	}
	sort.Slice(records, func(i, j int) bool { return records[i].ID < records[j].ID })
	return records
}

func (s *Store) GetApplication(id string) (ApplicationRecord, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	record, ok := s.applications[id]
	if !ok {
		return ApplicationRecord{}, ErrApplicationNotFound
	}
	return cloneApplicationRecord(record), nil
}
