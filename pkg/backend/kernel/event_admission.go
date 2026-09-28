package kernel

import (
	"errors"
	"strings"
)

const (
	EventQuarantineAccountNotLinked    = "account_not_linked"
	EventQuarantineBindingNotLinked    = "binding_not_linked"
	EventQuarantineBindingNodeMismatch = "binding_node_mismatch"
)

type EventSourceAdmissionRequest struct {
	EntityID string
	Event    ChannelEvent
	Account  *AccountLink
	Binding  *AccountBinding
}

// EventSourceAdmission binds a provider event to the exact active account and
// optional Node-scoped account binding selected by the runtime store adapter.
// A non-empty QuarantineReason is a policy decision, not an execution error.
type EventSourceAdmission struct {
	Event            ChannelEvent
	Account          AccountLink
	BindingID        string
	QuarantineReason string
}

// DecideEventSourceAdmission owns provider/account/binding scope policy before
// canonical event identity or delivery routing is allowed. Storage lookups
// remain runtime adapters and pass nil when a referenced record is absent.
func DecideEventSourceAdmission(request EventSourceAdmissionRequest) (EventSourceAdmission, error) {
	entityID := strings.TrimSpace(request.EntityID)
	if entityID == "" {
		return EventSourceAdmission{}, errors.New("event source admission requires an Entity")
	}
	event := request.Event
	explicitBinding := strings.TrimSpace(event.AccountBindingID) != ""
	accountReason := EventQuarantineAccountNotLinked
	if explicitBinding {
		accountReason = EventQuarantineBindingNotLinked
	}
	if !eventAccountMatches(request.Account, entityID, event, explicitBinding) {
		return EventSourceAdmission{Event: event, QuarantineReason: accountReason}, nil
	}
	account := *request.Account
	if explicitBinding {
		if !eventBindingMatches(request.Binding, entityID, account.ID, event, true) {
			return EventSourceAdmission{Event: event, Account: account, QuarantineReason: EventQuarantineBindingNotLinked}, nil
		}
		binding := *request.Binding
		if event.SourceNodeID != "" && event.SourceNodeID != binding.NodeID {
			return EventSourceAdmission{Event: event, Account: account, QuarantineReason: EventQuarantineBindingNodeMismatch}, nil
		}
		event.SourceNodeID = binding.NodeID
		event.AccountBindingID = binding.ID
		return EventSourceAdmission{Event: event, Account: account, BindingID: binding.ID}, nil
	}
	if event.SourceNodeID == "" {
		return EventSourceAdmission{Event: event, Account: account}, nil
	}
	if !eventBindingMatches(request.Binding, entityID, account.ID, event, false) {
		return EventSourceAdmission{Event: event, Account: account, QuarantineReason: EventQuarantineBindingNotLinked}, nil
	}
	binding := *request.Binding
	event.SourceNodeID = binding.NodeID
	event.AccountBindingID = binding.ID
	return EventSourceAdmission{Event: event, Account: account, BindingID: binding.ID}, nil
}

func eventAccountMatches(account *AccountLink, entityID string, event ChannelEvent, explicitBinding bool) bool {
	if account == nil || account.ID == "" || account.EntityID != entityID || account.Status != AccountActive || account.Provider != event.Provider {
		return false
	}
	if explicitBinding {
		// One logical account may have adapter-specific provider identifiers;
		// the explicit binding below owns that narrower comparison.
		return true
	}
	return event.ProviderAccountID == "" || account.ProviderAccountID == "" || account.ProviderAccountID == event.ProviderAccountID
}

func eventBindingMatches(binding *AccountBinding, entityID, accountID string, event ChannelEvent, explicit bool) bool {
	if binding == nil || binding.ID == "" || binding.EntityID != entityID || binding.AccountLinkID != accountID ||
		binding.AdapterID != event.AdapterID || (binding.Status != BindingOnline && binding.Status != BindingDegraded) {
		return false
	}
	if explicit && binding.ID != event.AccountBindingID {
		return false
	}
	if event.SourceNodeID != "" && !explicit && binding.NodeID != event.SourceNodeID {
		return false
	}
	return event.ProviderAccountID == "" || binding.ProviderAccountID == "" || binding.ProviderAccountID == event.ProviderAccountID
}
