//go:build windows

package hostbroker

import hostprotocol "github.com/akive/xallet/backend/protocol/host"

// Windows containment is applied to the spawned process by the consuming
// Worker through a Job Object. The broker selects the mechanism here so the
// Worker cannot silently fall back to an uncontained launch.
func platformProcessEnforcement(_, _ string) hostprotocol.ProcessEnforcement {
	return hostprotocol.ProcessEnforcement{
		Mode: hostprotocol.ProcessEnforcementOSSandbox, Platform: "windows", Mechanism: "job-object",
	}
}

func admissionOnlyProcessEnforcement(platform, mechanism string) hostprotocol.ProcessEnforcement {
	return hostprotocol.ProcessEnforcement{Mode: hostprotocol.ProcessEnforcementAdmissionOnly, Platform: platform, Mechanism: mechanism}
}
