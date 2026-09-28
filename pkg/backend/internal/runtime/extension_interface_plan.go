package runtime

import (
	"fmt"
	"net/http"
	"path"
	"strings"
)

// externalInterfacePlan is a fully validated, already-compiled public router
// replacement. Applying it only swaps immutable references, so there is no
// fallible route construction after a composition has been persisted.
type externalInterfacePlan struct {
	base        []InterfacePlugin
	plugins     []InterfacePlugin
	bindings    []interfaceRouteBinding
	externalIDs map[string]struct{}
	router      http.Handler
}

type extensionInterfaceMount struct {
	plugin InterfacePlugin
	prefix string
	routes []InterfaceRoute
}

var reservedInterfacePrefixes = []string{
	"/healthz",
	"/.well-known/xallet-node",
	"/api/peer-gateway",
}

// planExternalExtensionInterfaces reserves the complete public HTTP namespace
// before extension activation. The first interface contribution contract is a
// single normalized subtree mount; more expressive route contracts must add
// their own conflict semantics instead of delegating validation to ServeMux.
func (s *Server) planExternalExtensionInterfaces(external []InterfacePlugin) (*externalInterfacePlan, error) {
	if len(external) == 0 {
		return nil, nil
	}
	s.interfaceMu.Lock()
	defer s.interfaceMu.Unlock()
	base := s.baseInterfacePlugins
	if !s.baseInterfacesCaptured {
		base = append([]InterfacePlugin(nil), s.interfacePlugins...)
	}
	return s.buildExternalExtensionInterfacePlan(base, external)
}

func (s *Server) buildExternalExtensionInterfacePlan(base, external []InterfacePlugin) (*externalInterfacePlan, error) {
	mounts := make([]extensionInterfaceMount, 0, len(external))
	seenIDs := map[string]struct{}{}
	for _, plugin := range external {
		mount, err := s.extensionInterfaceMount(plugin)
		if err != nil {
			return nil, err
		}
		id := mount.plugin.Descriptor().ID
		if _, duplicate := seenIDs[id]; duplicate {
			return nil, fmt.Errorf("HTTP extensions select duplicate interface ID %q", id)
		}
		seenIDs[id] = struct{}{}
		for _, reserved := range reservedInterfacePrefixes {
			if interfacePrefixesOverlap(mount.prefix, reserved) {
				return nil, fmt.Errorf("HTTP extension %s prefix %s overlaps core route %s", id, mount.prefix, reserved)
			}
		}
		for _, prior := range mounts {
			if interfacePrefixesOverlap(mount.prefix, prior.prefix) {
				return nil, fmt.Errorf("HTTP extensions %s and %s select overlapping prefixes %s and %s", prior.plugin.Descriptor().ID, id, prior.prefix, mount.prefix)
			}
		}
		mounts = append(mounts, mount)
	}

	baseBindings := make([]interfaceRouteBinding, 0, len(base))
	baseOwners := make(map[string][]int)
	for _, plugin := range base {
		if plugin == nil {
			continue
		}
		prefix, err := normalizeInterfacePrefix(plugin.Descriptor().Prefix)
		if err != nil {
			return nil, fmt.Errorf("existing interface %s has an invalid prefix: %w", plugin.Descriptor().ID, err)
		}
		baseOwners[prefix] = append(baseOwners[prefix], len(baseBindings))
		baseBindings = append(baseBindings, interfaceRouteBinding{
			plugin: plugin,
			routes: plugin.Routes(serverInterfaceFacade{server: s}),
		})
	}
	replaced := make(map[string]struct{}, len(mounts))
	for _, mount := range mounts {
		for prefix, owners := range baseOwners {
			if !interfacePrefixesOverlap(mount.prefix, prefix) {
				continue
			}
			if mount.prefix == prefix && len(owners) == 1 {
				replaced[prefix] = struct{}{}
				continue
			}
			return nil, fmt.Errorf("HTTP extension %s prefix %s overlaps active interface namespace %s", mount.plugin.Descriptor().ID, mount.prefix, prefix)
		}
	}
	for _, mount := range mounts {
		for _, binding := range baseBindings {
			prefix, _ := normalizeInterfacePrefix(binding.plugin.Descriptor().Prefix)
			if _, replaced := replaced[prefix]; replaced {
				continue
			}
			for _, route := range binding.routes {
				namespace, err := interfaceRouteNamespace(route.Pattern)
				if err != nil {
					return nil, fmt.Errorf("cannot reserve HTTP extension %s against active interface %s route %q: %w", mount.plugin.Descriptor().ID, binding.plugin.Descriptor().ID, route.Pattern, err)
				}
				if interfacePrefixesOverlap(mount.prefix, namespace) {
					return nil, fmt.Errorf("HTTP extension %s prefix %s overlaps active public route %s", mount.plugin.Descriptor().ID, mount.prefix, route.Pattern)
				}
			}
		}
	}

	plugins := make([]InterfacePlugin, 0, len(baseBindings)+len(mounts))
	bindings := make([]interfaceRouteBinding, 0, len(baseBindings)+len(mounts))
	for _, binding := range baseBindings {
		prefix, _ := normalizeInterfacePrefix(binding.plugin.Descriptor().Prefix)
		if _, replace := replaced[prefix]; replace {
			continue
		}
		plugins = append(plugins, binding.plugin)
		bindings = append(bindings, binding)
	}
	externalIDs := make(map[string]struct{}, len(mounts))
	for _, mount := range mounts {
		plugins = append(plugins, mount.plugin)
		bindings = append(bindings, interfaceRouteBinding{plugin: mount.plugin, routes: mount.routes})
		externalIDs[mount.plugin.Descriptor().ID] = struct{}{}
	}
	plan := &externalInterfacePlan{
		base:        append([]InterfacePlugin(nil), base...),
		plugins:     plugins,
		bindings:    bindings,
		externalIDs: externalIDs,
	}
	plan.router = s.buildInterfaceRouterForBindings(plan.bindings, plan.externalIDs)
	return plan, nil
}

