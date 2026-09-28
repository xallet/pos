package kernel

import "testing"

func TestDecideEventSourceAdmissionBindsExplicitAccountBinding(t *testing.T) {
	account := AccountLink{ID: "account-1", EntityID: "entity-1", Provider: "mail", ProviderAccountID: "provider-1", Status: AccountActive}
	binding := AccountBinding{ID: "binding-1", EntityID: "entity-1", AccountLinkID: account.ID, NodeID: "node-1", AdapterID: "mail-adapter", ProviderAccountID: "adapter-provider-1", Status: BindingOnline}
	event := ChannelEvent{ID: "event-1", Provider: "mail", ProviderAccountID: "adapter-provider-1", AdapterID: "mail-adapter", AccountBindingID: binding.ID}
	decision, err := DecideEventSourceAdmission(EventSourceAdmissionRequest{EntityID: "entity-1", Event: event, Account: &account, Binding: &binding})
	if err != nil || decision.QuarantineReason != "" || decision.Account.ID != account.ID || decision.BindingID != binding.ID || decision.Event.SourceNodeID != binding.NodeID {
		t.Fatalf("explicit binding admission: decision=%+v err=%v", decision, err)
	}
}

func TestDecideEventSourceAdmissionQuarantinesBindingNodeMismatch(t *testing.T) {
	account := AccountLink{ID: "account-1", EntityID: "entity-1", Provider: "mail", Status: AccountActive}
	binding := AccountBinding{ID: "binding-1", EntityID: "entity-1", AccountLinkID: account.ID, NodeID: "node-1", AdapterID: "mail-adapter", Status: BindingDegraded}
	event := ChannelEvent{Provider: "mail", AdapterID: "mail-adapter", AccountBindingID: binding.ID, SourceNodeID: "node-2"}
	decision, err := DecideEventSourceAdmission(EventSourceAdmissionRequest{EntityID: "entity-1", Event: event, Account: &account, Binding: &binding})
	if err != nil || decision.QuarantineReason != EventQuarantineBindingNodeMismatch {
		t.Fatalf("binding Node mismatch: decision=%+v err=%v", decision, err)
	}
}

func TestDecideEventSourceAdmissionRequiresActiveScopedRecords(t *testing.T) {
	active := AccountLink{ID: "account-1", EntityID: "entity-1", Provider: "mail", ProviderAccountID: "provider-1", Status: AccountActive}
	disabled := active
	disabled.Status = AccountDisabled
	event := ChannelEvent{Provider: "mail", ProviderAccountID: "provider-1", AdapterID: "mail-adapter"}
	tests := []struct {
		name    string
		event   ChannelEvent
		account *AccountLink
		binding *AccountBinding
		reason  string
	}{
		{name: "missing account", event: event, reason: EventQuarantineAccountNotLinked},
		{name: "disabled account", event: event, account: &disabled, reason: EventQuarantineAccountNotLinked},
		{name: "explicit binding missing", event: ChannelEvent{Provider: "mail", ProviderAccountID: "provider-1", AdapterID: "mail-adapter", AccountBindingID: "binding-1"}, account: &active, reason: EventQuarantineBindingNotLinked},
		{name: "source Node binding missing", event: ChannelEvent{Provider: "mail", ProviderAccountID: "provider-1", AdapterID: "mail-adapter", SourceNodeID: "node-1"}, account: &active, reason: EventQuarantineBindingNotLinked},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			decision, err := DecideEventSourceAdmission(EventSourceAdmissionRequest{EntityID: "entity-1", Event: testCase.event, Account: testCase.account, Binding: testCase.binding})
			if err != nil || decision.QuarantineReason != testCase.reason {
				t.Fatalf("decision=%+v err=%v", decision, err)
			}
		})
	}
}

func TestDecideEventSourceAdmissionAcceptsAccountOnlyAndDiscoveredBinding(t *testing.T) {
	account := AccountLink{ID: "account-1", EntityID: "entity-1", Provider: "mail", ProviderAccountID: "provider-1", Status: AccountActive}
	accountOnly := ChannelEvent{Provider: "mail", ProviderAccountID: "provider-1", AdapterID: "mail-adapter"}
	decision, err := DecideEventSourceAdmission(EventSourceAdmissionRequest{EntityID: "entity-1", Event: accountOnly, Account: &account})
	if err != nil || decision.QuarantineReason != "" || decision.BindingID != "" {
		t.Fatalf("account-only admission: decision=%+v err=%v", decision, err)
	}
	binding := AccountBinding{ID: "binding-1", EntityID: "entity-1", AccountLinkID: account.ID, NodeID: "node-1", AdapterID: "mail-adapter", ProviderAccountID: "provider-1", Status: BindingOnline}
	fromNode := accountOnly
	fromNode.SourceNodeID = binding.NodeID
	decision, err = DecideEventSourceAdmission(EventSourceAdmissionRequest{EntityID: "entity-1", Event: fromNode, Account: &account, Binding: &binding})
	if err != nil || decision.QuarantineReason != "" || decision.BindingID != binding.ID || decision.Event.AccountBindingID != binding.ID {
		t.Fatalf("discovered binding admission: decision=%+v err=%v", decision, err)
	}
}
