package runtime

import "testing"

func TestDisplayOperationRateLimit(t *testing.T) {
	server := &Server{displayRate: map[string]displayRateWindow{}}
	if !server.allowDisplayOperation("surface", "input", 2) || !server.allowDisplayOperation("surface", "input", 2) {
		t.Fatal("initial display operations were rejected")
	}
	if server.allowDisplayOperation("surface", "input", 2) {
		t.Fatal("display operation exceeded configured limit")
	}
	if !server.allowDisplayOperation("surface", "capture", 1) {
		t.Fatal("different display operation should have an independent limit")
	}
}
