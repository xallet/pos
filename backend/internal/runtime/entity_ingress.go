package runtime

import (
	"database/sql"
	"errors"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"path"
	"sort"
	"strings"
	"sync/atomic"
	"time"

	"github.com/google/uuid"
)

func (c *ControlPlane) UpsertEntityIngress(input EntityIngressInput) (EntityIngress, error) {
	entity, err := c.GetEntity()
	if err != nil {
		return EntityIngress{}, err
	}
	input.Name = strings.TrimSpace(input.Name)
	input.Hostname = strings.ToLower(strings.TrimSpace(input.Hostname))
	input.TargetCapability = strings.TrimSpace(input.TargetCapability)
	if input.Name == "" || input.TargetCapability == "" {
		return EntityIngress{}, errors.New("name and targetCapability are required")
	}
	if input.PathPrefix == "" {
		input.PathPrefix = "/"
	}
	if !strings.HasPrefix(input.PathPrefix, "/") || strings.Contains(input.PathPrefix, "..") {
		return EntityIngress{}, errors.New("pathPrefix must be an absolute clean path")
	}
	input.PathPrefix = path.Clean(input.PathPrefix)
	if input.TLS == "" {
		input.TLS = EntityIngressTLSRequired
	}
	if input.TLS != EntityIngressTLSRequired && input.TLS != EntityIngressTLSOptional {
		return EntityIngress{}, errors.New("tls must be required or optional")
	}
	if input.Hostname != "" {
		if strings.ContainsAny(input.Hostname, "/\\") || net.ParseIP(input.Hostname) != nil {
			return EntityIngress{}, errors.New("hostname must be a DNS hostname")
		}
	}
	if input.ID == "" {
		input.ID = routingID("ingress")
	}
	now := c.now()
	createdAt := now
	var created string
	if err := c.db.QueryRow(`SELECT created_at FROM entity_ingresses WHERE id=?`, input.ID).Scan(&created); err == nil {
		createdAt = parseTime(created)
	} else if !errors.Is(err, sql.ErrNoRows) {
		return EntityIngress{}, err
	}
	value := EntityIngress{
		ID: input.ID, EntityID: entity.ID, Name: input.Name,
		Hostname: input.Hostname, PathPrefix: input.PathPrefix,
		TargetCapability: input.TargetCapability, TLS: input.TLS,
		Enabled:   defaultEnabled(input.Enabled),
		CreatedAt: createdAt, UpdatedAt: now,
	}
	if err := c.applyEntityIngress(value); err != nil {
		return EntityIngress{}, err
	}
	c.audit(entity.ID, "ENTITY_INGRESS_UPDATED", value.ID, map[string]any{
		"hostname":         value.Hostname,
		"targetCapability": value.TargetCapability,
		"tls":              value.TLS,
	})
	c.recordReplicationValue("ENTITY_INGRESS_UPDATED", value.ID, entity.ID, value)
	return value, nil
}

func (c *ControlPlane) applyEntityIngress(value EntityIngress) error {
	_, err := c.db.Exec(
		`INSERT INTO entity_ingresses(id,entity_id,name,hostname,path_prefix,target_capability,tls_mode,enabled,created_at,updated_at) VALUES(?,?,?,?,?,?,?,?,?,?) ON CONFLICT(id) DO UPDATE SET name=excluded.name,hostname=excluded.hostname,path_prefix=excluded.path_prefix,target_capability=excluded.target_capability,tls_mode=excluded.tls_mode,enabled=excluded.enabled,updated_at=excluded.updated_at`,
		value.ID, value.EntityID, value.Name, value.Hostname, value.PathPrefix,
		value.TargetCapability, value.TLS, boolInt(value.Enabled),
		timeText(value.CreatedAt), timeText(value.UpdatedAt),
	)
	return err
}

func (c *ControlPlane) GetEntityIngress(id string) (EntityIngress, error) {
	var value EntityIngress
	var enabled int
	var created, updated string
	err := c.db.QueryRow(
		`SELECT id,entity_id,name,hostname,path_prefix,target_capability,tls_mode,enabled,created_at,updated_at FROM entity_ingresses WHERE id=?`,
		id,
	).Scan(
		&value.ID, &value.EntityID, &value.Name, &value.Hostname,
		&value.PathPrefix, &value.TargetCapability, &value.TLS,
		&enabled, &created, &updated,
	)
	if err != nil {
		return value, err
	}
	value.Enabled = enabled != 0
	value.CreatedAt, value.UpdatedAt = parseTime(created), parseTime(updated)
	return value, nil
}

func (c *ControlPlane) ListEntityIngresses() ([]EntityIngress, error) {
	rows, err := c.db.Query(`SELECT id FROM entity_ingresses ORDER BY created_at,id`)
	if err != nil {
		return nil, err
	}
	ids := []string{}
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return nil, err
		}
		ids = append(ids, id)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return nil, err
	}
	rows.Close()
	values := []EntityIngress{}
	for _, id := range ids {
		value, err := c.GetEntityIngress(id)
		if err != nil {
			return nil, err
		}
		values = append(values, value)
	}
	return values, nil
}

