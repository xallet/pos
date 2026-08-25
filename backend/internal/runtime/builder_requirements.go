package runtime

import (
	"errors"
	"fmt"
	"regexp"
	"strings"

	packagekernel "github.com/akive/xallet/backend/kernel"
	packageprotocol "github.com/akive/xallet/backend/protocol"
)

var builderRequirementPattern = regexp.MustCompile(`^([a-z][a-z0-9.-]*)(?:(>=|<=|==|=)([0-9][0-9A-Za-z.+-]*))?$`)

func splitBuilderRequirement(value string) (string, string) {
	value = strings.TrimSpace(value)
	for _, operator := range []string{">=", "<=", "==", "="} {
		if index := strings.Index(value, operator); index > 0 {
			return strings.TrimSpace(value[:index]), operator + strings.TrimSpace(value[index+len(operator):])
		}
	}
	return value, ""
}

func normalizePocketBuilderRequirement(input PocketBuilderRequirement) (PocketBuilderRequirement, error) {
	input.Capability = strings.ToLower(strings.TrimSpace(input.Capability))
	input.Version = strings.TrimSpace(input.Version)
	if input.Capability == "" {
		return PocketBuilderRequirement{}, errors.New("builder capability is required")
	}
	if !isPortableBuilderCapability(input.Capability) {
		return PocketBuilderRequirement{}, fmt.Errorf("builder capability %q must begin with runtime., build., oci., or virtualization.", input.Capability)
	}
	match := builderRequirementPattern.FindStringSubmatch(input.Capability + input.Version)
	if match == nil || match[1] != input.Capability {
		return PocketBuilderRequirement{}, fmt.Errorf("invalid builder requirement %q%s", input.Capability, input.Version)
	}
	if input.Version == "=" {
		return PocketBuilderRequirement{}, fmt.Errorf("builder requirement %q has no version", input.Capability)
	}
	return input, nil
}

func isPortableBuilderCapability(capability string) bool {
	for _, prefix := range []string{"runtime.", "build.", "oci.", "virtualization."} {
		if strings.HasPrefix(capability, prefix) {
			return true
		}
	}
	return false
}

// builderRequirementsForCapabilities extracts portable Builder intent from a
// service or Worker capability list. Other service capabilities remain
// workload context; only the Builder namespaces participate in admission.
func builderRequirementsForCapabilities(capabilities []string) ([]PocketBuilderRequirement, error) {
	if len(capabilities) == 0 {
		return nil, nil
	}
	requirements := make([]PocketBuilderRequirement, 0)
	seen := make(map[string]bool)
	for _, value := range capabilities {
		capability, version := splitBuilderRequirement(value)
		capability = strings.ToLower(strings.TrimSpace(capability))
		if !strings.HasPrefix(capability, "runtime.") && !strings.HasPrefix(capability, "build.") {
			continue
		}
		requirement, err := normalizePocketBuilderRequirement(PocketBuilderRequirement{
			Capability: capability,
			Version:    version,
		})
		if err != nil {
			return nil, err
		}
		key := requirement.Capability + requirement.Version
		if !seen[key] {
			requirements = append(requirements, requirement)
			seen[key] = true
		}
	}
	return requirements, nil
}

