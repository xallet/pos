package runtime

import (
	"errors"
	"strings"
	"time"

	packagekernel "github.com/akive/xallet/backend/kernel"
)

const linkContextFreshFor = 90 * time.Second

type LinkBindingStatus string

const (
	LinkBindingPending  LinkBindingStatus = "pending"
	LinkBindingApproved LinkBindingStatus = "approved"
	LinkBindingRejected LinkBindingStatus = "rejected"
	LinkBindingReleased LinkBindingStatus = "released"
)

// LinkBinding is durable state owned by a Pocket Item. It records the
// consented live context selected for a Link-capable Worker; it contains no
// provider profile, document, tab, cookie, token, or filesystem data.
type LinkBinding struct {
	PocketID       string            `json:"pocketId"`
	ItemID         string            `json:"itemId"`
	ComputerNodeID string            `json:"computerNodeId"`
	PackageID      string            `json:"packageId"`
	ContextID      string            `json:"contextId"`
	LinkNodeID     string            `json:"linkNodeId"`
	Capabilities   []string          `json:"capabilities"`
	Status         LinkBindingStatus `json:"status"`
	CreatedAt      time.Time         `json:"createdAt"`
	UpdatedAt      time.Time         `json:"updatedAt"`
	ApprovedAt     *time.Time        `json:"approvedAt,omitempty"`
	RejectedAt     *time.Time        `json:"rejectedAt,omitempty"`
	ReleasedAt     *time.Time        `json:"releasedAt,omitempty"`
}

type LinkContextCandidate struct {
	ComputerNodeID string    `json:"computerNodeId"`
	PackageID      string    `json:"packageId"`
	ContextID      string    `json:"contextId"`
	LinkNodeID     string    `json:"linkNodeId"`
	Capabilities   []string  `json:"capabilities"`
	ObservedAt     time.Time `json:"observedAt"`
}

type LinkBindingSelectionInput struct {
	ComputerNodeID string `json:"computerNodeId"`
	PackageID      string `json:"packageId"`
	ContextID      string `json:"contextId"`
}

// ItemUseRuntime returns the public, resolver-neutral view of an Item's
// declared uses. Link context IDs remain runtime targets; their discovery and
// durable binding implementation are not separate product resources.
func (c *ControlPlane) ItemUseRuntime(pocketID, itemID string) (*PocketItemRuntime, error) {
	pocket, ok := c.store.GetPocketRecord(pocketID)
	if !ok {
		return nil, ErrPocketNotFound
	}
	var item *PocketItem
	for index := range pocket.Items {
		if pocket.Items[index].ID == itemID {
			item = &pocket.Items[index]
			break
		}
	}
	if item == nil {
		return nil, errors.New("Pocket Item not found")
	}
	runtime := clonePocketItemRuntime(item.Runtime)
	if runtime == nil {
		runtime = &PocketItemRuntime{}
	}
	if runtime.Uses == nil {
		runtime.Uses = map[string]PocketItemUseRuntime{}
	}
	if item.Uses.Link != nil {
		use, err := c.linkUseForPocketItem(pocketID, itemID)
		if err != nil {
			return nil, err
		}
		state := PocketItemUseRuntime{Status: "unresolved", Message: "a suitable Link context must be selected"}
		candidates, candidateErr := c.LinkContextCandidates(pocketID, itemID)
		if candidateErr != nil {
			return nil, candidateErr
		}
		for _, candidate := range candidates {
			state.Candidates = append(state.Candidates, PocketItemUseTarget{ComputerNodeID: candidate.ComputerNodeID, PackageID: candidate.PackageID, ContextID: candidate.ContextID})
		}
		binding, found, bindingErr := c.GetLinkBinding(pocketID, itemID)
		if bindingErr != nil {
			return nil, bindingErr
		}
		if found {
			state.Selected = &PocketItemUseTarget{ComputerNodeID: binding.ComputerNodeID, PackageID: binding.PackageID, ContextID: binding.ContextID}
			switch binding.Status {
			case LinkBindingPending:
				state.Status, state.Message = string(StatusApprovalRequired), "selected use awaits approval"
			case LinkBindingApproved:
				if c.LinkBindingHealthy(binding) {
					state.Status, state.Message = "ready", "selected use is available"
				} else {
					state.Status, state.Message = string(StatusBlocked), "selected use is unavailable"
				}
			case LinkBindingRejected, LinkBindingReleased:
				state.Status, state.Message = "unresolved", "a suitable Link context must be selected"
			}
		}
		_ = use // validates this is a declared Link use before exposing it.
		runtime.Uses["link"] = state
	}
	if len(item.Uses.Builders) > 0 {
		state, err := c.BuilderUseRuntime(pocketID, itemID)
		if err != nil {
			return nil, err
		}
		runtime.Uses["builders"] = state
	}
	if len(runtime.Uses) == 0 && runtime.Container == nil {
		return nil, errors.New("Item has no resolvable uses")
	}
	return runtime, nil
}

