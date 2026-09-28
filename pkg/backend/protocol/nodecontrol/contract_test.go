package nodecontrol

import (
	"testing"
	"time"
)

func TestRequestAndResponseValidation(t *testing.T) {
	request := Request{
		Protocol: ProtocolVersion, RequestID: "node-request-1",
		SourceNodeID: "node-source", TargetNodeID: "node-target",
		Operation: OperationLoadCommand, Payload: []byte(`{"loadId":"load-1"}`),
	}
	if err := ValidateRequest(request); err != nil {
		t.Fatal(err)
	}
	response := NewResponse(request, []byte(`{"accepted":true}`))
	if err := ValidateResponse(request, response); err != nil {
		t.Fatal(err)
	}

	request.Protocol = "xallet.node-control.v0"
	if err := ValidateRequest(request); err == nil {
		t.Fatal("unsupported protocol must be rejected")
	}
	request.Protocol = ProtocolVersion
	request.Payload = []byte(`{`)
	if err := ValidateRequest(request); err == nil {
		t.Fatal("malformed payload must be rejected")
	}
}

func TestReplicationPayloadValidation(t *testing.T) {
	pull := ReplicationPullRequest{
		SourceNodeID: "node-source", After: "0", Limit: 200, Signature: "signature",
	}
	if err := pull.Validate(); err != nil {
		t.Fatal(err)
	}
	pull.After = "-1"
	if err := pull.Validate(); err == nil {
		t.Fatal("negative replication cursor must be rejected")
	}

	push := ReplicationPushRequest{
		SourceNodeID: "node-source", Signature: "signature", Events: []ReplicationEvent{{
			ID: "event-1", OriginNodeID: "node-source", EntityID: "entity-1", Kind: "ACCOUNT_LINK_UPDATED",
			ResourceID: "account-1", Body: []byte(`{"id":"account-1"}`),
		}},
	}
	if err := push.Validate(); err == nil {
		t.Fatal("replication event without a timestamp must be rejected")
	}
	push.Events[0].OccurredAt = time.Now().UTC()
	if err := push.Validate(); err != nil {
		t.Fatalf("valid replication push: %v", err)
	}
}
