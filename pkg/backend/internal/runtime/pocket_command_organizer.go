package runtime

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
)

// shellOrganizerID is the built-in Organizer for Pocket-owned, reviewed shell
// commands. It is intentionally an Organizer, never a generic workload
// runner: all commands require an expected verified Builder Package outcome.
const shellOrganizerID = "xallet.shell"

type pocketCommandOrganizerConfiguration struct {
	Commands []pocketCommandOrganizerCommand `json:"commands"`
	Verify   pocketCommandOrganizerVerify    `json:"verify"`
}

type pocketCommandOrganizerCommand struct {
	ID      string                       `json:"id"`
	Package string                       `json:"package,omitempty"`
	Manager string                       `json:"manager,omitempty"`
	Run     map[string]LoadScriptVariant `json:"run"`
}

type pocketCommandOrganizerVerify struct {
	Builders []PocketBuilderRequirement `json:"builders"`
}

func isPocketCommandOrganizer(item PocketItem) bool {
	return strings.TrimSpace(item.Source) == shellOrganizerID
}

func isPocketCommandOrganizerInput(item PocketItemInput) bool {
	return strings.TrimSpace(item.Source) == shellOrganizerID
}

func parsePocketCommandOrganizerConfiguration(raw map[string]any) (pocketCommandOrganizerConfiguration, error) {
	if len(raw) == 0 {
		return pocketCommandOrganizerConfiguration{}, errors.New("configuration is required")
	}
	payload, err := json.Marshal(raw)
	if err != nil {
		return pocketCommandOrganizerConfiguration{}, err
	}
	decoder := json.NewDecoder(strings.NewReader(string(payload)))
	decoder.DisallowUnknownFields()
	var value pocketCommandOrganizerConfiguration
	if err := decoder.Decode(&value); err != nil {
		return pocketCommandOrganizerConfiguration{}, err
	}
	if len(value.Commands) == 0 {
		return pocketCommandOrganizerConfiguration{}, errors.New("configuration.commands requires at least one command")
	}
	if len(value.Verify.Builders) == 0 {
		return pocketCommandOrganizerConfiguration{}, errors.New("configuration.verify.builders requires at least one Builder requirement")
	}
	commandIDs := map[string]bool{}
	for index := range value.Commands {
		command := &value.Commands[index]
		command.ID = strings.TrimSpace(command.ID)
		if command.ID == "" {
			return pocketCommandOrganizerConfiguration{}, errors.New("command id is required")
		}
		if commandIDs[command.ID] {
			return pocketCommandOrganizerConfiguration{}, fmt.Errorf("command id %q is duplicated", command.ID)
		}
		commandIDs[command.ID] = true
		command.Manager = strings.TrimSpace(command.Manager)
		command.Package = strings.TrimSpace(command.Package)
		if command.Manager != "" && !strings.HasPrefix(command.Manager, "manager:") {
			return pocketCommandOrganizerConfiguration{}, fmt.Errorf("command %q manager must be a stable manager: identifier", command.ID)
		}
		if len(command.Run) == 0 {
			return pocketCommandOrganizerConfiguration{}, fmt.Errorf("command %q requires run variants", command.ID)
		}
		for platform, variant := range command.Run {
			if strings.TrimSpace(platform) == "" || strings.TrimSpace(variant.Script) == "" {
				return pocketCommandOrganizerConfiguration{}, fmt.Errorf("command %q has an incomplete run variant", command.ID)
			}
			if !supportedOrganizerShell(variant.Shell) {
				return pocketCommandOrganizerConfiguration{}, fmt.Errorf("command %q uses unsupported shell %q", command.ID, variant.Shell)
			}
		}
	}
	for index := range value.Verify.Builders {
		requirement, err := normalizePocketBuilderRequirement(value.Verify.Builders[index])
		if err != nil {
			return pocketCommandOrganizerConfiguration{}, err
		}
		value.Verify.Builders[index] = requirement
	}
	return value, nil
}

func supportedOrganizerShell(shell LoadTaskShell) bool {
	switch shell {
	case "", LoadShellAuto, LoadShellSH, LoadShellBash, LoadShellZsh, LoadShellPowerShell, LoadShellCMD:
		return true
	default:
		return false
	}
}

