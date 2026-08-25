package runtime

import (
	"database/sql"
	"time"

	packagekernel "github.com/akive/xallet/backend/kernel"
)

type sqlitePeerGatewayReceiptStore struct {
	db *sql.DB
}

var _ packagekernel.PeerGatewayReceiptStore = (*sqlitePeerGatewayReceiptStore)(nil)

func (c *ControlPlane) peerGatewayReceiptRepository() packagekernel.PeerGatewayReceiptStore {
	if c.peerGatewayReceiptStore != nil {
		return c.peerGatewayReceiptStore
	}
	return &sqlitePeerGatewayReceiptStore{db: c.db}
}

func (s *sqlitePeerGatewayReceiptStore) PrunePeerGatewayReceipts(expiredAt time.Time) error {
	_, err := s.db.Exec(`DELETE FROM peer_gateway_receipts WHERE expires_at<=?`, timeText(expiredAt))
	return err
}

func (s *sqlitePeerGatewayReceiptStore) RecordPeerGatewayReceipt(value packagekernel.PeerGatewayReceipt) (bool, error) {
	result, err := s.db.Exec(
		`INSERT OR IGNORE INTO peer_gateway_receipts(signature_hash,source_node_id,route_lease_id,expires_at,accepted_at) VALUES(?,?,?,?,?)`,
		value.SignatureHash, value.SourceNodeID, value.RouteLeaseID, timeText(value.ExpiresAt), timeText(value.AcceptedAt),
	)
	if err != nil {
		return false, err
	}
	inserted, err := result.RowsAffected()
	return inserted == 1, err
}
