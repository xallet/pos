package runtime

import packagekernel "github.com/akive/xallet/backend/kernel"

type contentIdentity = packagekernel.EventIdentity

const (
	cidCodecRaw     = packagekernel.CIDCodecRaw
	cidCodecDagJSON = packagekernel.CIDCodecDAGJSON
)

func identifyEvent(entityID string, account AccountLink, event ChannelEvent) contentIdentity {
	return packagekernel.IdentifyEvent(entityID, account, event)
}

func hasConservativeIdentity(event ChannelEvent) bool {
	return packagekernel.HasConservativeIdentity(event)
}

func normalizeIdentityText(value string) string {
	return packagekernel.NormalizeIdentityText(value)
}

func cidV1(codec uint64, content []byte) string {
	return packagekernel.CIDV1(codec, content)
}
