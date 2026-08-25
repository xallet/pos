package protocol

import "testing"

func TestValidateRequestRequiresPackageBoundary(t *testing.T) {
	valid := Request{Protocol: PackageProtocolVersion, RequestID: "request-1", PackageID: "xallet.builder.node", Operation: "observe"}
	if err := ValidateRequest(valid); err != nil {
		t.Fatal(err)
	}
	for _, request := range []Request{
		{Protocol: "xallet.package.v0", RequestID: "request-1", PackageID: "pkg", Operation: "observe"},
		{Protocol: PackageProtocolVersion, PackageID: "pkg", Operation: "observe"},
		{Protocol: PackageProtocolVersion, RequestID: "request-1", Operation: "observe"},
		{Protocol: PackageProtocolVersion, RequestID: "request-1", PackageID: "pkg"},
	} {
		if err := ValidateRequest(request); err == nil {
			t.Fatalf("expected invalid request: %+v", request)
		}
	}
}
