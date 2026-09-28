package runtime

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"sort"

	ctxgraph "github.com/webong/ctx/graph"
	packagekernel "github.com/xallet/xallet/kernel"
	xalletctx "github.com/xallet/xallet/kernel/ctxgraph"
)

const computerGraphFilename = "computer-graph.ctx.json"

// computerGraphRepository is the narrow CTX seam used by the runtime. The
// semantic graph remains a Xallet Kernel contract; storage, revisions, and
// change cursors come from CTX.
type computerGraphRepository interface {
	Replace(context.Context, string, packagekernel.Graph, xalletctx.ReplaceOptions) (ctxgraph.Commit, error)
	Computer(context.Context, string) (packagekernel.Graph, bool, error)
	Matches(context.Context, string, packagekernel.Graph) (bool, error)
	Snapshot(context.Context) (ctxgraph.Snapshot, error)
	Changes(context.Context, uint64, int) ([]ctxgraph.Change, error)
	Watch(context.Context, uint64, int) (<-chan ctxgraph.Change, error)
	Close() error
}

func openComputerGraphRepository(statePath string) (computerGraphRepository, error) {
	var store ctxgraph.Store
	if statePath == "" {
		store = ctxgraph.NewMemory()
	} else {
		opened, err := ctxgraph.OpenFile(ComputerGraphPath(statePath))
		if err != nil {
			return nil, fmt.Errorf("open CTX Computer graph: %w", err)
		}
		store = opened
	}
	repository, err := xalletctx.New(store)
	if err != nil {
		_ = store.Close()
		return nil, err
	}
	return repository, nil
}

// ComputerGraphPath places CTX graph state beside the selected Xallet state
// file. The graph is a first-class durable substrate, not a SQLite table or a
// repository-local development artifact.
func ComputerGraphPath(statePath string) string {
	if statePath == "" {
		return ""
	}
	return filepath.Join(filepath.Dir(statePath), computerGraphFilename)
}

func (c *ControlPlane) hydrateComputerGraphs(ctx context.Context) error {
	if c == nil || c.computerGraph == nil {
		return nil
	}
	records, err := c.computerInventoryRepository().ListComputerInventories()
	if err != nil {
		return fmt.Errorf("list persisted Computer inventories for CTX hydration: %w", err)
	}
	for _, record := range records {
		var inventory HostRuntimeInventory
		if err := json.Unmarshal(record.Payload, &inventory); err != nil {
			return fmt.Errorf("decode persisted Computer %s for CTX hydration: %w", record.NodeID, err)
		}
		inventory.NodeID = record.NodeID
		inventory.EntityID = record.EntityID
		inventory.ObservedAt = record.ObservedAt
		normalizeRuntimeObservationProvenance(&inventory)
		if err := validateRuntimeComputerGraph(inventory); err != nil {
			return fmt.Errorf("hydrate CTX Computer graph %s: %w", record.NodeID, err)
		}
		desired := kernelGraphFromInventory(inventory)
		matches, err := c.computerGraph.Matches(ctx, record.NodeID, desired)
		if err != nil {
			return fmt.Errorf("compare CTX Computer graph %s: %w", record.NodeID, err)
		}
		if matches {
			continue
		}
		if _, err := c.computerGraph.Replace(ctx, record.NodeID, desired, xalletctx.ReplaceOptions{
			Provenance: ctxgraph.Provenance{Source: "xallet.inventory", Operation: "startup-hydration", At: record.ObservedAt},
		}); err != nil {
			return fmt.Errorf("hydrate CTX Computer graph %s: %w", record.NodeID, err)
		}
	}
	return nil
}

