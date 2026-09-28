package extension

import "testing"

func ipcDescriptor() Descriptor {
	return Descriptor{Protocol: Version, ID: "example.extension", Version: "1.0.0", Modes: []Mode{ModeProcessIPC}, Contributions: []Contribution{{ID: "api", Point: PointAPIInterface, ContractVersion: Version}}}
}

func TestIPCHandshakeRequiresExactDescriptor(t *testing.T) {
	request := IPCRequest{Protocol: IPCVersion, RequestID: "handshake-1", Operation: IPCHandshake}
	if err := request.Validate(); err != nil {
		t.Fatal(err)
	}
	response := IPCResponse{Protocol: IPCVersion, RequestID: request.RequestID, OK: true, Descriptor: ipcDescriptor()}
	if err := response.Validate(request); err != nil {
		t.Fatal(err)
	}
	response.Descriptor.Protocol = "wrong"
	if err := response.Validate(request); err == nil {
		t.Fatal("invalid descriptor was accepted")
	}
}
