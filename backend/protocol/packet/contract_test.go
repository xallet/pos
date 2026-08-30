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
