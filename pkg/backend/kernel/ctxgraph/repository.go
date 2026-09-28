// Package ctxgraph adapts Xallet's semantic Computer graph to CTX's generic
// graph mechanics. CTX owns revisions, atomic replacement, persistence, and
// change streams; Xallet remains authoritative for Package, Pack, Packet, and
// relationship meaning.
package ctxgraph

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"sort"
	"strings"

	ctxgraph "github.com/webong/ctx/graph"
	packagekernel "github.com/xallet/xallet/kernel"
	packageprotocol "github.com/xallet/xallet/protocol"
)

const (
	// Namespace is deliberately Xallet-owned. CTX treats every kind and edge
	// type below it as opaque consumer vocabulary.
	Namespace     = "xallet.computer"
	SchemaVersion = "1"

	kindComputer      = Namespace + "/computer"
	kindPackage       = Namespace + "/package"
	kindWorkerPack    = Namespace + "/pack/worker"
	kindContainerPack = Namespace + "/pack/container"
	kindPacket        = Namespace + "/packet"

	maximumNamespaceRecords = 100_000
)

// ReplaceOptions controls CTX concurrency and replay behavior without leaking
// either concern into Xallet's domain graph.
type ReplaceOptions struct {
	ExpectedRevision *uint64
	IdempotencyKey   string
	Provenance       ctxgraph.Provenance
}

// Repository stores Xallet Computer graphs in a CTX graph Store.
type Repository struct {
	store ctxgraph.Store
}

// New registers the Xallet schema and its semantic validator with CTX.
func New(store ctxgraph.Store) (*Repository, error) {
	if store == nil {
		return nil, errors.New("CTX graph store is required")
	}
	repository := &Repository{store: store}
	if err := store.Register(ctxgraph.Schema{
		Namespace: Namespace,
		Version:   SchemaVersion,
		Validate:  validateNamespace,
	}); err != nil {
		return nil, fmt.Errorf("register Xallet Computer graph schema: %w", err)
	}
	return repository, nil
}

// Replace atomically replaces one Computer's Package, Pack, Packet, and
// relationship projection without disturbing other Computers in the same
// namespace.
func (r *Repository) Replace(ctx context.Context, computerID string, desired packagekernel.Graph, options ReplaceOptions) (ctxgraph.Commit, error) {
	if r == nil || r.store == nil {
		return ctxgraph.Commit{}, errors.New("CTX Computer graph repository is not configured")
	}
	computerID = strings.TrimSpace(computerID)
	if computerID == "" {
		return ctxgraph.Commit{}, errors.New("Computer identity is required")
	}
	if err := desired.Validate(); err != nil {
		return ctxgraph.Commit{}, fmt.Errorf("validate Xallet Computer graph: %w", err)
	}

	vertices, edges, err := encodeComputer(computerID, desired, options.Provenance)
	if err != nil {
		return ctxgraph.Commit{}, err
	}
	snapshot, err := r.store.Snapshot(ctx, Namespace)
	if err != nil {
		return ctxgraph.Commit{}, fmt.Errorf("snapshot CTX Computer graph: %w", err)
	}
	prefix := computerPrefix(computerID)
	wantedVertices := make(map[string]struct{}, len(vertices))
	for _, vertex := range vertices {
		wantedVertices[vertex.ID] = struct{}{}
	}
	wantedEdges := make(map[string]struct{}, len(edges))
	for _, edge := range edges {
		wantedEdges[edge.ID] = struct{}{}
	}

	transaction := ctxgraph.Transaction{
		Namespace:           Namespace,
		IdempotencyKey:      options.IdempotencyKey,
		ExpectedRevision:    options.ExpectedRevision,
		Vertices:            vertices,
		Edges:               edges,
		DeleteIncidentEdges: true,
	}
	for _, edge := range snapshot.Edges {
		if strings.HasPrefix(edge.ID, prefix) {
			if _, wanted := wantedEdges[edge.ID]; !wanted {
				transaction.DeleteEdges = append(transaction.DeleteEdges, ctxgraph.EdgeRef{Namespace: Namespace, ID: edge.ID})
			}
		}
	}
	for _, vertex := range snapshot.Vertices {
		if strings.HasPrefix(vertex.ID, prefix) {
			if _, wanted := wantedVertices[vertex.ID]; !wanted {
				transaction.DeleteVertices = append(transaction.DeleteVertices, ctxgraph.VertexRef{Namespace: Namespace, ID: vertex.ID})
			}
		}
	}

	commit, err := r.store.Apply(ctx, transaction)
	if err != nil {
		return ctxgraph.Commit{}, fmt.Errorf("replace CTX Computer graph: %w", err)
	}
	return commit, nil
}