func (c *ControlPlane) LinkContextCandidates(pocketID, itemID string) ([]LinkContextCandidate, error) {
	use, err := c.linkUseForPocketItem(pocketID, itemID)
	if err != nil {
		return nil, err
	}
	identity, err := c.store.LocalIdentity()
	if err != nil {
		return nil, err
	}
	// Link commands are delivered through the Computer's own xalletd inbox.
	// Cross-Computer command transport is intentionally not implied by a
	// binding.
	inventory, err := c.GetHostRuntimeInventory(identity.NodeID)
	if err != nil {
		return nil, err
	}
	now := c.now()
	values := make([]LinkContextCandidate, 0, len(inventory.Computer.LinkContexts))
	for _, context := range inventory.Computer.LinkContexts {
		if !linkContextEligible(inventory.Computer, context, use, now) {
			continue
		}
		values = append(values, LinkContextCandidate{
			ComputerNodeID: inventory.NodeID, PackageID: context.PackageID, ContextID: context.ID,
			LinkNodeID: context.LinkNodeID, Capabilities: append([]string(nil), context.Capabilities...), ObservedAt: context.ObservedAt,
		})
	}
	return values, nil
}

func (c *ControlPlane) SelectLinkBinding(pocketID, itemID string, input LinkBindingSelectionInput) (LinkBinding, error) {
	candidates, err := c.LinkContextCandidates(pocketID, itemID)
	if err != nil {
		return LinkBinding{}, err
	}
	input.ComputerNodeID = strings.TrimSpace(input.ComputerNodeID)
	input.PackageID = strings.TrimSpace(input.PackageID)
	input.ContextID = strings.TrimSpace(input.ContextID)
	var selected *LinkContextCandidate
	for index := range candidates {
		candidate := &candidates[index]
		if candidate.ComputerNodeID == input.ComputerNodeID && candidate.PackageID == input.PackageID && candidate.ContextID == input.ContextID {
			selected = candidate
			break
		}
	}
	if selected == nil {
		return LinkBinding{}, errors.New("Link context is not eligible for this Item")
	}
	use, _ := c.linkUseForPocketItem(pocketID, itemID)
	resolution, err := c.resolveLinkBindingCandidate(pocketID, itemID, *selected, use)
	if err != nil {
		return LinkBinding{}, err
	}
	now := c.now()
	binding := LinkBinding{PocketID: pocketID, ItemID: itemID, ComputerNodeID: selected.ComputerNodeID, PackageID: selected.PackageID, ContextID: selected.ContextID, LinkNodeID: selected.LinkNodeID, Capabilities: append([]string(nil), use.Capabilities...), Status: LinkBindingPending, CreatedAt: now, UpdatedAt: now}
	if previous, found, err := c.GetLinkBinding(pocketID, itemID); err != nil {
		return LinkBinding{}, err
	} else if found && previous.ContextID == binding.ContextID && previous.PackageID == binding.PackageID && previous.ComputerNodeID == binding.ComputerNodeID {
		binding.CreatedAt = previous.CreatedAt
	}
	if err := c.putLinkBinding(binding); err != nil {
		return LinkBinding{}, err
	}
	c.auditLinkBinding("LINK_BINDING_SELECTED", binding)
	entity, entityErr := c.GetEntity()
	if entityErr == nil {
		c.audit(entity.ID, "LINK_BINDING_RESOLVED", pocketID+":"+itemID, map[string]any{
			"computerNodeId": selected.ComputerNodeID, "packageId": selected.PackageID,
			"contextId": selected.ContextID, "resolution": resolution,
		})
	}
	return binding, nil
}

