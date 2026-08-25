package kernel

import "time"

// RestartPolicy is the neutral desired-state recovery policy shared by every
// Worker implementation. It contains no process, container, or provider data.
type RestartPolicy struct {
	Mode               string `json:"mode,omitempty"`
	MaxAttempts        int    `json:"maxAttempts,omitempty"`
	BaseDelaySeconds   int    `json:"baseDelaySeconds,omitempty"`
	MaxDelaySeconds    int    `json:"maxDelaySeconds,omitempty"`
	UnhealthyThreshold int    `json:"unhealthyThreshold,omitempty"`
}

// NormalizeRestartPolicy fills the development defaults used by reconciliation
// without coupling the kernel to a particular Worker implementation.
func NormalizeRestartPolicy(policy RestartPolicy) RestartPolicy {
	if policy.Mode == "" {
		policy.Mode = "on-failure"
	}
	if policy.MaxAttempts == 0 {
		policy.MaxAttempts = 10
	}
	if policy.BaseDelaySeconds <= 0 {
		policy.BaseDelaySeconds = 1
	}
	if policy.MaxDelaySeconds <= 0 {
		policy.MaxDelaySeconds = 60
	}
	if policy.UnhealthyThreshold <= 0 {
		policy.UnhealthyThreshold = 3
	}
	return policy
}

// RestartAllowed returns whether a desired-running Worker may be restarted.
// The reason is a neutral operator-facing explanation suitable for audit or
// status storage.
func RestartAllowed(policy RestartPolicy, attempts int) (bool, string) {
	policy = NormalizeRestartPolicy(policy)
	if policy.Mode == "never" {
		return false, "automatic restart disabled by recovery policy"
	}
	if policy.MaxAttempts > 0 && attempts >= policy.MaxAttempts {
		return false, "automatic restart limit reached"
	}
	return true, ""
}

func RestartDue(next *time.Time, now time.Time) bool {
	return next == nil || !now.Before(*next)
}

// RestartDelay returns the bounded exponential delay for the next retry.
// attempts is the number of retries already recorded.
func RestartDelay(policy RestartPolicy, attempts int) time.Duration {
	policy = NormalizeRestartPolicy(policy)
	delay := time.Duration(policy.BaseDelaySeconds) * time.Second
	maxDelay := time.Duration(policy.MaxDelaySeconds) * time.Second
	for index := 0; index < attempts && delay < maxDelay; index++ {
		if delay > maxDelay/2 {
			delay = maxDelay
			break
		}
		delay *= 2
	}
	if maxDelay > 0 && delay > maxDelay {
		delay = maxDelay
	}
	return delay
}
