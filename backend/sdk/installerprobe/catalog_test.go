package installerprobe

import "testing"

func TestBuilderRecipesForReturnsOnlyRequestedCapability(t *testing.T) {
	recipes := BuilderRecipesFor("RUNTIME.PYTHON")
	if len(recipes) == 0 {
		t.Fatal("expected Python Builder recipes")
	}
	for _, recipe := range recipes {
		if recipe.Capability != "runtime.python" || recipe.Package == "" || recipe.Binary == "" {
			t.Fatalf("unexpected recipe: %+v", recipe)
		}
	}
	if unknown := BuilderRecipesFor("runtime.elixir"); len(unknown) != 0 {
		t.Fatalf("unexpected recipes for unknown capability: %+v", unknown)
	}
}
