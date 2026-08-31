# Package activation

Package activation is how a Pocket can use software that is installed on a
Computer but whose execution service is stopped.

For example, a Pocket may require `runtime.oci` while the Computer has OrbStack,
Docker Desktop, or Podman installed but no engine socket is ready. Xallet does
not encode those products in `xalletd`. Registry Package definitions declare:

- the provider Package identity and Package roles;
- `package.activation` and the runtime capabilities it can make ready;
- private install detection and readiness probes;
- one bounded activation command;
- platform compatibility and selection priority.

The flow is:

1. Pocket planning finds no ready compatible runtime.
2. The kernel resolves installed activation Managers by capability.
3. The selected Manager observes installation and readiness.
4. Its `plan` returns a bounded process intent.
5. Xallet creates a durable `package.activation` Operation.
6. Without Pocket approval, the Operation and Item become
   `requires_approval` / `approval-required` and no native action runs.
7. With approval, kernel admission binds Package, Computer, Pocket, Item, and
   synthetic activation Worker identity.
8. The Host Broker authorizes the exact process intent and issues a short-lived
   permit.
9. The Manager verifies that permit, starts the provider, and waits for its
   readiness probe.
10. Xallet refreshes Computer inventory and retries the original Pocket without
    changing its portable definition.

If provider startup outlives one bounded reconciliation call, the Manager
returns `activating`. The Operation stays `running`; later reconciliation
observes readiness without issuing another start command until the declared
activation deadline expires.

The built-in registry currently supplies macOS definitions for OrbStack,
Docker Desktop, and Podman Machine. They share the same
`xallet-package-environment-activator` driver. Linux and Windows providers use
the same protocol but should have platform-specific registry definitions and
commands.

Xallet intentionally does not stop these providers when a Pocket stops. An app
may have been started by the user or be serving unrelated work; deactivation
requires a future ownership/lease contract rather than inference.