func (s *Server) handleEntityIngresses(w http.ResponseWriter, r *http.Request) {
	control, ok := s.routing()
	if !ok {
		http.Error(w, "routing unavailable", http.StatusServiceUnavailable)
		return
	}
	switch r.Method {
	case http.MethodGet:
		values, err := control.ListEntityIngresses()
		if err != nil {
			routingError(w, err)
			return
		}
		writeJSON(w, map[string]any{"ingresses": values}, http.StatusOK)
	case http.MethodPost:
		var input EntityIngressInput
		if !decodeBody(w, r, &input) {
			return
		}
		value, err := control.UpsertEntityIngress(input)
		if err != nil {
			routingError(w, err)
			return
		}
		writeJSON(w, value, http.StatusCreated)
	default:
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
	}
}

type ingressTarget struct {
	endpoint NodeEndpoint
	node     NodeRecord
}

func (s *Server) handleEntityIngressProxy(w http.ResponseWriter, r *http.Request) {
	control, ok := s.routing()
	if !ok {
		http.Error(w, "routing unavailable", http.StatusServiceUnavailable)
		return
	}
	parts := strings.SplitN(strings.TrimPrefix(r.URL.Path, "/ingress/"), "/", 2)
	if len(parts) == 0 || parts[0] == "" {
		http.NotFound(w, r)
		return
	}
	ingress, err := control.GetEntityIngress(parts[0])
	if err != nil || !ingress.Enabled {
		http.NotFound(w, r)
		return
	}
	if ingress.TLS == EntityIngressTLSRequired && r.TLS == nil {
		http.Error(w, "TLS is required for this ingress", http.StatusUpgradeRequired)
		return
	}
	if ingress.Hostname != "" {
		requestHost := strings.ToLower(r.Host)
		if host, _, splitErr := net.SplitHostPort(r.Host); splitErr == nil {
			requestHost = strings.ToLower(host)
		}
		if requestHost != ingress.Hostname {
			http.NotFound(w, r)
			return
		}
	}
	targets := s.healthyIngressTargets(control, ingress.TargetCapability)
	if len(targets) == 0 {
		http.Error(w, "no healthy load endpoint is available", http.StatusServiceUnavailable)
		return
	}
	index := int(atomic.AddUint64(&s.ingressCounter, 1)-1) % len(targets)
	selected := targets[index]
	targetURL, err := url.Parse(selected.endpoint.URL)
	if err != nil {
		http.Error(w, "invalid load endpoint", http.StatusBadGateway)
		return
	}
	suffix := "/"
	if len(parts) == 2 && parts[1] != "" {
		suffix = "/" + parts[1]
	}
	proxy := httputil.NewSingleHostReverseProxy(targetURL)
	proxy.Transport = s.ingressTransport
	originalDirector := proxy.Director
	proxy.Director = func(request *http.Request) {
		originalDirector(request)
		request.URL.Path = joinIngressPath(targetURL.Path, ingress.PathPrefix, suffix)
		request.Header.Set("X-Xallet-Ingress-ID", ingress.ID)
		request.Header.Set("X-Xallet-Target-Node", selected.node.NodeID)
	}
	proxy.ErrorHandler = func(response http.ResponseWriter, _ *http.Request, proxyErr error) {
		http.Error(response, proxyErr.Error(), http.StatusBadGateway)
	}
	proxy.ServeHTTP(w, r)
}

func (s *Server) healthyIngressTargets(control *ControlPlane, capability string) []ingressTarget {
	now := control.now()
	targets := []ingressTarget{}
	for _, node := range s.store.ListNodes() {
		if !nodeHasRole(node, NodeRoleHost) ||
			(node.TrustLevel != NodeTrustPaired && node.TrustLevel != NodeTrustTrusted) {
			continue
		}
		endpoints, err := control.ListEndpoints(node.NodeID)
		if err != nil {
			continue
		}
		for _, endpoint := range endpoints {
			if !endpoint.Enabled || endpoint.Capability != capability {
				continue
			}
			loadID, ok := loadIDFromEndpoint(endpoint.ID)
			if !ok {
				continue
			}
			placement, err := control.GetLoadPlacement(loadID)
			if err != nil || placement.TargetNodeID != node.NodeID {
				continue
			}
			observation, err := control.GetLoadObservation(loadID, node.NodeID)
			if err != nil || observation.Status != StatusRunning ||
				observation.PlacementRevision != placement.Revision ||
				!loadObservationFresh(observation, now, loadObservationFailover) ||
				observation.Health.Status == HealthUnhealthy {
				continue
			}
			targets = append(targets, ingressTarget{endpoint: endpoint, node: node})
		}
	}
	sort.Slice(targets, func(i, j int) bool {
		if targets[i].node.NodeID != targets[j].node.NodeID {
			return targets[i].node.NodeID < targets[j].node.NodeID
		}
		return targets[i].endpoint.ID < targets[j].endpoint.ID
	})
	return targets
}

func loadIDFromEndpoint(endpointID string) (string, bool) {
	const prefix = "ep-load-"
	if !strings.HasPrefix(endpointID, prefix) {
		return "", false
	}
	value := strings.TrimPrefix(endpointID, prefix)
	if len(value) < 36 {
		return "", false
	}
	candidate := value[:36]
	_, err := uuid.Parse(candidate)
	return candidate, err == nil
}

func joinIngressPath(values ...string) string {
	result := "/"
	for _, value := range values {
		if value == "" || value == "/" {
			continue
		}
		result = strings.TrimRight(result, "/") + "/" + strings.Trim(value, "/")
	}
	if result == "" {
		return "/"
	}
	return result
}

func ingressTargetFresh(observation LoadObservation, now time.Time) bool {
	return loadObservationFresh(observation, now, loadObservationFailover)
}
