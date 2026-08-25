package runtime

import (
	"encoding/json"
	"errors"
	"strings"
	"time"

	packagekernel "github.com/akive/xallet/backend/kernel"
	packageprotocol "github.com/akive/xallet/backend/protocol"
)

const browserContextFreshFor = 90 * time.Second

type BrowserBindingStatus string

const (
	BrowserBindingPending  BrowserBindingStatus = "pending"
	BrowserBindingApproved BrowserBindingStatus = "approved"
	BrowserBindingRejected BrowserBindingStatus = "rejected"
	BrowserBindingReleased BrowserBindingStatus = "released"
)

// BrowserBinding is durable state owned by a Pocket Item. It records the
// consented live context selected for a browser-use Item; it contains no
// profile, URL, tab, cookie, token, or filesystem data.
type BrowserBinding struct {
	PocketID         string               `json:"pocketId"`
	ItemID           string               `json:"itemId"`
	ComputerNodeID   string               `json:"computerNodeId"`
	ManagerPackageID string               `json:"managerPackageId"`
	ContextID        string               `json:"contextId"`
	LinkNodeID       string               `json:"linkNodeId"`
	Capabilities     []string             `json:"capabilities"`
	Status           BrowserBindingStatus `json:"status"`
	CreatedAt        time.Time            `json:"createdAt"`
	UpdatedAt        time.Time            `json:"updatedAt"`
	ApprovedAt       *time.Time           `json:"approvedAt,omitempty"`
	RejectedAt       *time.Time           `json:"rejectedAt,omitempty"`
	ReleasedAt       *time.Time           `json:"releasedAt,omitempty"`
}

type BrowserContextCandidate struct {
	ComputerNodeID   string    `json:"computerNodeId"`
	ManagerPackageID string    `json:"managerPackageId"`
	ContextID        string    `json:"contextId"`
	LinkNodeID       string    `json:"linkNodeId"`
	Capabilities     []string  `json:"capabilities"`
	ObservedAt       time.Time `json:"observedAt"`
}

type BrowserBindingSelectionInput struct {
	ComputerNodeID   string `json:"computerNodeId"`
	ManagerPackageID string `json:"managerPackageId"`
	ContextID        string `json:"contextId"`
}