func (c *ControlPlane) replaceComputerGraph(ctx context.Context, inventory HostRuntimeInventory) error {
	if c == nil || c.computerGraph == nil {
		return nil
	}
	desired := kernelGraphFromInventory(inventory)
	matches, err := c.computerGraph.Matches(ctx, inventory.NodeID, desired)
	if err != nil {
		return err
	}
	if matches {
		return nil
	}
	_, err = c.computerGraph.Replace(ctx, inventory.NodeID, desired, xalletctx.ReplaceOptions{
		Provenance: ctxgraph.Provenance{Source: "xallet.inventory", Operation: "observation", At: inventory.ObservedAt},
	})
	return err
}

func (c *ControlPlane) overlayComputerGraph(ctx context.Context, inventory *HostRuntimeInventory) error {
	if c == nil || c.computerGraph == nil || inventory == nil {
		return nil
	}
	graph, found, err := c.computerGraph.Computer(ctx, inventory.NodeID)
	if err != nil {
		return err
	}
	if !found {
		return fmt.Errorf("CTX Computer graph %s is not initialized", inventory.NodeID)
	}

	packages := make(map[string]HostRuntimePackage, len(inventory.Packages))
	for _, current := range inventory.Packages {
		packages[current.ID] = current
	}
	inventory.Packages = make([]HostRuntimePackage, 0, len(graph.Packages))
	for _, semantic := range graph.Packages {
		current := packages[semantic.ID]
		current.ID = semantic.ID
		current.Name = semantic.Name
		current.Version = semantic.Version
		current.Roles = make([]PackageRole, 0, len(semantic.Roles))
		for _, role := range semantic.Roles {
			current.Roles = append(current.Roles, PackageRole(role))
		}
		current.Capabilities = append([]string(nil), semantic.Capabilities...)
		current.Status = semantic.Status
		inventory.Packages = append(inventory.Packages, current)
	}

	workers := make(map[string]HostRuntimeWorker, len(inventory.Workers))
	for _, current := range inventory.Workers {
		workers[current.ID] = current
	}
	inventory.Workers = make([]HostRuntimeWorker, 0, len(graph.Workers))
	for _, semantic := range graph.Workers {
		current := workers[semantic.ID]
		current.ID = semantic.ID
		current.PackageID = semantic.PackageID
		current.BuilderPackageID = semantic.BuilderPackageID
		current.ContainerID = semantic.ContainerID
		current.ManagerPackageID = semantic.ManagerPackageID
		current.Status = semantic.Status
		current.Health = semantic.Health
		current.Ownership = semantic.Ownership
		inventory.Workers = append(inventory.Workers, current)
	}

	containers := make(map[string]HostRuntimeContainer, len(inventory.Containers))
	for _, current := range inventory.Containers {
		containers[current.ID] = current
	}
	inventory.Containers = make([]HostRuntimeContainer, 0, len(graph.Containers))
	for _, semantic := range graph.Containers {
		current := containers[semantic.ID]
		current.ID = semantic.ID
		current.ManagerPackageID = semantic.ManagerPackageID
		current.Status = semantic.Status
		current.Health = semantic.Health
		current.Ownership = semantic.Ownership
		inventory.Containers = append(inventory.Containers, current)
	}

	packets := make(map[string]HostRuntimePacket, len(inventory.Packets))
	for _, current := range inventory.Packets {
		packets[current.ID] = current
	}
	inventory.Packets = make([]HostRuntimePacket, 0, len(graph.Packets))
	for _, semantic := range graph.Packets {
		current := packets[semantic.ID]
		current.ID = semantic.ID
		current.Kind = semantic.Kind
		current.Name = semantic.Name
		current.Status = semantic.Status
		current.Capabilities = append([]string(nil), semantic.Capabilities...)
		inventory.Packets = append(inventory.Packets, current)
	}

	legacyRelations := append([]HostRuntimeRelation(nil), inventory.Relations...)
	relations := make(map[string]HostRuntimeRelation, len(legacyRelations))
	for _, current := range legacyRelations {
		relations[runtimeRelationshipKey(current.From, current.Kind, current.To)] = current
	}
	semanticIDs := make(map[string]struct{}, len(graph.Packages)+len(graph.Workers)+len(graph.Containers)+len(graph.Packets))
	for _, record := range graph.Packages {
		semanticIDs[record.ID] = struct{}{}
	}
	for _, record := range graph.Workers {
		semanticIDs[record.ID] = struct{}{}
	}
	for _, record := range graph.Containers {
		semanticIDs[record.ID] = struct{}{}
	}
	for _, record := range graph.Packets {
		semanticIDs[record.ID] = struct{}{}
	}
	inventory.Relations = make([]HostRuntimeRelation, 0, len(legacyRelations)+len(graph.Relationships))
	// Installation observations and guest Computers are deliberately outside
	// the Kernel Package/Pack/Packet graph. Preserve relationships involving
	// those runtime-only records while CTX remains authoritative for every
	// relationship whose endpoints are semantic graph objects.
	for _, current := range legacyRelations {
		_, fromSemantic := semanticIDs[current.From]
		_, toSemantic := semanticIDs[current.To]
		if !fromSemantic || !toSemantic {
			inventory.Relations = append(inventory.Relations, current)
		}
	}
	for _, semantic := range graph.Relationships {
		key := runtimeRelationshipKey(semantic.From, string(semantic.Kind), semantic.To)
		current := relations[key]
		current.From = semantic.From
		current.To = semantic.To
		current.Kind = string(semantic.Kind)
		inventory.Relations = append(inventory.Relations, current)
	}
	sortRuntimeGraph(inventory)
	return nil
}

