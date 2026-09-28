package runtime

import (
	"encoding/json"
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

// TestLiteralControlEventKindsAreKernelSelected prevents runtime call sites
// from silently inventing durable subscription or Node-sync semantics.
func TestLiteralControlEventKindsAreKernelSelected(t *testing.T) {
	_, source, _, ok := goruntime.Caller(0)
	if !ok {
		t.Fatal("locate runtime control-event policy test")
	}
	set := token.NewFileSet()
	packages, err := parser.ParseDir(set, filepath.Dir(source), func(info fs.FileInfo) bool {
		return !strings.HasSuffix(info.Name(), "_test.go")
	}, 0)
	if err != nil {
		t.Fatal(err)
	}
	for _, pkg := range packages {
		for _, file := range pkg.Files {
			ast.Inspect(file, func(node ast.Node) bool {
				call, ok := node.(*ast.CallExpr)
				if !ok || len(call.Args) == 0 {
					return true
				}
				selector, ok := call.Fun.(*ast.SelectorExpr)
				if !ok || selector.Sel.Name != "control" {
					return true
				}
				literal, ok := call.Args[0].(*ast.BasicLit)
				if !ok || literal.Kind != token.STRING {
					return true
				}
				kind, err := strconv.Unquote(literal.Value)
				if err != nil {
					t.Errorf("%s: decode control-event kind: %v", set.Position(literal.Pos()), err)
					return true
				}
				if !packagekernel.ControlEventKindSelected(kind) {
					t.Errorf("%s: runtime control-event kind %q is not selected by kernel policy", set.Position(literal.Pos()), kind)
				}
				return true
			})
		}
	}
}

func TestAccountBindingControlEventContainsOnlyNeutralIdentifiers(t *testing.T) {
	store, control := newRoutingTestStore(t)
	if _, err := control.PutEntity(EntityInput{ID: "entity-binding-event", DisplayName: "Binding Event"}); err != nil {
		t.Fatal(err)
	}
	account, err := control.UpsertAccount(AccountLinkInput{
		AdapterID: "browser", Provider: "browser", ProviderAccountID: "profile-1", Status: AccountActive,
	})
	if err != nil {
		t.Fatal(err)
	}
	node, err := store.UpsertNode(NodeRecordInput{
		NodeID: "node-binding-event", EntityID: "entity-binding-event", NodeKind: NodeKindHost,
		PeerRole: PeerRoleMain, Placement: NodePlacementDevice, TrustLevel: NodeTrustTrusted,
	})
	if err != nil {
		t.Fatal(err)
	}
	binding, err := control.UpsertAccountBinding(account.ID, AccountBindingInput{
		NodeID: node.NodeID, AdapterID: "browser", SessionRef: "private/session/reference",
		Capabilities: []string{"browser.session"}, Metadata: map[string]any{"token": "secret"},
	})
	if err != nil {
		t.Fatal(err)
	}
	controlEventFound := false
	for _, event := range store.ListControlEvents("", 100) {
		if event.Kind != packagekernel.ControlEventAccountBindingUpdated {
			continue
		}
		if event.Payload["bindingId"] != binding.ID || event.Payload["accountLinkId"] != account.ID || event.Payload["nodeId"] != node.NodeID {
			t.Fatalf("binding control event lost neutral identities: %+v", event)
		}
		for _, forbidden := range []string{"binding", "sessionRef", "metadata", "capabilities"} {
			if _, exposed := event.Payload[forbidden]; exposed {
				t.Fatalf("binding control event exposed %s: %+v", forbidden, event)
			}
		}
		controlEventFound = true
		break
	}
	if !controlEventFound {
		t.Fatal("account binding control event was not emitted")
	}
	replicationEvents, _, err := control.ListReplicationEvents(0, 100)
	if err != nil {
		t.Fatal(err)
	}
	for _, event := range replicationEvents {
		if event.Kind != "ACCOUNT_BINDING_UPDATED" {
			continue
		}
		var replicated AccountBinding
		if err := json.Unmarshal(event.Body, &replicated); err != nil {
			t.Fatal(err)
		}
		if event.ResourceID != binding.ID || replicated.ID != binding.ID {
			t.Fatalf("binding replication snapshot was not resolved by identifier: %+v", event)
		}
		return
	}
	t.Fatal("account binding replication snapshot was not emitted")
}
