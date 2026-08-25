package installerprobe

import (
	"strings"

	installerprotocol "github.com/akive/xallet/backend/protocol/installer"
)

// BuilderRecipesFor returns trusted provider-neutral installation hints for a
// Builder capability. The selected Installer Manager Package owns whether and
// how a recipe is executed; this catalogue contains no command invocation.
func BuilderRecipesFor(capability string) []installerprotocol.BuilderRecipe {
	capability = strings.ToLower(strings.TrimSpace(capability))
	all := []installerprotocol.BuilderRecipe{
		{Capability: "runtime.python", Manager: "homebrew", Package: "python@3.12", Binary: "python3"},
		{Capability: "runtime.python", Manager: "apt", Package: "python3", Binary: "python3"},
		{Capability: "runtime.python", Manager: "winget", Package: "Python.Python.3.12", Binary: "python"},
		{Capability: "runtime.php", Manager: "homebrew", Package: "php", Binary: "php"},
		{Capability: "runtime.php", Manager: "apt", Package: "php-cli", Binary: "php"},
		{Capability: "runtime.php", Manager: "winget", Package: "PHP.PHP", Binary: "php"},
		{Capability: "runtime.perl", Manager: "homebrew", Package: "perl", Binary: "perl"},
		{Capability: "runtime.perl", Manager: "apt", Package: "perl", Binary: "perl"},
		{Capability: "runtime.node", Manager: "homebrew", Package: "node", Binary: "node"},
		{Capability: "runtime.node", Manager: "apt", Package: "nodejs", Binary: "node"},
		{Capability: "runtime.node", Manager: "winget", Package: "OpenJS.NodeJS", Binary: "node"},
		{Capability: "runtime.ruby", Manager: "homebrew", Package: "ruby", Binary: "ruby"},
		{Capability: "runtime.ruby", Manager: "apt", Package: "ruby", Binary: "ruby"},
		{Capability: "runtime.java", Manager: "homebrew", Package: "openjdk", Binary: "java"},
		{Capability: "runtime.java", Manager: "apt", Package: "default-jre", Binary: "java"},
		{Capability: "runtime.java", Manager: "winget", Package: "EclipseAdoptium.Temurin.21.JRE", Binary: "java"},
		{Capability: "runtime.go", Manager: "homebrew", Package: "go", Binary: "go"},
		{Capability: "runtime.go", Manager: "apt", Package: "golang-go", Binary: "go"},
		{Capability: "runtime.go", Manager: "winget", Package: "GoLang.Go", Binary: "go"},
		{Capability: "build.go", Manager: "homebrew", Package: "go", Binary: "go"},
		{Capability: "build.go", Manager: "apt", Package: "golang-go", Binary: "go"},
		{Capability: "build.go", Manager: "winget", Package: "GoLang.Go", Binary: "go"},
		{Capability: "build.c", Manager: "homebrew", Package: "gcc", Binary: "gcc"},
		{Capability: "build.c", Manager: "apt", Package: "build-essential", Binary: "gcc"},
		{Capability: "build.cpp", Manager: "homebrew", Package: "gcc", Binary: "g++"},
		{Capability: "build.cpp", Manager: "apt", Package: "build-essential", Binary: "g++"},
		{Capability: "runtime.rust", Manager: "homebrew", Package: "rust", Binary: "rustc"},
		{Capability: "runtime.rust", Manager: "apt", Package: "rustc", Binary: "rustc"},
		{Capability: "build.rust", Manager: "homebrew", Package: "rust", Binary: "rustc"},
		{Capability: "build.rust", Manager: "apt", Package: "rustc", Binary: "rustc"},
	}
	result := make([]installerprotocol.BuilderRecipe, 0, len(all))
	for _, recipe := range all {
		if recipe.Capability == capability {
			result = append(result, recipe)
		}
	}
	return result
}
