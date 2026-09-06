//go:build !darwin && !linux && !windows

package hostbroker

import hostprotocol "github.com/akive/xallet/backend/protocol/host"

func platformProcessEnforcement(_, _ string) hostprotocol.ProcessEnforcement {
	return admissionOnlyProcessEnforcement("unknown", "platform-unsupported")
}

func admissionOnlyProcessEnforcement(platform, mechanism string) hostprotocol.ProcessEnforcement {
	return hostprotocol.ProcessEnforcement{Mode: hostprotocol.ProcessEnforcementAdmissionOnly, Platform: platform, Mechanism: mechanism}
}
