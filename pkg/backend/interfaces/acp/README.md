# ACP Interface

This Interface owns ACP transport mechanics: the long-lived bridge, agent
router, framing, and normalized event sink. The executable launcher remains at
`pkg/backend/cmd/xallet-package-acp` and only performs startup wiring.

ACP requests cross into Xallet through the versioned plugin and protocol
contracts. Session identity, grants, approvals, and audit remain kernel-owned.
