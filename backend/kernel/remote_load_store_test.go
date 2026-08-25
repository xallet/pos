package kernel

var _ RemoteLoadCommandStore = remoteLoadCommandStoreProbe{}

type remoteLoadCommandStoreProbe struct{}

func (remoteLoadCommandStoreProbe) GetRemoteLoadCommand(string) (RemoteLoadCommandRecord, error) {
	return RemoteLoadCommandRecord{}, nil
}

func (remoteLoadCommandStoreProbe) PutRemoteLoadCommand(RemoteLoadCommandRecord) error { return nil }

func (remoteLoadCommandStoreProbe) UpdateRemoteLoadCommandStatus(string, string) error { return nil }
