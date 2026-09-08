package httpbinding

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	host "github.com/akive/xallet/backend/extensions/host"
	httpinterface "github.com/akive/xallet/backend/interfaces/http"
	extension "github.com/akive/xallet/backend/protocol/extension"
	interfaceprotocol "github.com/akive/xallet/backend/protocol/interface"
)

type allow struct{}

func (allow) AdmitExtension(context.Context, extension.Descriptor, extension.Selection) error {
	return nil
}

func selection(id string, mode extension.Mode) extension.Selection {
	return extension.Selection{ImplementationID: id, ContributionID: ContributionID, ContractVersion: extension.Version, Mode: mode}
}

func descriptor(id string, mode extension.Mode) extension.Descriptor {
	return extension.Descriptor{Protocol: extension.Version, ID: id, Version: "1.0.0", Modes: []extension.Mode{mode}, Contributions: []extension.Contribution{{ID: ContributionID, Point: extension.PointAPIInterface, ContractVersion: extension.Version, HostOperations: []string{"interface.http"}}}}
}

func TestCompiledAndProcessHTTPBindingsConformToOneContribution(t *testing.T) {
	compiled, err := New(descriptor("builtin-v1", extension.ModeCompiledIn), httpinterface.NewV1Plugin())
	if err != nil {
		t.Fatal(err)
	}
	processPlugin := httpinterface.NewProcessPlugin(httpinterface.Descriptor{ID: "external-v1", Version: "1.0.0", Prefix: "/external"}, func(_ context.Context, request interfaceprotocol.Request) (interfaceprotocol.Response, error) {
		return interfaceprotocol.NewResponse(request, http.StatusOK, nil, []byte("ok")), nil
	})
	process, err := New(descriptor("external-v1", extension.ModeProcessIPC), processPlugin)
	if err != nil {
		t.Fatal(err)
	}
	for _, factory := range []*Factory{compiled, process} {
		registry := host.New(allow{})
		if err := registry.Apply(context.Background(), []host.Registration{{Factory: factory, Selection: selection(factory.Descriptor().ID, factory.Descriptor().Modes[0])}}); err != nil {
			t.Fatal(err)
		}
		active := registry.Active()
		if len(active) != 1 || active[0].Descriptor.Contributions[0].Point != extension.PointAPIInterface {
			t.Fatal("HTTP binding was not registered as an API contribution")
		}
	}
	routes := processPlugin.Routes(nil)
	recorder := httptest.NewRecorder()
	routes[0].Handler.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/external/status", nil))
	if recorder.Code != http.StatusOK || recorder.Body.String() != "ok" {
		t.Fatal("process HTTP binding changed request semantics")
	}
}