// Computer reads one semantic Xallet graph from the shared CTX namespace.
// found is true even for a Computer whose current graph is empty.
func (r *Repository) Computer(ctx context.Context, computerID string) (value packagekernel.Graph, found bool, err error) {
	if r == nil || r.store == nil {
		return packagekernel.Graph{}, false, errors.New("CTX Computer graph repository is not configured")
	}
	snapshot, err := r.store.Snapshot(ctx, Namespace)
	if err != nil {
		return packagekernel.Graph{}, false, fmt.Errorf("snapshot CTX Computer graph: %w", err)
	}
	return decodeComputerSnapshot(snapshot, strings.TrimSpace(computerID))
}

// Matches reports whether CTX already contains the same semantic graph for a
// Computer. Callers use it to avoid manufacturing revisions for observation
// refreshes whose Package/Pack/Packet topology did not change.
func (r *Repository) Matches(ctx context.Context, computerID string, desired packagekernel.Graph) (bool, error) {
	if err := desired.Validate(); err != nil {
		return false, fmt.Errorf("validate Xallet Computer graph: %w", err)
	}
	current, found, err := r.Computer(ctx, computerID)
	if err != nil || !found {
		return false, err
	}
	sortGraph(&desired)
	return reflect.DeepEqual(current, desired), nil
}

// Snapshot exposes CTX's revisioned, watch-compatible representation to
// internal adapters without weakening Xallet's semantic graph validation.
func (r *Repository) Snapshot(ctx context.Context) (ctxgraph.Snapshot, error) {
	if r == nil || r.store == nil {
		return ctxgraph.Snapshot{}, errors.New("CTX Computer graph repository is not configured")
	}
	return r.store.Snapshot(ctx, Namespace)
}

// Changes returns bounded graph commits after a CTX cursor.
func (r *Repository) Changes(ctx context.Context, after uint64, limit int) ([]ctxgraph.Change, error) {
	if r == nil || r.store == nil {
		return nil, errors.New("CTX Computer graph repository is not configured")
	}
	return r.store.Changes(ctx, Namespace, after, limit)
}

// Watch streams graph commits and can be resumed from the last observed CTX
// cursor.
func (r *Repository) Watch(ctx context.Context, after uint64, buffer int) (<-chan ctxgraph.Change, error) {
	if r == nil || r.store == nil {
		return nil, errors.New("CTX Computer graph repository is not configured")
	}
	return r.store.Watch(ctx, Namespace, after, buffer)
}

// Close releases the underlying CTX store.
func (r *Repository) Close() error {
	if r == nil || r.store == nil {
		return nil
	}
	return r.store.Close()
}

