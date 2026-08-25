package kernel

import "time"

var _ PeerGatewayReceiptStore = peerGatewayReceiptStoreProbe{}

type peerGatewayReceiptStoreProbe struct{}

func (peerGatewayReceiptStoreProbe) PrunePeerGatewayReceipts(time.Time) error { return nil }

func (peerGatewayReceiptStoreProbe) RecordPeerGatewayReceipt(PeerGatewayReceipt) (bool, error) {
	return false, nil
}
