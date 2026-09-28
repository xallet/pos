package kernel

import (
	"testing"
	"time"
)

func TestRestartPolicyNormalizesAndBoundsBackoff(t *testing.T) {
	policy := NormalizeRestartPolicy(RestartPolicy{})
	if policy.Mode != "on-failure" || policy.MaxAttempts != 10 || policy.BaseDelaySeconds != 1 ||
		policy.MaxDelaySeconds != 60 || policy.UnhealthyThreshold != 3 {
		t.Fatalf("unexpected normalized restart policy: %+v", policy)
	}
	if got := RestartDelay(RestartPolicy{BaseDelaySeconds: 1, MaxDelaySeconds: 4}, 0); got != time.Second {
		t.Fatalf("first retry delay: %s", got)
	}
	if got := RestartDelay(RestartPolicy{BaseDelaySeconds: 1, MaxDelaySeconds: 4}, 3); got != 4*time.Second {
		t.Fatalf("bounded retry delay: %s", got)
	}
}

func TestRestartPolicyAdmissionAndDueTime(t *testing.T) {
	allowed, reason := RestartAllowed(RestartPolicy{Mode: "never"}, 0)
	if allowed || reason == "" {
		t.Fatalf("never policy should reject restart: allowed=%v reason=%q", allowed, reason)
	}
	allowed, _ = RestartAllowed(RestartPolicy{MaxAttempts: 2}, 2)
	if allowed {
		t.Fatal("retry limit should reject restart")
	}
	now := time.Unix(600, 0)
	future := now.Add(time.Second)
	if RestartDue(&future, now) || !RestartDue(&future, future) || !RestartDue(nil, now) {
		t.Fatal("restart due calculation is incorrect")
	}
}
