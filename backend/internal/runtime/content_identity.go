package runtime

import (
	"crypto/sha256"
	"encoding/base32"
	"encoding/binary"
	"encoding/json"
	"strings"
	"time"
)

const (
	cidCodecRaw     = 0x55
	cidCodecDagJSON = 0x0129
)

type contentIdentity struct {
	ContentID string
	PayloadID string
	Document  map[string]any
	Strength  string
}

func identifyEvent(entityID string, account AccountLink, event ChannelEvent) contentIdentity {
	payloadBytes, _ := json.Marshal(event.Payload)
	if len(payloadBytes) == 0 || string(payloadBytes) == "null" {
		payloadBytes = []byte("{}")
	}

	document := map[string]any{
		"schema":            "xallet.event-content/v1",
		"entityId":          entityID,
		"provider":          account.Provider,
		"providerAccountId": account.ProviderAccountID,
		"eventType":         event.EventType,
	}
	strength := "observation"
	switch {
	case strings.TrimSpace(event.UpstreamKey) != "":
		document["upstreamKey"] = strings.TrimSpace(event.UpstreamKey)
		strength = "upstream"
	case len(event.Identity) > 0:
		document["identity"] = event.Identity
		strength = "semantic"
	case hasConservativeIdentity(event):
		identity := map[string]any{
			"channelId": event.ChannelID,
			"senderId":  event.SenderID,
			"occurredAt": event.OccurredAt.UTC().
				Truncate(time.Millisecond).Format(time.RFC3339Nano),
			"text": normalizeIdentityText(event.Text),
		}
		document["identity"] = identity
		strength = "derived"
	case strings.TrimSpace(event.ProviderEventID) != "":
		// Provider event IDs are useful aliases within one adapter family, but
		// are deliberately namespaced by adapter because heterogeneous
		// implementations may assign unrelated IDs to the same event.
		document["adapterId"] = event.AdapterID
		document["providerEventId"] = strings.TrimSpace(event.ProviderEventID)
		strength = "adapter"
	default:
		// An uncertain match must remain distinct. The observation ID makes the
		// fallback deterministic without collapsing repeated look-alike events.
		document["observationId"] = event.ID
		if event.ProviderEventID != "" {
			document["providerEventId"] = event.ProviderEventID
		}
	}
	identityBytes, _ := json.Marshal(document)
	return contentIdentity{
		ContentID: cidV1(cidCodecDagJSON, identityBytes),
		PayloadID: cidV1(cidCodecRaw, payloadBytes),
		Document:  document,
		Strength:  strength,
	}
}

func hasConservativeIdentity(event ChannelEvent) bool {
	return !event.OccurredAt.IsZero() &&
		(strings.TrimSpace(event.ChannelID) != "" || strings.TrimSpace(event.SenderID) != "") &&
		strings.TrimSpace(event.Text) != ""
}

func normalizeIdentityText(value string) string {
	value = strings.ReplaceAll(value, "\r\n", "\n")
	return strings.ReplaceAll(value, "\r", "\n")
}

// cidV1 returns a CIDv1 string using multibase base32, the supplied multicodec,
// and a sha2-256 multihash. The bytes are compatible with IPFS CID tooling.
func cidV1(codec uint64, content []byte) string {
	digest := sha256.Sum256(content)
	bytes := appendUvarint(nil, 1)
	bytes = appendUvarint(bytes, codec)
	bytes = appendUvarint(bytes, 0x12)
	bytes = appendUvarint(bytes, uint64(len(digest)))
	bytes = append(bytes, digest[:]...)
	return "b" + strings.ToLower(base32.StdEncoding.WithPadding(base32.NoPadding).EncodeToString(bytes))
}

func appendUvarint(target []byte, value uint64) []byte {
	var buffer [binary.MaxVarintLen64]byte
	length := binary.PutUvarint(buffer[:], value)
	return append(target, buffer[:length]...)
}
