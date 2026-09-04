package packetprotocol

import "testing"

func TestObservationRequiresStablePacketShape(t *testing.T) {
	valid := Observation{ID: "packet:network:computer", Kind: KindNetwork, Status: "available", Capabilities: []string{"network.online"}}
	if err := valid.Validate(); err != nil {
		t.Fatal(err)
	}
	for _, invalid := range []Observation{
		{Kind: KindNetwork, Status: "available"},
		{ID: "packet:unknown", Kind: Kind("unknown"), Status: "available"},
		{ID: "packet:network:computer", Kind: KindNetwork},
	} {
		if err := invalid.Validate(); err == nil {
			t.Fatalf("invalid Packet observation accepted: %+v", invalid)
		}
	}
}

func TestObservationAcceptsOnlyMatchingKindSummary(t *testing.T) {
	value := Observation{
		ID: "packet:network:computer", Kind: KindNetwork, Status: "available",
		Network: &NetworkSummary{Online: true, PrivateNetwork: true, InterfaceCount: 2},
	}
	if err := value.Validate(); err != nil {
		t.Fatalf("validate Network summary: %v", err)
	}
	value.Volume = &VolumeSummary{Scope: "system"}
	if err := value.Validate(); err == nil {
		t.Fatal("Packet with multiple kind summaries must fail")
	}
}
