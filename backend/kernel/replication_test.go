package kernel

import (
	"encoding/json"
	"testing"
	"time"
)

func TestReplicationContractSerializesNeutralChangeRecords(t *testing.T) {
	event := ReplicationEvent{
		ID: "event-1", Cursor: 4, OriginNodeID: "node-a", EntityID: "entity-1",
		Kind: "PROFILE_UPDATED", ResourceID: "profile-1",
		Body: json.RawMessage(`{"id":"profile-1"}`), OccurredAt: time.Unix(300, 0).UTC(),
	}
	payload, err := json.Marshal(ReplicationBatchInput{
		SourceNodeID: event.OriginNodeID, Events: []ReplicationEvent{event}, Signature: "sig",
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(payload) == 0 || event.Body == nil {
		t.Fatalf("unexpected replication contract: %s", payload)
	}
}

func TestReplicationEventWinsUsesDeterministicVersionOrdering(t *testing.T) {
	base := time.Unix(300, 0).UTC()
	current := &ReplicationVersion{OccurredAt: base, OriginNodeID: "node-b"}

	tests := []struct {
		name  string
		event ReplicationEvent
		want  bool
	}{
		{name: "new resource", event: ReplicationEvent{OccurredAt: base}, want: true},
		{name: "later event", event: ReplicationEvent{OccurredAt: base.Add(time.Second), OriginNodeID: "node-a"}, want: true},
		{name: "older event", event: ReplicationEvent{OccurredAt: base.Add(-time.Second), OriginNodeID: "node-z"}, want: false},
		{name: "higher origin tie break", event: ReplicationEvent{OccurredAt: base, OriginNodeID: "node-c"}, want: true},
		{name: "lower origin tie break", event: ReplicationEvent{OccurredAt: base, OriginNodeID: "node-a"}, want: false},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			var version *ReplicationVersion
			if test.name != "new resource" {
				version = current
			}
			if got := ReplicationEventWins(test.event, version); got != test.want {
				t.Fatalf("ReplicationEventWins() = %t, want %t", got, test.want)
			}
		})
	}
}

func TestReplicationRevisionWinsOverridesTimestampOrdering(t *testing.T) {
	current := 2
	if !ReplicationRevisionWins(3, &current) {
		t.Fatal("newer revision should win")
	}
	if ReplicationRevisionWins(1, &current) {
		t.Fatal("older revision should not win")
	}
	if ReplicationRevisionWins(2, &current) {
		t.Fatal("same revision should not win as a replacement")
	}
	if !ReplicationRevisionWins(1, nil) {
		t.Fatal("a revision should win when no current version exists")
	}
}