func (s *Supervisor) reconcilePocketCommandOrganizer(ctx context.Context, pocket PocketRecord, item PocketItem) error {
	state := pocketOrganizerItemState(pocket, item.ID)
	if item.DesiredStatus == string(StatusStopped) {
		if state.Status == StatusStopped {
			return nil
		}
		state.Status, state.Message, state.UpdatedAt = StatusStopped, "Pocket-owned Organizer commands are retained; no reversal is inferred", s.now()
		_, err := s.store.SetPocketItemOrganizerState(pocket.PocketID, item.ID, state)
		return err
	}
	configuration, err := parsePocketCommandOrganizerConfiguration(item.Configuration)
	if err != nil {
		return s.setPocketOrganizerItemFailure(pocket, item.ID, StatusFailed, "invalid Pocket command Organizer configuration: "+err.Error())
	}
	control := s.store.ControlPlane()
	if control == nil {
		return s.setPocketOrganizerItemFailure(pocket, item.ID, StatusBlocked, "Computer inventory is unavailable")
	}
	identity, err := s.store.LocalIdentity()
	if err != nil {
		return s.setPocketOrganizerItemFailure(pocket, item.ID, StatusBlocked, "local Computer identity is unavailable")
	}
	inventory, err := control.GetHostRuntimeInventory(identity.NodeID)
	if err != nil {
		return s.setPocketOrganizerItemFailure(pocket, item.ID, StatusBlocked, "Computer inventory is unavailable")
	}
	plan, managerIDs, err := pocketCommandOrganizerPlan(pocket.PocketID, item.ID, configuration, inventory.Computer.Packages)
	if err != nil {
		return s.setPocketOrganizerItemFailure(pocket, item.ID, StatusBlocked, err.Error())
	}
	payload, _ := json.Marshal(struct {
		ComputerNodeID string   `json:"computerNodeId"`
		Plan           LoadPlan `json:"plan"`
	}{ComputerNodeID: identity.NodeID, Plan: plan})
	digest := sha256.Sum256(payload)
	fingerprint := hex.EncodeToString(digest[:])
	resolved, resolveErr := control.BuilderRequirementsRuntime(configuration.Verify.Builders)
	if state.Status == StatusRunning && state.Fingerprint == fingerprint && resolveErr == nil && resolved.Status == "ready" {
		return nil
	}
	state.ComputerNodeID = identity.NodeID
	state.ManagerPackageIDs = managerIDs
	if organizerRequiresApproval(pocketOrganizerFromItem(item)) {
		if err := s.requirePocketOrganizerItemApproval(pocket, item.ID, state, fingerprint, "execute"); err != nil {
			return err
		}
		updated, _ := s.store.GetPocketRecord(pocket.PocketID)
		state = pocketOrganizerItemState(updated, item.ID)
		if state.ApprovalStatus != OrganizerApprovalApproved {
			return nil
		}
	}
	adapter := s.scriptTaskAdapterLocked()
	executed, err := ReconcileLoadPlan(ctx, plan, adapter)
	if err != nil || executed.Status != LoadTaskReady {
		message := "run Pocket Organizer commands"
		if err != nil {
			message += ": " + err.Error()
		} else if executed.Message != "" {
			message += ": " + executed.Message
		}
		return s.setPocketOrganizerItemFailure(pocket, item.ID, StatusFailed, message)
	}
	if _, err := control.PublishLocalRuntimeInventoryContext(ctx, s.engineInventory(ctx)); err != nil {
		return s.setPocketOrganizerItemFailure(pocket, item.ID, StatusFailed, "refresh Computer inventory after command execution: "+err.Error())
	}
	resolved, err = control.BuilderRequirementsRuntime(configuration.Verify.Builders)
	if err != nil || resolved.Status != "ready" {
		message := "Pocket Organizer commands completed but required Builder Packages were not verified"
		if err != nil {
			message += ": " + err.Error()
		} else if resolved.Message != "" {
			message += ": " + resolved.Message
		}
		return s.setPocketOrganizerItemFailure(pocket, item.ID, StatusFailed, message)
	}
	state.Status = StatusRunning
	state.Message = "Pocket Organizer commands completed and required Builder Packages are verified"
	state.Fingerprint = fingerprint
	state.ComputerNodeID = identity.NodeID
	state.ManagerPackageIDs = managerIDs
	state.Observation = PocketOrganizerObservation{DesiredCount: len(configuration.Verify.Builders), ReadyCount: len(configuration.Verify.Builders)}
	state.UpdatedAt = s.now()
	if _, err := s.store.SetPocketItemOrganizerState(pocket.PocketID, item.ID, state); err != nil {
		return err
	}
	entity, entityErr := control.GetEntity()
	if entityErr == nil {
		control.audit(entity.ID, "POCKET_ORGANIZER_COMMANDS_EXECUTED", pocket.PocketID, map[string]any{
			"itemId": item.ID, "computerNodeId": identity.NodeID, "managerPackageIds": managerIDs,
			"commandIds": pocketCommandIDs(configuration.Commands), "builders": configuration.Verify.Builders,
		})
	}
	return nil
}

func pocketCommandOrganizerPlan(pocketID, itemID string, configuration pocketCommandOrganizerConfiguration, packages []HostRuntimePackage) (LoadPlan, []string, error) {
	available := map[string]bool{}
	for _, pkg := range packages {
		if packageHasRole(pkg, PackageRoleManager) {
			available[pkg.ID] = true
		}
	}
	tasks := make([]LoadTask, 0, len(configuration.Commands))
	managerIDs := []string{}
	for _, command := range configuration.Commands {
		_, ok := selectLoadScript(LoadTask{Run: command.Run}, currentHostPlatform())
		if !ok {
			return LoadPlan{}, nil, fmt.Errorf("Pocket Organizer command %q has no script for %s", command.ID, currentHostPlatform())
		}
		if command.Manager != "" {
			if !available[command.Manager] {
				return LoadPlan{}, nil, fmt.Errorf("Pocket Organizer command %q requires unavailable Manager %s", command.ID, command.Manager)
			}
			managerIDs = append(managerIDs, command.Manager)
		}
		// The shell is an execution variant of the xallet.shell Organizer. It
		// is deliberately not an observed Manager and is never persisted as
		// a manager dependency.
		tasks = append(tasks, LoadTask{ID: command.ID, Action: LoadTaskShellScript, Package: command.Package, Run: cloneLoadScriptVariants(command.Run), Approval: "approved"})
	}
	managerIDs = uniqueSortedStrings(managerIDs)
	plan := LoadPlan{ID: "organizer-command:" + pocketID + ":" + itemID, Name: itemID, Kind: LoadKindTaskPlan, Desired: "ready", Tasks: tasks}
	if err := plan.Validate(); err != nil {
		return LoadPlan{}, nil, err
	}
	return plan, managerIDs, nil
}

func pocketCommandIDs(commands []pocketCommandOrganizerCommand) []string {
	ids := make([]string, 0, len(commands))
	for _, command := range commands {
		ids = append(ids, command.ID)
	}
	sort.Strings(ids)
	return ids
}
