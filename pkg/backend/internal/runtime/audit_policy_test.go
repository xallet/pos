package runtime

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	goruntime "runtime"
	"strconv"
	"strings"
	"testing"

	packagekernel "github.com/xallet/xallet/kernel"
)

// TestLiteralAuditKindsAreKernelSelected keeps direct runtime call sites from
// silently inventing durable event semantics outside the kernel policy. The
// finite dynamic families are covered by TestKernelSelectsEveryDynamicRuntimeAuditKind.
func TestLiteralAuditKindsAreKernelSelected(t *testing.T) {
	_, source, _, ok := goruntime.Caller(0)
	if !ok {
		t.Fatal("locate runtime audit policy test")
	}
	set := token.NewFileSet()
	packages, err := parser.ParseDir(set, filepath.Dir(source), func(info fs.FileInfo) bool {
		return !strings.HasSuffix(info.Name(), "_test.go")
	}, 0)
	if err != nil {
		t.Fatal(err)
	}
	kindArgument := map[string]int{
		"audit":                  1,
		"auditApplicationVolume": 0,
		"auditDriveMount":        0,
		"auditLinkBinding":       0,
		"auditPackageLifecycle":  1,
		"emitAudit":              1,
	}
	for _, pkg := range packages {
		for _, file := range pkg.Files {
			ast.Inspect(file, func(node ast.Node) bool {
				call, ok := node.(*ast.CallExpr)
				if !ok {
					return true
				}
				selector, ok := call.Fun.(*ast.SelectorExpr)
				if !ok {
					return true
				}
				index, tracked := kindArgument[selector.Sel.Name]
				if !tracked || index >= len(call.Args) {
					return true
				}
				literal, ok := call.Args[index].(*ast.BasicLit)
				if !ok || literal.Kind != token.STRING {
					return true
				}
				kind, err := strconv.Unquote(literal.Value)
				if err != nil {
					t.Errorf("%s: decode audit kind: %v", set.Position(literal.Pos()), err)
					return true
				}
				if !packagekernel.AuditKindSelected(kind) {
					t.Errorf("%s: runtime audit kind %q is not selected by kernel policy", set.Position(literal.Pos()), kind)
				}
				return true
			})
		}
	}
}