func (s *Server) extensionInterfaceMount(plugin InterfacePlugin) (extensionInterfaceMount, error) {
	if plugin == nil {
		return extensionInterfaceMount{}, fmt.Errorf("HTTP extension plugin is required")
	}
	descriptor := plugin.Descriptor()
	if strings.TrimSpace(descriptor.ID) == "" {
		return extensionInterfaceMount{}, fmt.Errorf("HTTP extension requires an interface ID")
	}
	prefix, err := normalizeInterfacePrefix(descriptor.Prefix)
	if err != nil {
		return extensionInterfaceMount{}, fmt.Errorf("HTTP extension %s requires a valid interface prefix: %w", descriptor.ID, err)
	}
	routes := plugin.Routes(serverInterfaceFacade{server: s})
	if len(routes) != 1 || routes[0].Pattern != prefix+"/" || routes[0].Handler == nil {
		return extensionInterfaceMount{}, fmt.Errorf("HTTP extension %s must contribute one subtree route at %s/", descriptor.ID, prefix)
	}
	return extensionInterfaceMount{plugin: plugin, prefix: prefix, routes: routes}, nil
}

func normalizeInterfacePrefix(value string) (string, error) {
	prefix := strings.TrimRight(strings.TrimSpace(value), "/")
	if prefix == "" || prefix == "/" || !strings.HasPrefix(prefix, "/") || path.Clean(prefix) != prefix || strings.ContainsAny(prefix, "?&#%{}\\ \t\r\n") {
		return "", fmt.Errorf("invalid prefix %q", value)
	}
	return prefix, nil
}

func interfacePrefixesOverlap(left, right string) bool {
	if right == "/" {
		return true
	}
	return left == right || strings.HasPrefix(left, right+"/") || strings.HasPrefix(right, left+"/")
}

// interfaceRouteNamespace returns the literal path prefix owned by an active
// ServeMux route. Extension mounts are whole subtrees, so a conservative
// literal-prefix comparison is sufficient and intentionally rejects ambiguous
// routes rather than relying on ServeMux conflict panics.
func interfaceRouteNamespace(pattern string) (string, error) {
	fields := strings.Fields(strings.TrimSpace(pattern))
	if len(fields) == 0 {
		return "", fmt.Errorf("route pattern is empty")
	}
	routePath := fields[len(fields)-1]
	if !strings.HasPrefix(routePath, "/") {
		if index := strings.Index(routePath, "/"); index >= 0 {
			routePath = routePath[index:]
		}
	}
	if !strings.HasPrefix(routePath, "/") {
		return "", fmt.Errorf("route path is not absolute")
	}
	if index := strings.Index(routePath, "{"); index >= 0 {
		routePath = routePath[:index]
	}
	routePath = strings.TrimSuffix(routePath, "/{$}")
	routePath = strings.TrimRight(routePath, "/")
	if routePath == "" {
		return "/", nil
	}
	if path.Clean(routePath) != routePath || strings.ContainsAny(routePath, "?&#%\\ \t\r\n") {
		return "", fmt.Errorf("route path is not a normalized public path")
	}
	return routePath, nil
}

func (s *Server) publishExternalInterfacePlan(plan *externalInterfacePlan) {
	if s == nil || plan == nil {
		return
	}
	s.interfaceMu.Lock()
	defer s.interfaceMu.Unlock()
	if !s.baseInterfacesCaptured {
		s.baseInterfacePlugins = append([]InterfacePlugin(nil), plan.base...)
		s.baseInterfacesCaptured = true
	}
	s.interfacePlugins = append([]InterfacePlugin(nil), plan.plugins...)
	s.externalInterfaceIDs = cloneInterfaceIDSet(plan.externalIDs)
	s.interfaceRouter = plan.router
}

func cloneInterfaceIDSet(values map[string]struct{}) map[string]struct{} {
	cloned := make(map[string]struct{}, len(values))
	for value := range values {
		cloned[value] = struct{}{}
	}
	return cloned
}