// ItemUseRuntime returns the public, resolver-neutral view of an Item's
// declared uses. Browser context IDs remain runtime targets; their discovery
// and durable binding implementation are deliberately not separate API
// resources.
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
	if item.Uses.Browser != nil {
		use, err := c.browserUseForPocketItem(pocketID, itemID)
		if err != nil {
			return nil, err
		}
		state := PocketItemUseRuntime{Status: "unresolved", Message: "a suitable context must be selected"}
		candidates, candidateErr := c.BrowserContextCandidates(pocketID, itemID)
		if candidateErr != nil {
			return nil, candidateErr
		}
		for _, candidate := range candidates {
			state.Candidates = append(state.Candidates, PocketItemUseTarget{ComputerNodeID: candidate.ComputerNodeID, ManagerPackageID: candidate.ManagerPackageID, ContextID: candidate.ContextID})
		}
		binding, found, bindingErr := c.GetBrowserBinding(pocketID, itemID)
		if bindingErr != nil {
			return nil, bindingErr
		}
		if found {
			state.Selected = &PocketItemUseTarget{ComputerNodeID: binding.ComputerNodeID, ManagerPackageID: binding.ManagerPackageID, ContextID: binding.ContextID}
			switch binding.Status {
			case BrowserBindingPending:
				state.Status, state.Message = string(StatusApprovalRequired), "selected use awaits approval"
			case BrowserBindingApproved:
				if c.BrowserBindingHealthy(binding) {
					state.Status, state.Message = "ready", "selected use is available"
				} else {
					state.Status, state.Message = string(StatusBlocked), "selected use is unavailable"
				}
			case BrowserBindingRejected, BrowserBindingReleased:
				state.Status, state.Message = "unresolved", "a suitable context must be selected"
			}
		}
		_ = use // validates this is a declared browser use before exposing it.
		runtime.Uses["browser"] = state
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

func (c *ControlPlane) BrowserContextCandidates(pocketID, itemID string) ([]BrowserContextCandidate, error) {
	use, err := c.browserUseForPocketItem(pocketID, itemID)
	if err != nil {
		return nil, err
	}
	identity, err := c.store.LocalIdentity()
	if err != nil {
		return nil, err
	}
	// Browser commands are delivered through the Computer's own xalletd inbox.
	// Cross-Computer command transport is intentionally not implied by a binding.
	inventory, err := c.GetHostRuntimeInventory(identity.NodeID)
	if err != nil {
		return nil, err
	}
	now := c.now()
	values := make([]BrowserContextCandidate, 0, len(inventory.Computer.BrowserContexts))
	for _, context := range inventory.Computer.BrowserContexts {
		if !browserContextEligible(inventory.Computer, context, use, now) {
			continue
		}
		values = append(values, BrowserContextCandidate{
			ComputerNodeID: inventory.NodeID, ManagerPackageID: context.ManagerPackageID, ContextID: context.ID,
			LinkNodeID: context.LinkNodeID, Capabilities: append([]string(nil), context.Capabilities...), ObservedAt: context.ObservedAt,
		})
	}
	return values, nil
}

func (c *ControlPlane) SelectBrowserBinding(pocketID, itemID string, input BrowserBindingSelectionInput) (BrowserBinding, error) {
	candidates, err := c.BrowserContextCandidates(pocketID, itemID)
	if err != nil {
		return BrowserBinding{}, err
	}
	input.ComputerNodeID = strings.TrimSpace(input.ComputerNodeID)
	input.ManagerPackageID = strings.TrimSpace(input.ManagerPackageID)
	input.ContextID = strings.TrimSpace(input.ContextID)
	var selected *BrowserContextCandidate
	for index := range candidates {
		candidate := &candidates[index]
		if candidate.ComputerNodeID == input.ComputerNodeID && candidate.ManagerPackageID == input.ManagerPackageID && candidate.ContextID == input.ContextID {
			selected = candidate
			break
		}
	}
	if selected == nil {
		return BrowserBinding{}, errors.New("browser context is not eligible for this Item")
	}
	use, _ := c.browserUseForPocketItem(pocketID, itemID)
	resolution, err := c.resolveBrowserBindingCandidate(pocketID, itemID, *selected, use)
	if err != nil {
		return BrowserBinding{}, err
	}
	now := c.now()
	binding := BrowserBinding{PocketID: pocketID, ItemID: itemID, ComputerNodeID: selected.ComputerNodeID, ManagerPackageID: selected.ManagerPackageID, ContextID: selected.ContextID, LinkNodeID: selected.LinkNodeID, Capabilities: append([]string(nil), use.Capabilities...), Status: BrowserBindingPending, CreatedAt: now, UpdatedAt: now}
	if previous, found, err := c.GetBrowserBinding(pocketID, itemID); err != nil {
		return BrowserBinding{}, err
	} else if found && previous.ContextID == binding.ContextID && previous.ManagerPackageID == binding.ManagerPackageID && previous.ComputerNodeID == binding.ComputerNodeID {
		binding.CreatedAt = previous.CreatedAt
	}
	if err := c.putBrowserBinding(binding); err != nil {
		return BrowserBinding{}, err
	}
	c.auditBrowserBinding("BROWSER_BINDING_SELECTED", binding)
	entity, entityErr := c.GetEntity()
	if entityErr == nil {
		c.audit(entity.ID, "BROWSER_BINDING_RESOLVED", pocketID+":"+itemID, map[string]any{
			"computerNodeId": selected.ComputerNodeID, "managerPackageId": selected.ManagerPackageID,
			"contextId": selected.ContextID, "resolution": resolution,
		})
	}
	return binding, nil
}

func (c *ControlPlane) resolveBrowserBindingCandidate(pocketID, itemID string, candidate BrowserContextCandidate, use PocketBrowserUse) (packagekernel.ResolutionTrail, error) {
	if strings.TrimSpace(candidate.ManagerPackageID) == "" || strings.TrimSpace(candidate.ComputerNodeID) == "" {
		return packagekernel.ResolutionTrail{}, errors.New("browser context is missing its Manager Package or Computer Node")
	}
	capabilities := append([]string{"browser.context"}, use.Capabilities...)
	capabilities = append(capabilities, candidate.Capabilities...)
	trail, err := packagekernel.ResolveCapability(packagekernel.CapabilityResolutionRequest{
		ID: "browser-binding:" + pocketID + ":" + itemID, Capability: "browser.context",
		PackageID: candidate.ManagerPackageID, NodeID: candidate.ComputerNodeID,
	}, []packagekernel.ResolutionCandidate{{
		PackageID: candidate.ManagerPackageID, PackageRoles: []packageprotocol.Role{packageprotocol.RoleManager},
		NodeID: candidate.ComputerNodeID, ManagerPackageID: candidate.ManagerPackageID,
		Capabilities: uniqueSortedStrings(capabilities), Status: "available", Health: "healthy", Trust: "local",
	}})
	if err != nil {
		return packagekernel.ResolutionTrail{}, err
	}
	if trail.Status != packagekernel.ResolutionResolved {
		return packagekernel.ResolutionTrail{}, errors.New("kernel could not resolve browser.context for the selected Manager Package")
	}
	return trail, nil
}

func (c *ControlPlane) DecideBrowserBinding(pocketID, itemID string, approve bool) (BrowserBinding, error) {
	binding, found, err := c.GetBrowserBinding(pocketID, itemID)
	if err != nil || !found {
		if err != nil {
			return BrowserBinding{}, err
		}
		return BrowserBinding{}, errors.New("browser binding not found")
	}
	if binding.Status != BrowserBindingPending {
		return BrowserBinding{}, errors.New("only a pending browser binding can be decided")
	}
	now := c.now()
	if approve {
		candidates, candidateErr := c.BrowserContextCandidates(pocketID, itemID)
		if candidateErr != nil {
			return BrowserBinding{}, candidateErr
		}
		valid := false
		for _, candidate := range candidates {
			if candidate.ContextID == binding.ContextID && candidate.ManagerPackageID == binding.ManagerPackageID && candidate.ComputerNodeID == binding.ComputerNodeID {
				valid = true
				break
			}
		}
		if !valid {
			return BrowserBinding{}, errors.New("browser context is no longer eligible")
		}
		binding.Status, binding.ApprovedAt = BrowserBindingApproved, &now
	} else {
		binding.Status, binding.RejectedAt = BrowserBindingRejected, &now
	}
	binding.UpdatedAt = now
	if err := c.putBrowserBinding(binding); err != nil {
		return BrowserBinding{}, err
	}
	if approve {
		c.auditBrowserBinding("BROWSER_BINDING_APPROVED", binding)
	} else {
		c.auditBrowserBinding("BROWSER_BINDING_REJECTED", binding)
	}
	return binding, nil
}

func (c *ControlPlane) ReleaseBrowserBinding(pocketID, itemID string) error {
	binding, found, err := c.GetBrowserBinding(pocketID, itemID)
	if err != nil || !found {
		if err != nil {
			return err
		}
		return errors.New("browser binding not found")
	}
	now := c.now()
	binding.Status, binding.ReleasedAt, binding.UpdatedAt = BrowserBindingReleased, &now, now
	if err := c.putBrowserBinding(binding); err != nil {
		return err
	}
	c.auditBrowserBinding("BROWSER_BINDING_RELEASED", binding)
	return nil
}

func (c *ControlPlane) GetBrowserBinding(pocketID, itemID string) (BrowserBinding, bool, error) {
	value, found, err := c.browserBindingRepository().GetBrowserBinding(pocketID, itemID)
	if err != nil {
		return BrowserBinding{}, false, err
	}
	return BrowserBinding{PocketID: value.PocketID, ItemID: value.ItemID, ComputerNodeID: value.ComputerNodeID, ManagerPackageID: value.ManagerPackageID, ContextID: value.ContextID, LinkNodeID: value.LinkNodeID, Capabilities: append([]string(nil), value.Capabilities...), Status: BrowserBindingStatus(value.Status), CreatedAt: value.CreatedAt, UpdatedAt: value.UpdatedAt, ApprovedAt: value.ApprovedAt, RejectedAt: value.RejectedAt, ReleasedAt: value.ReleasedAt}, found, nil
}

func (c *ControlPlane) BrowserBindingHealthy(binding BrowserBinding) bool {
	if binding.Status != BrowserBindingApproved {
		return false
	}
	inventory, err := c.GetHostRuntimeInventory(binding.ComputerNodeID)
	if err != nil {
		return false
	}
	use, err := c.browserUseForPocketItem(binding.PocketID, binding.ItemID)
	if err != nil {
		return false
	}
	for _, context := range inventory.Computer.BrowserContexts {
		if context.ID == binding.ContextID && context.LinkNodeID == binding.LinkNodeID && browserContextEligible(inventory.Computer, context, use, c.now()) {
			return true
		}
	}
	return false
}

func (c *ControlPlane) browserUseForPocketItem(pocketID, itemID string) (PocketBrowserUse, error) {
	pocket, ok := c.store.GetPocketRecord(pocketID)
	if !ok {
		return PocketBrowserUse{}, ErrPocketNotFound
	}
	for _, item := range pocket.Items {
		if item.ID == itemID && item.Uses.Browser != nil && item.Kind == PocketItemWorker && item.Source == "xallet.browser-use" {
			return *item.Uses.Browser, nil
		}
	}
	return PocketBrowserUse{}, errors.New("Item does not declare browser use")
}

func browserContextEligible(computer Computer, context ComputerBrowserContext, use PocketBrowserUse, now time.Time) bool {
	if context.Status != "available" || !browserContextObservedFresh(context.ObservedAt, now) || !computerHasBrowserManager(computer, context.ManagerPackageID) {
		return false
	}
	if use.Manager != "" && use.Manager != context.ManagerPackageID {
		return false
	}
	for _, capability := range use.Capabilities {
		if !containsStringValue(context.Capabilities, capability) {
			return false
		}
	}
	return true
}

func (c *ControlPlane) putBrowserBinding(binding BrowserBinding) error {
	return c.browserBindingRepository().PutBrowserBinding(packagekernel.BrowserBindingRecord{PocketID: binding.PocketID, ItemID: binding.ItemID, ComputerNodeID: binding.ComputerNodeID, ManagerPackageID: binding.ManagerPackageID, ContextID: binding.ContextID, LinkNodeID: binding.LinkNodeID, Capabilities: append([]string(nil), binding.Capabilities...), Status: string(binding.Status), CreatedAt: binding.CreatedAt, UpdatedAt: binding.UpdatedAt, ApprovedAt: binding.ApprovedAt, RejectedAt: binding.RejectedAt, ReleasedAt: binding.ReleasedAt})
}

func (c *ControlPlane) auditBrowserBinding(kind string, binding BrowserBinding) {
	entity, err := c.GetEntity()
	if err != nil {
		return
	}
	c.audit(entity.ID, kind, binding.PocketID+":"+binding.ItemID, map[string]any{"computerNodeId": binding.ComputerNodeID, "managerPackageId": binding.ManagerPackageID, "contextId": binding.ContextID, "linkNodeId": binding.LinkNodeID, "status": binding.Status})
}

// Small JSON helpers keep persistence of browser capabilities consistently typed.
func jsonMarshalStringSlice(value []string) (string, error) {
	encoded, err := json.Marshal(value)
	return string(encoded), err
}
func jsonUnmarshalStringSlice(value string, target *[]string) error {
	return json.Unmarshal([]byte(value), target)
}
