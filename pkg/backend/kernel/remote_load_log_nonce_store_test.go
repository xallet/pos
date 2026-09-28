package kernel

import "time"

var _ RemoteLoadLogNonceStore = remoteLoadLogNonceStoreProbe{}

type remoteLoadLogNonceStoreProbe struct{}

func (remoteLoadLogNonceStoreProbe) PruneRemoteLoadLogNonces(time.Time) error { return nil }

func (remoteLoadLogNonceStoreProbe) RecordRemoteLoadLogNonce(RemoteLoadLogNonce) (bool, error) {
	return false, nil
}