func encodeComputer(computerID string, value packagekernel.Graph, provenance ctxgraph.Provenance) ([]ctxgraph.Vertex, []ctxgraph.Edge, error) {
	prefix := computerPrefix(computerID)
	vertices := make([]ctxgraph.Vertex, 0, 1+len(value.Packages)+len(value.Workers)+len(value.Containers)+len(value.Packets))
	vertices = append(vertices, ctxgraph.Vertex{
		ID:         prefix + "computer",
		Kind:       kindComputer,
		Attributes: map[string]any{"computerId": computerID},
		Provenance: provenance,
	})
	objectIDs := make(map[string]string, len(value.Packages)+len(value.Workers)+len(value.Containers)+len(value.Packets))
	appendRecord := func(nativeID, category, kind string, record any) error {
		attributes, err := recordAttributes(computerID, record)
		if err != nil {
			return err
		}
		ctxID := prefix + category + "/" + encodeID(nativeID)
		objectIDs[nativeID] = ctxID
		vertices = append(vertices, ctxgraph.Vertex{ID: ctxID, Kind: kind, Attributes: attributes, Provenance: provenance})
		return nil
	}
	for _, record := range value.Packages {
		if err := appendRecord(record.ID, "package", kindPackage, record); err != nil {
			return nil, nil, err
		}
	}
	for _, record := range value.Workers {
		if err := appendRecord(record.ID, "pack/worker", kindWorkerPack, record); err != nil {
			return nil, nil, err
		}
	}
	for _, record := range value.Containers {
		if err := appendRecord(record.ID, "pack/container", kindContainerPack, record); err != nil {
			return nil, nil, err
		}
	}
	for _, record := range value.Packets {
		if err := appendRecord(record.ID, "packet", kindPacket, record); err != nil {
			return nil, nil, err
		}
	}

	seenRelationships := make(map[string]struct{}, len(value.Relationships))
	edges := make([]ctxgraph.Edge, 0, len(value.Relationships))
	for _, relationship := range value.Relationships {
		key := relationship.From + "\x00" + string(relationship.Kind) + "\x00" + relationship.To
		if _, duplicate := seenRelationships[key]; duplicate {
			return nil, nil, fmt.Errorf("Computer graph contains duplicate relationship %s %s %s", relationship.From, relationship.Kind, relationship.To)
		}
		seenRelationships[key] = struct{}{}
		from, fromFound := objectIDs[relationship.From]
		to, toFound := objectIDs[relationship.To]
		if !fromFound || !toFound {
			return nil, nil, fmt.Errorf("relationship %s -> %s points outside the Computer graph", relationship.From, relationship.To)
		}
		attributes, err := recordAttributes(computerID, relationship)
		if err != nil {
			return nil, nil, err
		}
		sum := sha256.Sum256([]byte(key))
		edges = append(edges, ctxgraph.Edge{
			ID:         prefix + "relationship/" + hex.EncodeToString(sum[:]),
			From:       from,
			To:         to,
			Type:       Namespace + "/relationship/" + string(relationship.Kind),
			Attributes: attributes,
			Provenance: provenance,
		})
	}
	sort.Slice(vertices, func(i, j int) bool { return vertices[i].ID < vertices[j].ID })
	sort.Slice(edges, func(i, j int) bool { return edges[i].ID < edges[j].ID })
	return vertices, edges, nil
}

