// Command xallet-package-boundary-check enforces the dependency rules for
// independently built Package projects. It is intentionally a small static
// check so it can run in development and CI without a database or daemon.
package main

import (
	"flag"
	"fmt"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
)

const modulePrefix = "github.com/xallet/xallet/"

var forbiddenDatabaseImports = []string{
	"database/sql",
	"modernc.org/sqlite",
	"github.com/mattn/go-sqlite3",
	"github.com/jmoiron/sqlx",
	"gorm.io/",
	"entgo.io/",
}

func main() {
	root := flag.String("root", ".", "repository root")
	flag.Parse()
	violations, err := checkPackageBoundaries(*root)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	if len(violations) > 0 {
		for _, violation := range violations {
			fmt.Fprintln(os.Stderr, violation)
		}
		os.Exit(1)
	}
	fmt.Println("Package boundary check passed")
}

func checkPackageBoundaries(repositoryRoot string) ([]string, error) {
	backendRoot, err := backendModuleRoot(repositoryRoot)
	if err != nil {
		return nil, err
	}

	roots, err := packageRoots(backendRoot)
	if err != nil {
		return nil, err
	}
	violations := []string{}
	for _, root := range roots {
		rootViolations, err := checkPackageRoot(root, backendRoot)
		if err != nil {
			return nil, err
		}
		violations = append(violations, rootViolations...)
	}
	commandViolations, err := checkCommandBoundaries(backendRoot)
	if err != nil {
		return nil, err
	}
	violations = append(violations, commandViolations...)
	sdkViolations, err := checkSDKBoundaries(backendRoot)
	if err != nil {
		return nil, err
	}
	violations = append(violations, sdkViolations...)
	artifactViolations, err := checkPackageArtifacts(repositoryRoot, backendRoot)
	if err != nil {
		return nil, err
	}
	violations = append(violations, artifactViolations...)
	sort.Strings(violations)
	return violations, nil
}

func backendModuleRoot(repositoryRoot string) (string, error) {
	candidates := []string{
		filepath.Join(repositoryRoot, "pkg", "backend"),
		repositoryRoot,
	}
	for _, candidate := range candidates {
		goModPath := filepath.Join(candidate, "go.mod")
		payload, err := os.ReadFile(goModPath)
		if os.IsNotExist(err) {
			continue
		}
		if err != nil {
			return "", fmt.Errorf("read backend module %s: %w", goModPath, err)
		}
		for _, line := range strings.Split(string(payload), "\n") {
			if strings.TrimSpace(line) == "module github.com/xallet/xallet" {
				return candidate, nil
			}
		}
	}
	return "", fmt.Errorf(
		"github.com/xallet/xallet module not found at %s or %s",
		filepath.Join(repositoryRoot, "pkg", "backend"),
		repositoryRoot,
	)
}