func (c *ControlPlane) resolveLinkBindingCandidate(pocketID, itemID string, candidate LinkContextCandidate, use PocketLinkUse) (packagekernel.ResolutionTrail, error) {
	if strings.TrimSpace(candidate.PackageID) == "" || strings.TrimSpace(candidate.ComputerNodeID) == "" {
		return packagekernel.ResolutionTrail{}, errors.New("Link context is missing its Package or Computer Node")
	}
	capabilities := append([]string{"link.context"}, use.Capabilities...)
	capabilities = append(capabilities, candidate.Capabilities...)
	trail, err := packagekernel.ResolveCapability(packagekernel.CapabilityResolutionRequest{
		ID: "link-binding:" + pocketID + ":" + itemID, Capability: "link.context",
		PackageID: candidate.PackageID, NodeID: candidate.ComputerNodeID,
	}, []packagekernel.ResolutionCandidate{{
		PackageID: candidate.PackageID, NodeID: candidate.ComputerNodeID,
		Capabilities: uniqueSortedStrings(capabilities), Status: "available", Health: "healthy", Trust: "local",
	}})
	if err != nil {
		return packagekernel.ResolutionTrail{}, err
	}
	if trail.Status != packagekernel.ResolutionResolved {
		return packagekernel.ResolutionTrail{}, errors.New("kernel could not resolve link.context for the selected Package")
	}
	return trail, nil
}

func (c *ControlPlane) DecideLinkBinding(pocketID, itemID string, approve bool) (LinkBinding, error) {
	binding, found, err := c.GetLinkBinding(pocketID, itemID)
	if err != nil || !found {
		if err != nil {
			return LinkBinding{}, err
		}
		return LinkBinding{}, errors.New("Link binding not found")
	}
	if binding.Status != LinkBindingPending {
		return LinkBinding{}, errors.New("only a pending Link binding can be decided")
	}
	now := c.now()
	if approve {
		candidates, candidateErr := c.LinkContextCandidates(pocketID, itemID)
		if candidateErr != nil {
			return LinkBinding{}, candidateErr
		}
		valid := false
		for _, candidate := range candidates {
			if candidate.ContextID == binding.ContextID && candidate.PackageID == binding.PackageID && candidate.ComputerNodeID == binding.ComputerNodeID {
				valid = true
				break
			}
		}
		if !valid {
			return LinkBinding{}, errors.New("Link context is no longer eligible")
		}
		binding.Status, binding.ApprovedAt = LinkBindingApproved, &now
	} else {
		binding.Status, binding.RejectedAt = LinkBindingRejected, &now
	}
	binding.UpdatedAt = now
	if err := c.putLinkBinding(binding); err != nil {
		return LinkBinding{}, err
	}
	if approve {
		c.auditLinkBinding("LINK_BINDING_APPROVED", binding)
	} else {
		c.auditLinkBinding("LINK_BINDING_REJECTED", binding)
	}
	return binding, nil
}

func (c *ControlPlane) ReleaseLinkBinding(pocketID, itemID string) error {
	binding, found, err := c.GetLinkBinding(pocketID, itemID)
	if err != nil || !found {
		if err != nil {
			return err
		}
		return errors.New("Link binding not found")
	}
	now := c.now()
	binding.Status, binding.ReleasedAt, binding.UpdatedAt = LinkBindingReleased, &now, now
	if err := c.putLinkBinding(binding); err != nil {
		return err
	}
	c.auditLinkBinding("LINK_BINDING_RELEASED", binding)
	return nil
}