func runtimeRelationshipKey(from, kind, to string) string {
	return from + "\x00" + kind + "\x00" + to
}

func sortRuntimeGraph(inventory *HostRuntimeInventory) {
	sort.Slice(inventory.Packages, func(i, j int) bool { return inventory.Packages[i].ID < inventory.Packages[j].ID })
	sort.Slice(inventory.Workers, func(i, j int) bool { return inventory.Workers[i].ID < inventory.Workers[j].ID })
	sort.Slice(inventory.Containers, func(i, j int) bool { return inventory.Containers[i].ID < inventory.Containers[j].ID })
	sort.Slice(inventory.Packets, func(i, j int) bool { return inventory.Packets[i].ID < inventory.Packets[j].ID })
	sort.Slice(inventory.Relations, func(i, j int) bool {
		return runtimeRelationshipKey(inventory.Relations[i].From, inventory.Relations[i].Kind, inventory.Relations[i].To) <
			runtimeRelationshipKey(inventory.Relations[j].From, inventory.Relations[j].Kind, inventory.Relations[j].To)
	})
}

// ComputerGraphSnapshot is the internal revisioned graph boundary used by
// Interface and Transport extensions. It does not confer authorization.
func (c *ControlPlane) ComputerGraphSnapshot(ctx context.Context) (ctxgraph.Snapshot, error) {
	if c == nil || c.computerGraph == nil {
		return ctxgraph.Snapshot{}, errors.New("CTX Computer graph is not configured")
	}
	return c.computerGraph.Snapshot(ctx)
}

// ComputerGraphChanges returns bounded commits after the supplied CTX cursor.
func (c *ControlPlane) ComputerGraphChanges(ctx context.Context, after uint64, limit int) ([]ctxgraph.Change, error) {
	if c == nil || c.computerGraph == nil {
		return nil, errors.New("CTX Computer graph is not configured")
	}
	return c.computerGraph.Changes(ctx, after, limit)
}

// WatchComputerGraph streams resumable graph changes for trusted internal
// consumers. Public authorization remains an Interface responsibility.
func (c *ControlPlane) WatchComputerGraph(ctx context.Context, after uint64, buffer int) (<-chan ctxgraph.Change, error) {
	if c == nil || c.computerGraph == nil {
		return nil, errors.New("CTX Computer graph is not configured")
	}
	return c.computerGraph.Watch(ctx, after, buffer)
}
