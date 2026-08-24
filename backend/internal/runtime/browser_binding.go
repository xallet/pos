package runtime

import (
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
	"time"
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
	return binding, nil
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
	var binding BrowserBinding
	var capabilities, created, updated string
	var approved, rejected, released sql.NullString
	err := c.db.QueryRow(`SELECT computer_node_id,manager_id,context_id,link_node_id,capabilities,status,created_at,updated_at,approved_at,rejected_at,released_at FROM browser_bindings WHERE pocket_id=? AND item_id=?`, pocketID, itemID).Scan(&binding.ComputerNodeID, &binding.ManagerPackageID, &binding.ContextID, &binding.LinkNodeID, &capabilities, &binding.Status, &created, &updated, &approved, &rejected, &released)
	if errors.Is(err, sql.ErrNoRows) {
		return BrowserBinding{}, false, nil
	}
	if err != nil {
		return BrowserBinding{}, false, err
	}
	binding.PocketID, binding.ItemID = pocketID, itemID
	_ = jsonUnmarshalStringSlice(capabilities, &binding.Capabilities)
	binding.CreatedAt, binding.UpdatedAt = parseTime(created), parseTime(updated)
	if approved.Valid {
		value := parseTime(approved.String)
		binding.ApprovedAt = &value
	}
	if rejected.Valid {
		value := parseTime(rejected.String)
		binding.RejectedAt = &value
	}
	if released.Valid {
		value := parseTime(released.String)
		binding.ReleasedAt = &value
	}
	return binding, true, nil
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
	capabilities := "[]"
	if encoded, err := jsonMarshalStringSlice(binding.Capabilities); err != nil {
		return err
	} else {
		capabilities = encoded
	}
	_, err := c.db.Exec(`INSERT INTO browser_bindings(pocket_id,item_id,computer_node_id,manager_id,context_id,link_node_id,capabilities,status,created_at,updated_at,approved_at,rejected_at,released_at) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?) ON CONFLICT(pocket_id,item_id) DO UPDATE SET computer_node_id=excluded.computer_node_id,manager_id=excluded.manager_id,context_id=excluded.context_id,link_node_id=excluded.link_node_id,capabilities=excluded.capabilities,status=excluded.status,updated_at=excluded.updated_at,approved_at=excluded.approved_at,rejected_at=excluded.rejected_at,released_at=excluded.released_at`, binding.PocketID, binding.ItemID, binding.ComputerNodeID, binding.ManagerPackageID, binding.ContextID, binding.LinkNodeID, capabilities, binding.Status, timeText(binding.CreatedAt), timeText(binding.UpdatedAt), nullableTimeText(binding.ApprovedAt), nullableTimeText(binding.RejectedAt), nullableTimeText(binding.ReleasedAt))
	return err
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