// checkPackageArtifacts keeps the registry's independently built Package
// contract honest. Every registry manifest must name a driver executable, and
// that executable must delegate to a scoped implementation with tests. Many
// declarative Package definitions may intentionally share one driver.
func checkPackageArtifacts(repositoryRoot, backendRoot string) ([]string, error) {
	manifestRoot := filepath.Join(repositoryRoot, "infra", "registry", "plugins")
	entries, err := os.ReadDir(manifestRoot)
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read Package manifests: %w", err)
	}

	violations := []string{}
	manifestIDs := map[string]string{}
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".xallet.yaml") {
			continue
		}
		manifestPath := filepath.Join(manifestRoot, entry.Name())
		id, executable, driver, err := readPackageManifest(manifestPath)
		if err != nil {
			return nil, err
		}
		display := filepath.ToSlash(filepath.Join("infra", "registry", "plugins", entry.Name()))
		if id == "" {
			violations = append(violations, fmt.Sprintf("%s: Package manifest is missing id", display))
			continue
		}
		if previous, exists := manifestIDs[id]; exists {
			violations = append(violations, fmt.Sprintf("%s: duplicate Package manifest id %q (already declared by %s)", display, id, previous))
		} else {
			manifestIDs[id] = display
		}
		if executable == "" {
			violations = append(violations, fmt.Sprintf("%s: Package manifest is missing executable", display))
			continue
		}

		executablePath := filepath.ToSlash(strings.TrimSpace(executable))
		const executablePrefix = "dist/packages/"
		if !strings.HasPrefix(executablePath, executablePrefix) {
			violations = append(violations, fmt.Sprintf("%s: executable %q must be under dist/packages", display, executable))
			continue
		}
		command := strings.TrimPrefix(executablePath, executablePrefix)
		command = strings.TrimSuffix(command, ".exe")
		if command == "" || strings.Contains(command, "/") || !strings.HasPrefix(command, "xallet-package-") {
			violations = append(violations, fmt.Sprintf("%s: executable %q is not a registry Package command", display, executable))
			continue
		}
		mainPath := filepath.Join(backendRoot, "cmd", command, "main.go")
		if _, err := os.Stat(mainPath); err != nil {
			if os.IsNotExist(err) {
				violations = append(violations, fmt.Sprintf("%s: executable %q has no command source %s", display, executable, displayPath(mainPath, backendRoot)))
				continue
			}
			return nil, fmt.Errorf("stat Package command %s: %w", mainPath, err)
		}
		imports, err := goImports(mainPath)
		if err != nil {
			return nil, err
		}
		expectedImplementation := packageManifestName(id)
		if strings.TrimSpace(driver) != "" {
			expectedImplementation = packageManifestName(driver)
		}
		implementation := packageImplementationImport(imports, expectedImplementation)
		if implementation == "" {
			violations = append(violations, fmt.Sprintf("%s: driver command %q does not import scoped implementation %q for Package %q", display, command, expectedImplementation, id))
			continue
		}
		implementationRoot := filepath.Join(backendRoot, filepath.FromSlash(strings.TrimPrefix(implementation, modulePrefix)))
		if !hasGoTests(implementationRoot) {
			violations = append(violations, fmt.Sprintf("%s: scoped implementation %q has no Go tests", display, implementation))
		}
	}

	return violations, nil
}

func readPackageManifest(path string) (string, string, string, error) {
	payload, err := os.ReadFile(path)
	if err != nil {
		return "", "", "", fmt.Errorf("read Package manifest %s: %w", path, err)
	}
	var id, executable, driver string
	for _, line := range strings.Split(string(payload), "\n") {
		line = strings.TrimSpace(line)
		switch {
		case strings.HasPrefix(line, "id:"):
			id = manifestScalar(strings.TrimSpace(strings.TrimPrefix(line, "id:")))
		case strings.HasPrefix(line, "executable:"):
			executable = manifestScalar(strings.TrimSpace(strings.TrimPrefix(line, "executable:")))
		case strings.HasPrefix(line, "driver:"):
			driver = manifestScalar(strings.TrimSpace(strings.TrimPrefix(line, "driver:")))
		}
	}
	return id, executable, driver, nil
}

func manifestScalar(value string) string {
	if comment := strings.Index(value, " #"); comment >= 0 {
		value = value[:comment]
	}
	return strings.Trim(strings.TrimSpace(value), "\"'")
}

func packageManifestName(id string) string {
	if slash := strings.LastIndex(id, "/"); slash >= 0 {
		return id[slash+1:]
	}
	return id
}

func packageImplementationImport(imports []string, expectedName string) string {
	for _, importPath := range imports {
		if !strings.HasPrefix(importPath, modulePrefix+"components/") && !strings.HasPrefix(importPath, modulePrefix+"interfaces/") {
			continue
		}
		if packageManifestName(importPath) == expectedName {
			return importPath
		}
	}
	return ""
}

func hasGoTests(root string) bool {
	entries, err := os.ReadDir(root)
	if err != nil {
		return false
	}
	for _, entry := range entries {
		if !entry.IsDir() && strings.HasSuffix(entry.Name(), "_test.go") {
			return true
		}
	}
	return false
}