func validateNamespace(view ctxgraph.View, _ ctxgraph.Transaction) error {
	vertices, err := view.Vertices(Namespace, maximumNamespaceRecords+1)
	if err != nil {
		return err
	}
	if len(vertices) > maximumNamespaceRecords {
		return fmt.Errorf("Xallet Computer graph exceeds %d vertices", maximumNamespaceRecords)
	}
	edges, err := view.Edges(Namespace, maximumNamespaceRecords+1)
	if err != nil {
		return err
	}
	if len(edges) > maximumNamespaceRecords {
		return fmt.Errorf("Xallet Computer graph exceeds %d relationships", maximumNamespaceRecords)
	}

	computerIDs := map[string]struct{}{}
	for _, vertex := range vertices {
		computerID, err := stringAttribute(vertex.Attributes, "computerId")
		if err != nil {
			return fmt.Errorf("vertex %s: %w", vertex.ID, err)
		}
		if !strings.HasPrefix(vertex.ID, computerPrefix(computerID)) {
			return fmt.Errorf("vertex %s is outside its declared Computer", vertex.ID)
		}
		computerIDs[computerID] = struct{}{}
	}
	for _, edge := range edges {
		computerID, err := stringAttribute(edge.Attributes, "computerId")
		if err != nil {
			return fmt.Errorf("edge %s: %w", edge.ID, err)
		}
		if !strings.HasPrefix(edge.ID, computerPrefix(computerID)) {
			return fmt.Errorf("edge %s is outside its declared Computer", edge.ID)
		}
		if _, found := computerIDs[computerID]; !found {
			return fmt.Errorf("edge %s declares an unknown Computer", edge.ID)
		}
	}
	for computerID := range computerIDs {
		if _, found, err := decodeComputerView(vertices, edges, computerID); err != nil {
			return err
		} else if !found {
			return fmt.Errorf("Computer %s has no graph marker", computerID)
		}
	}
	return nil
}

func decodeComputerSnapshot(snapshot ctxgraph.Snapshot, computerID string) (packagekernel.Graph, bool, error) {
	return decodeComputerView(snapshot.Vertices, snapshot.Edges, computerID)
}

func decodeComputerView(vertices []ctxgraph.Vertex, edges []ctxgraph.Edge, computerID string) (packagekernel.Graph, bool, error) {
	if computerID == "" {
		return packagekernel.Graph{}, false, errors.New("Computer identity is required")
	}
	prefix := computerPrefix(computerID)
	value := packagekernel.Graph{
		Packages:      []packagekernel.Package{},
		Workers:       []packagekernel.Worker{},
		Containers:    []packagekernel.Container{},
		Packets:       []packagekernel.Packet{},
		Relationships: []packageprotocol.GraphRelationship{},
	}
	found := false
	knownVertices := map[string]string{}
	for _, vertex := range vertices {
		if !strings.HasPrefix(vertex.ID, prefix) {
			continue
		}
		declaredComputer, err := stringAttribute(vertex.Attributes, "computerId")
		if err != nil || declaredComputer != computerID {
			return packagekernel.Graph{}, false, fmt.Errorf("vertex %s has an invalid Computer identity", vertex.ID)
		}
		switch vertex.Kind {
		case kindComputer:
			if vertex.ID != prefix+"computer" || found {
				return packagekernel.Graph{}, false, fmt.Errorf("Computer %s has an invalid graph marker", computerID)
			}
			found = true
			continue
		case kindPackage:
			var record packagekernel.Package
			if err := decodeRecord(vertex.Attributes, &record); err != nil {
				return packagekernel.Graph{}, false, fmt.Errorf("decode Package vertex %s: %w", vertex.ID, err)
			}
			value.Packages = append(value.Packages, record)
			knownVertices[vertex.ID] = record.ID
		case kindWorkerPack:
			var record packagekernel.Worker
			if err := decodeRecord(vertex.Attributes, &record); err != nil {
				return packagekernel.Graph{}, false, fmt.Errorf("decode Worker Pack vertex %s: %w", vertex.ID, err)
			}
			value.Workers = append(value.Workers, record)
			knownVertices[vertex.ID] = record.ID
		case kindContainerPack:
			var record packagekernel.Container
			if err := decodeRecord(vertex.Attributes, &record); err != nil {
				return packagekernel.Graph{}, false, fmt.Errorf("decode Container Pack vertex %s: %w", vertex.ID, err)
			}
			value.Containers = append(value.Containers, record)
			knownVertices[vertex.ID] = record.ID
		case kindPacket:
			var record packagekernel.Packet
			if err := decodeRecord(vertex.Attributes, &record); err != nil {
				return packagekernel.Graph{}, false, fmt.Errorf("decode Packet vertex %s: %w", vertex.ID, err)
			}
			value.Packets = append(value.Packets, record)
			knownVertices[vertex.ID] = record.ID
		default:
			return packagekernel.Graph{}, false, fmt.Errorf("vertex %s uses unsupported Xallet kind %q", vertex.ID, vertex.Kind)
		}
	}
	if !found {
		return packagekernel.Graph{}, false, nil
	}
	for _, edge := range edges {
		if !strings.HasPrefix(edge.ID, prefix) {
			continue
		}
		declaredComputer, err := stringAttribute(edge.Attributes, "computerId")
		if err != nil || declaredComputer != computerID {
			return packagekernel.Graph{}, false, fmt.Errorf("edge %s has an invalid Computer identity", edge.ID)
		}
		from, fromFound := knownVertices[edge.From]
		to, toFound := knownVertices[edge.To]
		if !fromFound || !toFound {
			return packagekernel.Graph{}, false, fmt.Errorf("edge %s crosses a Computer boundary", edge.ID)
		}
		var relationship packageprotocol.GraphRelationship
		if err := decodeRecord(edge.Attributes, &relationship); err != nil {
			return packagekernel.Graph{}, false, fmt.Errorf("decode relationship edge %s: %w", edge.ID, err)
		}
		if relationship.From != from || relationship.To != to || edge.Type != Namespace+"/relationship/"+string(relationship.Kind) {
			return packagekernel.Graph{}, false, fmt.Errorf("edge %s does not match its Xallet relationship", edge.ID)
		}
		value.Relationships = append(value.Relationships, relationship)
	}
	sortGraph(&value)
	if err := value.Validate(); err != nil {
		return packagekernel.Graph{}, false, fmt.Errorf("Computer %s semantic graph: %w", computerID, err)
	}
	return value, true, nil
}

