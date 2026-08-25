package kernel

import "time"

var _ BrowserBindingStore = browserBindingStoreProbe{}
var _ BrowserInboxStore = browserInboxStoreProbe{}

type browserBindingStoreProbe struct{}

func (browserBindingStoreProbe) GetBrowserBinding(string, string) (BrowserBindingRecord, bool, error) {
	return BrowserBindingRecord{}, false, nil
}

func (browserBindingStoreProbe) PutBrowserBinding(BrowserBindingRecord) error { return nil }

type browserInboxStoreProbe struct{}

func (browserInboxStoreProbe) PutBrowserInboxCommand(BrowserInboxCommandRecord) error {
	return nil
}

func (browserInboxStoreProbe) ExpireBrowserInboxCommands(time.Time) error { return nil }

func (browserInboxStoreProbe) ClaimBrowserInboxCommands(string, string, time.Time) ([]BrowserInboxCommandRecord, error) {
	return nil, nil
}

func (browserInboxStoreProbe) GetBrowserInboxCommand(string) (BrowserInboxCommandRecord, error) {
	return BrowserInboxCommandRecord{}, nil
}

func (browserInboxStoreProbe) UpdateBrowserInboxCommand(BrowserInboxCommandRecord) error { return nil }