func checkSDKBoundaries(backendRoot string) ([]string, error) {
	sdkRoot := filepath.Join(backendRoot, "sdk")
	if _, err := os.Stat(sdkRoot); os.IsNotExist(err) {
		return nil, nil
	}
	violations := []string{}
	err := filepath.WalkDir(sdkRoot, func(path string, entry os.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if entry.IsDir() {
			if entry.Name() == ".git" || entry.Name() == "vendor" || entry.Name() == "node_modules" {
				return filepath.SkipDir
			}
			return nil
		}
		if !isGoSource(path) {
			return nil
		}
		imports, err := goImports(path)
		if err != nil {
			return err
		}
		for _, importPath := range imports {
			switch {
			case strings.HasPrefix(importPath, modulePrefix+"internal/"):
				violations = append(violations, fmt.Sprintf("%s: public SDK imports private backend path %q", displayPath(path, backendRoot), importPath))
			case importPath == modulePrefix+"kernel" || strings.HasPrefix(importPath, modulePrefix+"kernel/"):
				violations = append(violations, fmt.Sprintf("%s: public SDK imports kernel implementation %q", displayPath(path, backendRoot), importPath))
			case strings.HasPrefix(importPath, modulePrefix+"components/"):
				violations = append(violations, fmt.Sprintf("%s: public SDK imports Package implementation %q", displayPath(path, backendRoot), importPath))
			case isForbiddenDatabaseImport(importPath):
				violations = append(violations, fmt.Sprintf("%s: public SDK imports direct database dependency %q", displayPath(path, backendRoot), importPath))
			}
		}
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("check public SDK boundaries: %w", err)
	}
	return violations, nil
}

func checkCommandBoundaries(backendRoot string) ([]string, error) {
	commandsRoot := filepath.Join(backendRoot, "cmd")
	if _, err := os.Stat(commandsRoot); os.IsNotExist(err) {
		return nil, nil
	}
	violations := []string{}
	err := filepath.WalkDir(commandsRoot, func(path string, entry os.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if entry.IsDir() {
			if entry.Name() == ".git" || entry.Name() == "vendor" || entry.Name() == "node_modules" {
				return filepath.SkipDir
			}
			return nil
		}
		if !isGoSource(path) {
			return nil
		}
		imports, err := goImports(path)
		if err != nil {
			return err
		}
		for _, importPath := range imports {
			if isXalletdCommand(path, backendRoot) && strings.HasPrefix(importPath, modulePrefix+"components/") {
				violations = append(violations, fmt.Sprintf(
					"%s: xalletd imports Package implementation %q; activate it through the registry and Package protocol",
					displayPath(path, backendRoot), importPath,
				))
				continue
			}
			if isPrivateComponentImplementationImport(importPath) {
				violations = append(violations, fmt.Sprintf(
					"%s: command imports a component implementation path %q; use the component's public Package facade",
					displayPath(path, backendRoot), importPath,
				))
			}
		}
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("check command boundaries: %w", err)
	}
	return violations, nil
}

func isXalletdCommand(path, backendRoot string) bool {
	relative, err := filepath.Rel(backendRoot, path)
	if err != nil {
		return false
	}
	parts := strings.Split(filepath.ToSlash(relative), "/")
	return len(parts) == 3 && parts[0] == "cmd" && parts[1] == "xalletd" && strings.HasSuffix(parts[2], ".go")
}

func packageRoots(backendRoot string) ([]string, error) {
	roots := []string{}
	commandRoots, err := filepath.Glob(filepath.Join(backendRoot, "cmd", "xallet-package-*"))
	if err != nil {
		return nil, err
	}
	roots = append(roots, commandRoots...)
	componentsRoot := filepath.Join(backendRoot, "components")
	entries, err := os.ReadDir(componentsRoot)
	if err != nil {
		return nil, fmt.Errorf("read components directory: %w", err)
	}
	for _, category := range entries {
		if !category.IsDir() {
			continue
		}
		categoryRoot := filepath.Join(componentsRoot, category.Name())
		packages, err := os.ReadDir(categoryRoot)
		if err != nil {
			return nil, fmt.Errorf("read component category %s: %w", category.Name(), err)
		}
		for _, component := range packages {
			if component.IsDir() && !(category.Name() == "workers" && component.Name() == "database-migrator") {
				roots = append(roots, filepath.Join(categoryRoot, component.Name()))
			}
		}
	}
	sort.Strings(roots)
	return roots, nil
}

func checkPackageRoot(root, backendRoot string) ([]string, error) {
	violations := []string{}
	err := filepath.WalkDir(root, func(path string, entry os.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if entry.IsDir() {
			if entry.Name() == ".git" || entry.Name() == "vendor" || entry.Name() == "node_modules" {
				return filepath.SkipDir
			}
			return nil
		}
		if isGoSource(path) {
			imports, err := goImports(path)
			if err != nil {
				return err
			}
			for _, importPath := range imports {
				if strings.HasPrefix(importPath, modulePrefix+"internal/") {
					violations = append(violations, fmt.Sprintf("%s: Package imports private backend path %q", displayPath(path, backendRoot), importPath))
				}
				if importPath == modulePrefix+"kernel" || strings.HasPrefix(importPath, modulePrefix+"kernel/") {
					violations = append(violations, fmt.Sprintf("%s: Package imports kernel implementation %q", displayPath(path, backendRoot), importPath))
				}
				if isForbiddenDatabaseImport(importPath) {
					violations = append(violations, fmt.Sprintf("%s: Package imports direct database dependency %q; use the state/observation protocol", displayPath(path, backendRoot), importPath))
				}
				if isForeignComponentImport(importPath, root, backendRoot) {
					violations = append(violations, fmt.Sprintf("%s: Package imports another component's implementation path %q; promote shared code to a public SDK", displayPath(path, backendRoot), importPath))
				}
			}
		}
		if isNonGoSource(path) {
			payload, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			if bytesContainForbiddenDatabaseImport(string(payload)) {
				violations = append(violations, fmt.Sprintf("%s: Package contains a direct database dependency; use the state/observation protocol", displayPath(path, backendRoot)))
			}
		}
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("check Package boundary %s: %w", root, err)
	}
	return violations, nil
}

func goImports(path string) ([]string, error) {
	file, err := parser.ParseFile(token.NewFileSet(), path, nil, parser.ImportsOnly)
	if err != nil {
		return nil, fmt.Errorf("parse imports in %s: %w", path, err)
	}
	imports := make([]string, 0, len(file.Imports))
	for _, spec := range file.Imports {
		value, err := strconv.Unquote(spec.Path.Value)
		if err != nil {
			return nil, fmt.Errorf("read import in %s: %w", path, err)
		}
		imports = append(imports, value)
	}
	return imports, nil
}

func isGoSource(path string) bool {
	return strings.HasSuffix(path, ".go")
}

func isNonGoSource(path string) bool {
	switch filepath.Ext(path) {
	case ".php", ".ts", ".tsx", ".js", ".jsx", ".mjs", ".cjs":
		return true
	default:
		return false
	}
}

func isForbiddenDatabaseImport(importPath string) bool {
	for _, forbidden := range forbiddenDatabaseImports {
		if importPath == forbidden || strings.HasPrefix(importPath, forbidden) {
			return true
		}
	}
	return false
}

func bytesContainForbiddenDatabaseImport(payload string) bool {
	for _, forbidden := range []string{"illuminate/database", "database/sql", "modernc.org/sqlite", "better-sqlite3", "sqlite3"} {
		if strings.Contains(payload, forbidden) {
			return true
		}
	}
	return false
}

func isForeignComponentImport(importPath, packageRoot, backendRoot string) bool {
	if !strings.HasPrefix(importPath, modulePrefix+"components/") {
		return false
	}
	relative, err := filepath.Rel(backendRoot, packageRoot)
	if err != nil {
		return false
	}
	if !strings.HasPrefix(filepath.ToSlash(relative), "components/") {
		return false
	}
	ownRoot := modulePrefix + filepath.ToSlash(relative)
	return importPath != ownRoot && !strings.HasPrefix(importPath, ownRoot+"/")
}

func isPrivateComponentImplementationImport(importPath string) bool {
	if !strings.HasPrefix(importPath, modulePrefix+"components/") {
		return false
	}
	remainder := strings.TrimPrefix(importPath, modulePrefix+"components/")
	parts := strings.Split(remainder, "/")
	// Commands may import a component's package root. Any deeper component
	// path is implementation detail, even when Go would make it importable.
	return len(parts) >= 3
}

func displayPath(path, backendRoot string) string {
	relative, err := filepath.Rel(backendRoot, path)
	if err != nil {
		return path
	}
	if filepath.Base(backendRoot) == "backend" && filepath.Base(filepath.Dir(backendRoot)) == "pkg" {
		return filepath.ToSlash(filepath.Join("pkg", "backend", relative))
	}
	return filepath.ToSlash(relative)
}