// packageVersionMatches compares numeric release components. Version command
// output is normalized by extracting its first version-like token, so vendor
// text never becomes portable placement data.
func packageVersionMatches(actual, requirement string) bool {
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
	compare := comparePackageVersions(actual, requirement)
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

func comparePackageVersions(left, right string) int {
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

func (c *ControlPlane) builderRequirementsForPocketItem(pocketID, itemID string) ([]PocketBuilderRequirement, error) {
	pocket, ok := c.store.GetPocketRecord(pocketID)
	if !ok {
		return nil, ErrPocketNotFound
	}
	for _, item := range pocket.Items {
		if item.ID == itemID {
			return append([]PocketBuilderRequirement(nil), item.Uses.Builders...), nil
		}
	}
	return nil, errors.New("Pocket Item not found")
}

// BuilderUseRuntime resolves portable interpreter/compiler/toolchain intent
// against the local Computer. It never returns executable paths.
func (c *ControlPlane) BuilderUseRuntime(pocketID, itemID string) (PocketItemUseRuntime, error) {
	requirements, err := c.builderRequirementsForPocketItem(pocketID, itemID)
	if err != nil {
		return PocketItemUseRuntime{}, err
	}
	return c.BuilderRequirementsRuntime(requirements)
}

// BuilderRequirementsRuntime resolves arbitrary portable requirements against
// the local Computer. Organizers use this before and after installation.
func (c *ControlPlane) BuilderRequirementsRuntime(requirements []PocketBuilderRequirement) (PocketItemUseRuntime, error) {
	state := PocketItemUseRuntime{Status: "ready", Message: "all required Builder Packages are available"}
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
			Message: "Computer inventory is stale; required Builder Packages cannot be resolved",
		}, nil
	}
	for _, requirement := range requirements {
		resolutionCandidates := make([]packagekernel.ResolutionCandidate, 0)
		targetsByPackage := make(map[string]PocketItemUseTarget)
		for _, pkg := range inventory.Computer.Packages {
			if !packageHasRole(pkg, PackageRoleBuilder) || !containsStringValue(pkg.Capabilities, requirement.Capability) || !packageVersionMatches(pkg.Version, requirement.Version) {
				continue
			}
			target := PocketItemUseTarget{
				ComputerNodeID: inventory.NodeID, ManagerPackageID: pkg.InstalledBy, PackageID: pkg.ID,
				Capability: requirement.Capability, Version: pkg.Version,
			}
			state.Candidates = append(state.Candidates, target)
			resolutionCandidates = append(resolutionCandidates, packagekernel.ResolutionCandidate{
				PackageID: pkg.ID, PackageRoles: []packageprotocol.Role{packageprotocol.RoleBuilder},
				NodeID: inventory.NodeID, BuilderPackageID: pkg.ID,
				Capabilities: append([]string(nil), pkg.Capabilities...), Status: pkg.Status, Health: "healthy", Trust: pkg.Ownership,
			})
			targetsByPackage[pkg.ID] = target
		}
		if len(resolutionCandidates) == 0 {
			state.Status = string(StatusBlocked)
			state.Message = "required Builder Package " + requirement.Capability + requirement.Version + " is unavailable"
			continue
		}
		trail, resolveErr := packagekernel.ResolveCapability(packagekernel.CapabilityResolutionRequest{
			ID:         "builder-use:" + inventory.NodeID + ":" + requirement.Capability + requirement.Version,
			Capability: requirement.Capability, NodeID: inventory.NodeID,
		}, resolutionCandidates)
		if resolveErr != nil || trail.Status != packagekernel.ResolutionResolved {
			state.Status = string(StatusBlocked)
			state.Message = "required Builder Package " + requirement.Capability + requirement.Version + " is unavailable"
			continue
		}
		state.Resolutions = append(state.Resolutions, PocketItemUseResolution{Capability: requirement.Capability, Version: requirement.Version, Resolution: trail})
		if target, found := targetsByPackage[trail.SelectedPackageID]; found && state.Selected == nil {
			selected := target
			state.Selected = &selected
		}
	}
	return state, nil
}

// resolveBuilderPackagesForInventory resolves all Builder requirements for a
// specific observed Computer and returns the first selected Builder Package
// for the caller's explanation trail. Every requirement must resolve before
// the Computer is considered eligible.
func resolveBuilderPackagesForInventory(inventory HostRuntimeInventory, requirements []PocketBuilderRequirement) (string, string) {
	if len(requirements) == 0 {
		return "", ""
	}
	if !inventory.Computer.Health.InventoryFresh {
		return "", "Computer inventory is stale; required Builder Packages cannot be resolved"
	}
	selectedPackageID := ""
	for _, requirement := range requirements {
		candidates := make([]packagekernel.ResolutionCandidate, 0)
		for _, pkg := range inventory.Computer.Packages {
			if !packageHasRole(pkg, PackageRoleBuilder) || !containsStringValue(pkg.Capabilities, requirement.Capability) || !packageVersionMatches(pkg.Version, requirement.Version) {
				continue
			}
			candidates = append(candidates, packagekernel.ResolutionCandidate{
				PackageID: pkg.ID, PackageRoles: []packageprotocol.Role{packageprotocol.RoleBuilder},
				NodeID: inventory.NodeID, BuilderPackageID: pkg.ID,
				Capabilities: append([]string(nil), pkg.Capabilities...), Status: pkg.Status, Health: "healthy", Trust: pkg.Ownership,
			})
		}
		trail, err := packagekernel.ResolveCapability(packagekernel.CapabilityResolutionRequest{
			ID:         "builder-placement:" + inventory.NodeID + ":" + requirement.Capability + requirement.Version,
			Capability: requirement.Capability, NodeID: inventory.NodeID,
		}, candidates)
		if err != nil || trail.Status != packagekernel.ResolutionResolved {
			return "", "required Builder Package " + requirement.Capability + requirement.Version + " is unavailable"
		}
		if selectedPackageID == "" {
			selectedPackageID = trail.SelectedPackageID
		}
	}
	return selectedPackageID, ""
}

func (c *ControlPlane) RequiredBuildersAvailable(pocketID, itemID string) (bool, string) {
	requirements, err := c.builderRequirementsForPocketItem(pocketID, itemID)
	if err != nil || len(requirements) == 0 {
		return err == nil, ""
	}
	state, err := c.BuilderRequirementsRuntime(requirements)
	if err != nil {
		return false, err.Error()
	}
	return state.Status == "ready", state.Message
}
