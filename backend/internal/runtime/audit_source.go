package runtime

import (
	"context"
	"encoding/json"
	"errors"

	httpinterface "github.com/akive/xallet/backend/interfaces/http"
)

type auditInterfaceSource struct{ server *Server }

func (source auditInterfaceSource) ListAudit(_ context.Context) (json.RawMessage, error) {
	if source.server == nil || source.server.store == nil {
		return nil, errors.New("audit source unavailable")
	}
	control, ok := source.server.routing()
	if !ok {
		return nil, errors.New("routing unavailable")
	}
	values, err := control.ListAudit()
	if err != nil {
		return nil, err
	}
	return json.Marshal(map[string]any{"entries": values})
}

var _ httpinterface.AuditSource = auditInterfaceSource{}
