package runtime

import (
	"errors"
	"fmt"
	"regexp"
	"strings"
)

var layerRequirementPattern = regexp.MustCompile(`^([a-z][a-z0-9.-]*)(?:(>=|<=|==|=)([0-9][0-9A-Za-z.+-]*))?$`)

func splitLayerRequirement(value string) (string, string) {
	value = strings.TrimSpace(value)
	for _, operator := range []string{">=", "<=", "==", "="} {
		if index := strings.Index(value, operator); index > 0 {
			return strings.TrimSpace(value[:index]), operator + strings.TrimSpace(value[index+len(operator):])
		}
	}
	return value, ""
}

func normalizePocketLayerRequirement(input PocketLayerRequirement) (PocketLayerRequirement, error) {
	input.Capability = strings.ToLower(strings.TrimSpace(input.Capability))
	input.Version = strings.TrimSpace(input.Version)
	if input.Capability == "" {
		return PocketLayerRequirement{}, errors.New("layer capability is required")
	}
	if !isPortableLayerCapability(input.Capability) {
		return PocketLayerRequirement{}, fmt.Errorf("layer capability %q must begin with runtime., build., oci., or virtualization.", input.Capability)
	}
	match := layerRequirementPattern.FindStringSubmatch(input.Capability + input.Version)
	if match == nil || match[1] != input.Capability {
		return PocketLayerRequirement{}, fmt.Errorf("invalid layer requirement %q%s", input.Capability, input.Version)
	}
	if input.Version == "=" {
		return PocketLayerRequirement{}, fmt.Errorf("layer requirement %q has no version", input.Capability)
	}
	return input, nil
}

func isPortableLayerCapability(capability string) bool {
	for _, prefix := range []string{"runtime.", "build.", "oci.", "virtualization."} {
		if strings.HasPrefix(capability, prefix) {
			return true
		}
	}
	return false
}

// layerVersionMatches compares numeric release components. Version command
// output is normalized by extracting its first version-like token, so vendor
// text never becomes portable placement data.
func layerVersionMatches(actual, requirement string) bool {
	if requirement == "" {
		return true
	}
	operator := "="
	for _, candidate := range []string{">=", "<=", "==", "="} {
		if strings.HasPrefix(requirement, candidate) {
			operator, requirement = candidate, strings.TrimPrefix(requirement, candidate)
			break
		}
	}
	compare := compareLayerVersions(actual, requirement)
	switch operator {
	case ">=":
		return compare >= 0
	case "<=":
		return compare <= 0
	default:
		return compare == 0
	}
}

var firstVersionPattern = regexp.MustCompile(`[0-9]+(?:\.[0-9]+)*`)

func compareLayerVersions(left, right string) int {
	left, right = firstVersionPattern.FindString(left), firstVersionPattern.FindString(right)
	if left == "" || right == "" {
		return -1
	}
	leftParts, rightParts := strings.Split(left, "."), strings.Split(right, ".")
	length := len(leftParts)
	if len(rightParts) > length {
		length = len(rightParts)
	}
	for index := 0; index < length; index++ {
		leftPart, rightPart := 0, 0
		if index < len(leftParts) {
			fmt.Sscanf(leftParts[index], "%d", &leftPart)
		}
		if index < len(rightParts) {
			fmt.Sscanf(rightParts[index], "%d", &rightPart)
		}
		if leftPart < rightPart {
			return -1
		}
		if leftPart > rightPart {
			return 1
		}
	}
	return 0
}

func (c *ControlPlane) layerRequirementsForPocketItem(pocketID, itemID string) ([]PocketLayerRequirement, error) {
	pocket, ok := c.store.GetPocketRecord(pocketID)
	if !ok {
		return nil, ErrPocketNotFound
	}
	for _, item := range pocket.Items {
		if item.ID == itemID {
			return append([]PocketLayerRequirement(nil), item.Uses.Layers...), nil
		}
	}
	return nil, errors.New("Pocket Item not found")
}

// LayerUseRuntime resolves portable interpreter/compiler/toolchain intent
// against the local Computer. It never returns executable paths.
func (c *ControlPlane) LayerUseRuntime(pocketID, itemID string) (PocketItemUseRuntime, error) {
	requirements, err := c.layerRequirementsForPocketItem(pocketID, itemID)
	if err != nil {
		return PocketItemUseRuntime{}, err
	}
	return c.LayerRequirementsRuntime(requirements)
}

// LayerRequirementsRuntime resolves arbitrary portable requirements against
// the local Computer. Organizers use this before and after installation.
func (c *ControlPlane) LayerRequirementsRuntime(requirements []PocketLayerRequirement) (PocketItemUseRuntime, error) {
	state := PocketItemUseRuntime{Status: "ready", Message: "all required Layers are available"}
	if len(requirements) == 0 {
		return state, nil
	}
	identity, err := c.store.LocalIdentity()
	if err != nil {
		return PocketItemUseRuntime{}, err
	}
	inventory, err := c.GetHostRuntimeInventory(identity.NodeID)
	if err != nil {
		return PocketItemUseRuntime{}, err
	}
	if !inventory.Computer.Health.InventoryFresh {
		return PocketItemUseRuntime{
			Status:  string(StatusBlocked),
			Message: "Computer inventory is stale; required Layers cannot be resolved",
		}, nil
	}
	for _, requirement := range requirements {
		found := false
		for _, layer := range inventory.Computer.Layers {
			if !containsStringValue(layer.Capabilities, requirement.Capability) || !layerVersionMatches(layer.Version, requirement.Version) {
				continue
			}
			found = true
			state.Candidates = append(state.Candidates, PocketItemUseTarget{
				ComputerNodeID: inventory.NodeID, ManagerID: layer.ManagerID, LayerID: layer.ID,
				Capability: requirement.Capability, Version: layer.Version,
			})
		}
		if !found {
			state.Status = string(StatusBlocked)
			state.Message = "required Layer " + requirement.Capability + requirement.Version + " is unavailable"
		}
	}
	return state, nil
}

func (c *ControlPlane) RequiredLayersAvailable(pocketID, itemID string) (bool, string) {
	requirements, err := c.layerRequirementsForPocketItem(pocketID, itemID)
	if err != nil || len(requirements) == 0 {
		return err == nil, ""
	}
	state, err := c.LayerRequirementsRuntime(requirements)
	if err != nil {
		return false, err.Error()
	}
	return state.Status == "ready", state.Message
}
