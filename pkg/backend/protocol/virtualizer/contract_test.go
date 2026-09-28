package virtualizer

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestRequestDoesNotCarryEnvironmentValues(t *testing.T) {
	request := NewRequest("deploy-1", OperationDeploy)
	request.EnvironmentKeys = []string{"CLOUDFLARE_API_TOKEN"}
	payload, err := json.Marshal(request)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(payload), "secret-value") {
		t.Fatalf("virtualizer request leaked an environment value: %s", payload)
	}
	if err := request.Validate(); err != nil {
		t.Fatal(err)
	}
}

func TestRequestRejectsUnknownOperation(t *testing.T) {
	request := NewRequest("remove-1", Operation("inspect"))
	if err := request.Validate(); err == nil {
		t.Fatal("expected unknown virtualizer operation to be rejected")
	}
}
