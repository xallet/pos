package kernel

import (
	"fmt"
	"strings"
	"time"
)

// WorkerReconcileAction is the provider-neutral instruction returned by the
// Kernel before a runtime Package performs an effect. The Kernel decides
// whether work should start, stop, wait, or recover; a Manager or Worker
// Package owns the native operation itself.
type WorkerReconcileAction string

const (
	WorkerReconcileNoop    WorkerReconcileAction = "noop"
	WorkerReconcileStart   WorkerReconcileAction = "start"
	WorkerReconcileStop    WorkerReconcileAction = "stop"
	WorkerReconcileProbe   WorkerReconcileAction = "probe"
	WorkerReconcileRestart WorkerReconcileAction = "restart"
	WorkerReconcileWait    WorkerReconcileAction = "wait"
	WorkerReconcileFail    WorkerReconcileAction = "fail"
)

// WorkerTermination describes an observed transition from running to not
// running. A normal exit is different from an unexpected failure for
// on-failure policies, while an empty value means the runtime is reconciling
// an absent Worker without a newly observed exit.
type WorkerTermination string

const (
	WorkerTerminationNone       WorkerTermination = ""
	WorkerTerminationNormal     WorkerTermination = "normal"
	WorkerTerminationUnexpected WorkerTermination = "unexpected"
)

// WorkerReconciliationInput contains only the portable state needed to make a
// desired-state decision. It intentionally has no process, container, VM,
// provider, command, path, or credential fields.
type WorkerReconciliationInput struct {
	DesiredStatus             string
	Running                   bool
	Starting                  bool
	HealthConfigured          bool
	Healthy                   bool
	ConsecutiveHealthFailures int
	RestartAttempts           int
	NextRestartAt             *time.Time
	Restart                   RestartPolicy
	Termination               WorkerTermination
	Now                       time.Time
}

// WorkerReconciliationDecision is the Kernel's explanation of the next
// lifecycle step. Message is safe for durable status and audit output.
type WorkerReconciliationDecision struct {
	Action       WorkerReconcileAction
	Status       string
	Health       string
	Message      string
	RestartDue   bool
	RetryAllowed bool
	RetryAt      *time.Time
}

// ReconcileWorker decides the next lifecycle step for any active Worker,
// independent of whether a Manager runs it directly, in a Container, or in a
// virtual Computer. Provider runtimes consume the action and report the
// resulting observation back to the Kernel-owned state boundary.
func ReconcileWorker(input WorkerReconciliationInput) (WorkerReconciliationDecision, error) {
	desired := strings.ToLower(strings.TrimSpace(input.DesiredStatus))
	if desired != "running" && desired != "stopped" {
		return WorkerReconciliationDecision{}, fmt.Errorf("unsupported Worker desired status %q", input.DesiredStatus)
	}
	if input.Now.IsZero() {
		input.Now = time.Now().UTC()
	}
	if input.RestartAttempts < 0 || input.ConsecutiveHealthFailures < 0 {
		return WorkerReconciliationDecision{}, fmt.Errorf("Worker reconciliation counters cannot be negative")
	}

	if desired == "stopped" {
		if input.Running || input.Starting {
			return WorkerReconciliationDecision{
				Action:  WorkerReconcileStop,
				Status:  "stopping",
				Message: "Worker is running but its desired state is stopped",
			}, nil
		}
		return WorkerReconciliationDecision{
			Action:  WorkerReconcileNoop,
			Status:  "stopped",
			Message: "Worker is stopped as requested",
		}, nil
	}

	if input.Starting {
		return WorkerReconciliationDecision{
			Action:  WorkerReconcileWait,
			Status:  "starting",
			Message: "Worker start is already in progress",
		}, nil
	}

	if !input.Running {
		policy := NormalizeRestartPolicy(input.Restart)
		if input.Termination == WorkerTerminationNormal && policy.Mode != "always" {
			return WorkerReconciliationDecision{
				Action:  WorkerReconcileNoop,
				Status:  "stopped",
				Message: "Worker exited normally and its recovery policy does not require a restart",
			}, nil
		}
		allowed, reason := RestartAllowed(input.Restart, input.RestartAttempts)
		if !allowed {
			return WorkerReconciliationDecision{
				Action:       WorkerReconcileFail,
				Status:       "failed",
				Message:      reason,
				RetryAllowed: false,
			}, nil
		}
		due := RestartDue(input.NextRestartAt, input.Now)
		if !due {
			next := input.NextRestartAt
			return WorkerReconciliationDecision{
				Action:       WorkerReconcileWait,
				Status:       "starting",
				Message:      "Worker recovery is waiting for its backoff time",
				RestartDue:   false,
				RetryAllowed: true,
				RetryAt:      next,
			}, nil
		}
		action := WorkerReconcileStart
		message := "Worker should start"
		if input.RestartAttempts > 0 {
			action = WorkerReconcileRestart
			message = "Worker should restart after a failed or unhealthy run"
		}
		return WorkerReconciliationDecision{
			Action:       action,
			Status:       "starting",
			Message:      message,
			RestartDue:   true,
			RetryAllowed: true,
		}, nil
	}

	if input.HealthConfigured && !input.Healthy {
		policy := NormalizeRestartPolicy(input.Restart)
		if input.ConsecutiveHealthFailures < policy.UnhealthyThreshold {
			return WorkerReconciliationDecision{
				Action:  WorkerReconcileProbe,
				Status:  "starting",
				Health:  "unhealthy",
				Message: fmt.Sprintf("Worker health probe is failing (%d/%d)", input.ConsecutiveHealthFailures, policy.UnhealthyThreshold),
			}, nil
		}
		if policy.Mode == "never" {
			return WorkerReconciliationDecision{
				Action:  WorkerReconcileFail,
				Status:  "failed",
				Health:  "unhealthy",
				Message: "Worker is unhealthy and automatic restart is disabled",
			}, nil
		}
		allowed, reason := RestartAllowed(policy, input.RestartAttempts)
		if !allowed {
			return WorkerReconciliationDecision{
				Action:  WorkerReconcileFail,
				Status:  "failed",
				Health:  "unhealthy",
				Message: reason,
			}, nil
		}
		return WorkerReconciliationDecision{
			Action:       WorkerReconcileRestart,
			Status:       "starting",
			Health:       "unhealthy",
			Message:      "Worker health threshold requires a restart",
			RestartDue:   RestartDue(input.NextRestartAt, input.Now),
			RetryAllowed: true,
			RetryAt:      input.NextRestartAt,
		}, nil
	}

	return WorkerReconciliationDecision{
		Action:  WorkerReconcileNoop,
		Status:  "running",
		Health:  "healthy",
		Message: "Worker is running as requested",
	}, nil
}
