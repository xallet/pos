package kernel

import (
	"testing"
	"time"
)

type linkBindingStoreProbe struct{}

func (linkBindingStoreProbe) GetLinkBinding(string, string) (LinkBindingRecord, bool, error) {
	return LinkBindingRecord{}, false, nil
}
func (linkBindingStoreProbe) PutLinkBinding(LinkBindingRecord) error { return nil }

type linkCommandStoreProbe struct{}

func (linkCommandStoreProbe) PutLinkCommand(LinkCommandRecord) error { return nil }
func (linkCommandStoreProbe) ExpireLinkCommands(time.Time) error     { return nil }
func (linkCommandStoreProbe) ClaimLinkCommands(string, string, time.Time) ([]LinkCommandRecord, error) {
	return nil, nil
}
func (linkCommandStoreProbe) GetLinkCommand(string) (LinkCommandRecord, error) {
	return LinkCommandRecord{}, nil
}
func (linkCommandStoreProbe) UpdateLinkCommand(LinkCommandRecord) error { return nil }

func TestLinkStoresAreStableKernelBoundaries(t *testing.T) {
	var _ LinkBindingStore = linkBindingStoreProbe{}
	var _ LinkCommandStore = linkCommandStoreProbe{}
	var _ ControlEventStore = controlEventStoreProbe{}
}