func (c *ControlPlane) GetLinkBinding(pocketID, itemID string) (LinkBinding, bool, error) {
	value, found, err := c.linkBindingRepository().GetLinkBinding(pocketID, itemID)
	if err != nil {
		return LinkBinding{}, false, err
	}
	return LinkBinding{PocketID: value.PocketID, ItemID: value.ItemID, ComputerNodeID: value.ComputerNodeID, PackageID: value.PackageID, ContextID: value.ContextID, LinkNodeID: value.LinkNodeID, Capabilities: append([]string(nil), value.Capabilities...), Status: LinkBindingStatus(value.Status), CreatedAt: value.CreatedAt, UpdatedAt: value.UpdatedAt, ApprovedAt: value.ApprovedAt, RejectedAt: value.RejectedAt, ReleasedAt: value.ReleasedAt}, found, nil
}

func (c *ControlPlane) LinkBindingHealthy(binding LinkBinding) bool {
	if binding.Status != LinkBindingApproved {
		return false
	}
	inventory, err := c.GetHostRuntimeInventory(binding.ComputerNodeID)
	if err != nil {
		return false
	}
	use, err := c.linkUseForPocketItem(binding.PocketID, binding.ItemID)
	if err != nil {
		return false
	}
	for _, context := range inventory.Computer.LinkContexts {
		if context.ID == binding.ContextID && context.LinkNodeID == binding.LinkNodeID && linkContextEligible(inventory.Computer, context, use, c.now()) {
			return true
		}
	}
	return false
}

func (c *ControlPlane) linkUseForPocketItem(pocketID, itemID string) (PocketLinkUse, error) {
	pocket, ok := c.store.GetPocketRecord(pocketID)
	if !ok {
		return PocketLinkUse{}, ErrPocketNotFound
	}
	for _, item := range pocket.Items {
		if item.ID == itemID && item.Uses.Link != nil && item.Kind == PocketItemWorker {
			return *item.Uses.Link, nil
		}
	}
	return PocketLinkUse{}, errors.New("Item does not declare Link use")
}

func linkContextEligible(computer Computer, context ComputerLinkContext, use PocketLinkUse, now time.Time) bool {
	if context.Status != "available" || !linkContextObservedFresh(context.ObservedAt, now) || !computerHasPackage(computer, context.PackageID) {
		return false
	}
	if use.PackageID != "" && use.PackageID != context.PackageID {
		return false
	}
	for _, capability := range use.Capabilities {
		if !containsStringValue(context.Capabilities, capability) {
			return false
		}
	}
	return true
}

func (c *ControlPlane) putLinkBinding(binding LinkBinding) error {
	return c.linkBindingRepository().PutLinkBinding(packagekernel.LinkBindingRecord{PocketID: binding.PocketID, ItemID: binding.ItemID, ComputerNodeID: binding.ComputerNodeID, PackageID: binding.PackageID, ContextID: binding.ContextID, LinkNodeID: binding.LinkNodeID, Capabilities: append([]string(nil), binding.Capabilities...), Status: string(binding.Status), CreatedAt: binding.CreatedAt, UpdatedAt: binding.UpdatedAt, ApprovedAt: binding.ApprovedAt, RejectedAt: binding.RejectedAt, ReleasedAt: binding.ReleasedAt})
}

func (c *ControlPlane) auditLinkBinding(kind string, binding LinkBinding) {
	entity, err := c.GetEntity()
	if err != nil {
		return
	}
	c.audit(entity.ID, kind, binding.PocketID+":"+binding.ItemID, map[string]any{"computerNodeId": binding.ComputerNodeID, "packageId": binding.PackageID, "contextId": binding.ContextID, "linkNodeId": binding.LinkNodeID, "status": binding.Status})
}