func recordAttributes(computerID string, record any) (map[string]any, error) {
	payload, err := json.Marshal(record)
	if err != nil {
		return nil, fmt.Errorf("encode Xallet graph record: %w", err)
	}
	var normalized any
	if err := json.Unmarshal(payload, &normalized); err != nil {
		return nil, fmt.Errorf("normalize Xallet graph record: %w", err)
	}
	return map[string]any{"computerId": computerID, "record": normalized}, nil
}

func decodeRecord(attributes map[string]any, target any) error {
	record, found := attributes["record"]
	if !found {
		return errors.New("record attribute is required")
	}
	payload, err := json.Marshal(record)
	if err != nil {
		return err
	}
	return json.Unmarshal(payload, target)
}

func stringAttribute(attributes map[string]any, key string) (string, error) {
	value, ok := attributes[key].(string)
	if !ok || strings.TrimSpace(value) == "" {
		return "", fmt.Errorf("%s attribute is required", key)
	}
	return value, nil
}

func computerPrefix(computerID string) string {
	return "computer/" + encodeID(computerID) + "/"
}

func encodeID(value string) string {
	return base64.RawURLEncoding.EncodeToString([]byte(value))
}

func sortGraph(value *packagekernel.Graph) {
	sort.Slice(value.Packages, func(i, j int) bool { return value.Packages[i].ID < value.Packages[j].ID })
	sort.Slice(value.Workers, func(i, j int) bool { return value.Workers[i].ID < value.Workers[j].ID })
	sort.Slice(value.Containers, func(i, j int) bool { return value.Containers[i].ID < value.Containers[j].ID })
	sort.Slice(value.Packets, func(i, j int) bool { return value.Packets[i].ID < value.Packets[j].ID })
	sort.Slice(value.Relationships, func(i, j int) bool {
		if value.Relationships[i].From != value.Relationships[j].From {
			return value.Relationships[i].From < value.Relationships[j].From
		}
		if value.Relationships[i].Kind != value.Relationships[j].Kind {
			return value.Relationships[i].Kind < value.Relationships[j].Kind
		}
		return value.Relationships[i].To < value.Relationships[j].To
	})
}
