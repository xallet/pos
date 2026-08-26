package runtime

import (
	"errors"
	"strings"

	httpinterface "github.com/akive/xallet/backend/interfaces/http"
)

// V1CreateConnection adapts the public account-connection command into the
// runtime control plane. Pairing and device admission stay on the separate
// action route until their public command contract is extracted.
func (f serverInterfaceFacade) V1CreateConnection(input httpinterface.V1ConnectionInput) (httpinterface.V1Connection, error) {
	control, ok := f.server.routing()
	if !ok {
		return httpinterface.V1Connection{}, errors.New("xallet control plane is unavailable")
	}
	if input.Kind != "account" {
		return httpinterface.V1Connection{}, errors.New("create an account connection or use a pairing action for a device")
	}
	account, err := control.UpsertAccount(AccountLinkInput{
		AdapterID: input.AdapterID, Provider: input.Provider, ProviderAccountID: input.ProviderAccountID,
		Label: input.Name, Status: AccountLinkStatus(input.Status), Metadata: input.Metadata,
	})
	if err != nil {
		return httpinterface.V1Connection{}, err
	}
	return v1ConnectionFromAccount(account), nil
}

func (f serverInterfaceFacade) V1UpdateConnection(id string, input httpinterface.V1ConnectionInput) (httpinterface.V1Connection, bool, error) {
	control, ok := f.server.routing()
	if !ok {
		return httpinterface.V1Connection{}, false, errors.New("xallet control plane is unavailable")
	}
	connection, err := f.server.v1Connection(control, id)
	if errors.Is(err, ErrRoutingResourceNotFound) {
		return httpinterface.V1Connection{}, false, nil
	}
	if err != nil {
		return httpinterface.V1Connection{}, false, err
	}
	if connection.Kind != "account" {
		return httpinterface.V1Connection{}, false, errors.New("device connections are changed through pairing and trust actions")
	}
	accountID := strings.TrimPrefix(connection.ID, "account:")
	account, err := f.server.v1Account(control, accountID)
	if err != nil {
		return httpinterface.V1Connection{}, false, err
	}
	if input.Name != "" {
		account.Label = input.Name
	}
	if input.Status != "" {
		account.Status = AccountLinkStatus(input.Status)
	}
	if input.Metadata != nil {
		account.Metadata = input.Metadata
	}
	account, err = control.PatchAccount(accountID, AccountLinkInput{
		AdapterID: account.AdapterID, Provider: account.Provider, ProviderAccountID: account.ProviderAccountID,
		Label: account.Label, Status: account.Status, Metadata: account.Metadata,
	})
	if err != nil {
		return httpinterface.V1Connection{}, false, err
	}
	return v1ConnectionFromAccount(account), true, nil
}
