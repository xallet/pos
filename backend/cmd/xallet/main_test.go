package main

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
)

func TestEntityCreateUsesProductEndpointAndDefaults(t *testing.T) {
	client := testAPIClient(t, func(r *http.Request) *http.Response {
		if r.Method != http.MethodPut || r.URL.Path != "/v1/entity" {
			t.Fatalf("request: %s %s", r.Method, r.URL.Path)
		}
		var input map[string]any
		if err := json.NewDecoder(r.Body).Decode(&input); err != nil {
			t.Fatalf("decode request: %v", err)
		}
		profile, ok := input["profile"].(map[string]any)
		if !ok || profile["displayName"] != "" {
			t.Fatalf("profile input: %#v", input["profile"])
		}
		identity, ok := input["identity"].(map[string]any)
		if !ok || identity["kind"] != "person" || identity["label"] != "" {
			t.Fatalf("identity input: %#v", input["identity"])
		}
		return testResponse(r, http.StatusOK, `{"data":{"entity":{"id":"entity:one"},"recoverySeed":{"phrase":"alpha beta"}}}`)
	})

	var stdout, stderr strings.Builder
	if err := commandEntity(context.Background(), client, []string{"create"}, &stdout, &stderr); err != nil {
		t.Fatalf("command entity: %v", err)
	}
	if !strings.Contains(stdout.String(), `"entity:one"`) {
		t.Fatalf("stdout: %s", stdout.String())
	}
	if !strings.Contains(stderr.String(), "save the recovery phrase") {
		t.Fatalf("stderr: %s", stderr.String())
	}
}

func TestCommandStatusReadsOwnershipMode(t *testing.T) {
	client := testAPIClient(t, func(request *http.Request) *http.Response {
		if request.Method != http.MethodGet || request.URL.Path != "/v1/status" {
			t.Fatalf("request = %s %s", request.Method, request.URL.Path)
		}
		return testResponse(request, http.StatusOK, `{"data":{"ownership":"unowned","mode":"observe","computerId":"computer:local","allowedActions":["establish_entity"]}}`)
	})
	var stdout strings.Builder
	if err := commandStatus(context.Background(), client, &stdout); err != nil {
		t.Fatalf("command status: %v", err)
	}
	if !strings.Contains(stdout.String(), `"mode": "observe"`) || !strings.Contains(stdout.String(), `"computerId": "computer:local"`) {
		t.Fatalf("stdout: %s", stdout.String())
	}
}

func TestLoadActionSendsTypedActionEnvelope(t *testing.T) {
	client := testAPIClient(t, func(r *http.Request) *http.Response {
		if r.Method != http.MethodPost || r.URL.Path != "/v1/loads/load-1/actions" {
			t.Fatalf("request: %s %s", r.Method, r.URL.Path)
		}
		var input struct {
			Action string          `json:"action"`
			Input  json.RawMessage `json:"input"`
		}
		if err := json.NewDecoder(r.Body).Decode(&input); err != nil {
			t.Fatalf("decode request: %v", err)
		}
		if input.Action != "scale" || string(input.Input) != `{"replicas":2}` {
			t.Fatalf("action input: %+v", input)
		}
		return testResponse(r, http.StatusAccepted, `{"data":{"id":"operation:scale","status":"accepted"}}`)
	})

	var stdout strings.Builder
	if err := commandLoads(context.Background(), client, []string{"scale", "load-1", "--input", `{"replicas":2}`}, &stdout); err != nil {
		t.Fatalf("command loads: %v", err)
	}
	if !strings.Contains(stdout.String(), `"operation:scale"`) {
		t.Fatalf("stdout: %s", stdout.String())
	}
}

func TestPackagesListReadsComputerDetailsThroughV1(t *testing.T) {
	requests := make([]string, 0, 2)
	client := testAPIClient(t, func(r *http.Request) *http.Response {
		requests = append(requests, r.URL.Path)
		switch r.URL.Path {
		case "/v1/computers":
			return testResponse(r, http.StatusOK, `{"data":[{"nodeId":"computer:one"}]}`)
		case "/v1/computers/computer:one":
			return testResponse(r, http.StatusOK, `{"data":{"nodeId":"computer:one","software":{"packages":[{"id":"pkg:git","roles":["manager"]}],"workers":[],"containers":[],"installations":[],"relations":[]}}}`)
		default:
			t.Fatalf("unexpected request: %s", r.URL.Path)
			return nil
		}
	})

	var stdout strings.Builder
	if err := commandPackages(context.Background(), client, []string{"list"}, &stdout); err != nil {
		t.Fatalf("command packages: %v", err)
	}
	if got, want := strings.Join(requests, ","), "/v1/computers,/v1/computers/computer:one"; got != want {
		t.Fatalf("requests = %s, want %s", got, want)
	}
	if !strings.Contains(stdout.String(), `"pkg:git"`) {
		t.Fatalf("stdout: %s", stdout.String())
	}
}

func TestAPIErrorIsProductError(t *testing.T) {
	client := testAPIClient(t, func(r *http.Request) *http.Response {
		return testResponse(r, http.StatusConflict, `{"error":{"code":"already_established","message":"this Xallet already has an Entity"}}`)
	})

	err := commandEntity(context.Background(), client, []string{"show"}, io.Discard, io.Discard)
	if err == nil || !strings.Contains(err.Error(), "already_established") {
		t.Fatalf("error = %v", err)
	}
}

func TestNestedHelpDoesNotNeedDaemon(t *testing.T) {
	var stdout strings.Builder
	if err := run(context.Background(), []string{"pockets", "apply", "--help"}, &stdout, io.Discard); err != nil {
		t.Fatalf("run: %v", err)
	}
	if !strings.Contains(stdout.String(), "xallet pockets apply POCKET.json") {
		t.Fatalf("stdout: %s", stdout.String())
	}
}

type roundTripFunc func(*http.Request) *http.Response

func (f roundTripFunc) RoundTrip(request *http.Request) (*http.Response, error) {
	return f(request), nil
}

func testAPIClient(t *testing.T, responder roundTripFunc) *apiClient {
	t.Helper()
	client, err := newAPIClient(cliConfig{baseURL: "http://xallet.test"})
	if err != nil {
		t.Fatalf("new API client: %v", err)
	}
	client.http = &http.Client{Transport: responder}
	return client
}

func testResponse(request *http.Request, status int, body string) *http.Response {
	return &http.Response{
		StatusCode: status,
		Status:     http.StatusText(status),
		Header:     http.Header{"Content-Type": []string{"application/json"}},
		Body:       io.NopCloser(strings.NewReader(body)),
		Request:    request,
	}
}
