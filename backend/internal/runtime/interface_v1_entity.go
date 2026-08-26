package runtime

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"

	httpinterface "github.com/akive/xallet/backend/interfaces/http"
)

func (f serverInterfaceFacade) V1Entity() (httpinterface.V1ProfileSetup, error) {
	control, ok := f.server.routing()
	if !ok {
		return httpinterface.V1ProfileSetup{}, ErrControlPlaneNotConfigured
	}
	setup, err := control.ProfileSetup()
	if err != nil {
		return httpinterface.V1ProfileSetup{}, err
	}
	return projectV1EntitySetup(setup)
}

func (f serverInterfaceFacade) V1EstablishEntity(ctx context.Context, input httpinterface.V1ProfileSetupInput) (httpinterface.V1ProfileSetup, error) {
	control, ok := f.server.routing()
	if !ok {
		return httpinterface.V1ProfileSetup{}, ErrControlPlaneNotConfigured
	}
	var runtimeInput ProfileSetupInput
	if err := projectV1(input, &runtimeInput); err != nil {
		return httpinterface.V1ProfileSetup{}, err
	}
	setup, err := control.EstablishProfile(runtimeInput)
	if err != nil {
		return httpinterface.V1ProfileSetup{}, err
	}
	f.server.attachV1ComputerRegistration(ctx, control, &setup, "initial inventory unavailable")
	return projectV1EntitySetup(setup)
}

func (f serverInterfaceFacade) V1RecoverEntity(ctx context.Context, input httpinterface.V1EntityRecoveryInput) (httpinterface.V1ProfileSetup, error) {
	control, ok := f.server.routing()
	if !ok {
		return httpinterface.V1ProfileSetup{}, ErrControlPlaneNotConfigured
	}
	var bundle EntityRecoveryBundle
	if err := projectV1(input.Bundle, &bundle); err != nil {
		return httpinterface.V1ProfileSetup{}, err
	}
	var setup ProfileSetup
	var err error
	if strings.TrimSpace(input.Security.RecoveryPhrase) != "" {
		if input.Profile.DisplayName == "" {
			return httpinterface.V1ProfileSetup{}, errors.New("profile displayName is required when restoring a recovery phrase")
		}
		var profileInput ProfileSetupInput
		if err := projectV1(struct {
			Profile  httpinterface.V1ProfileInput         `json:"profile"`
			Identity httpinterface.V1ProfileIdentityInput `json:"identity"`
			Security httpinterface.V1EntitySecurityInput  `json:"security"`
		}{Profile: input.Profile, Identity: input.Identity, Security: input.Security}, &profileInput); err != nil {
			return httpinterface.V1ProfileSetup{}, err
		}
		setup, err = control.EstablishProfile(profileInput)
	} else {
		setup, err = control.ImportEntityRecoveryBundle(bundle, input.Passphrase, input.IdentityLabel)
	}
	if err != nil {
		return httpinterface.V1ProfileSetup{}, err
	}
	f.server.attachV1ComputerRegistration(ctx, control, &setup, "recovered Entity inventory unavailable")
	return projectV1EntitySetup(setup)
}

func (f serverInterfaceFacade) V1EntitySecurity() (httpinterface.V1EntitySecurityView, error) {
	control, ok := f.server.routing()
	if !ok {
		return httpinterface.V1EntitySecurityView{}, ErrControlPlaneNotConfigured
	}
	setup, err := control.ProfileSetup()
	if err != nil {
		return httpinterface.V1EntitySecurityView{}, err
	}
	count, err := control.IdentityPasskeyCount(setup.Identity.ID)
	if err != nil {
		return httpinterface.V1EntitySecurityView{}, err
	}
	var value httpinterface.V1EntitySecurityView
	if err := projectV1(setup.Security, &value.Entity); err != nil {
		return httpinterface.V1EntitySecurityView{}, err
	}
	value.Identity.ID = setup.Identity.ID
	value.Identity.PasskeyCount = count
	value.Identity.PasskeyRequired = true
	value.Passkey.RPID = f.server.passkeyRPID
	value.Passkey.Origins = append([]string(nil), f.server.passkeyOrigins...)
	return value, nil
}

func (f serverInterfaceFacade) V1EntitySecurityAction(input httpinterface.V1EntitySecurityActionInput) (httpinterface.V1EntityActionResult, error) {
	control, ok := f.server.routing()
	if !ok {
		return httpinterface.V1EntityActionResult{}, ErrControlPlaneNotConfigured
	}
	switch input.Action {
	case "export-recovery-kit":
		descriptor, err := control.EntityRecoveryDescriptor()
		if err != nil {
			return httpinterface.V1EntityActionResult{}, err
		}
		var publicDescriptor httpinterface.V1EntityRecoveryDescriptor
		if err := projectV1(descriptor, &publicDescriptor); err != nil {
			return httpinterface.V1EntityActionResult{}, err
		}
		return httpinterface.V1EntityActionResult{Status: http.StatusOK, Value: map[string]any{
			"fileName":    "xallet-entity-" + descriptor.EntityID + ".recovery-kit.json",
			"contentType": "application/vnd.xallet.entity-recovery-kit+json",
			"descriptor":  publicDescriptor,
		}}, nil
	case "export-recovery-file":
		bundle, err := control.ExportEntityRecoveryBundle(input.Passphrase)
		if err != nil {
			return httpinterface.V1EntityActionResult{}, err
		}
		var publicBundle httpinterface.V1EntityRecoveryBundle
		if err := projectV1(bundle, &publicBundle); err != nil {
			return httpinterface.V1EntityActionResult{}, err
		}
		return httpinterface.V1EntityActionResult{Status: http.StatusOK, Value: map[string]any{
			"fileName":    "xallet-entity-" + bundle.EntityID + ".recovery.json",
			"contentType": "application/vnd.xallet.entity-recovery+json",
			"bundle":      publicBundle,
		}}, nil
	case "begin-passkey-registration":
		identityID := strings.TrimSpace(input.IdentityID)
		if identityID == "" {
			setup, err := control.ProfileSetup()
			if err != nil {
				return httpinterface.V1EntityActionResult{}, err
			}
			identityID = setup.Identity.ID
		}
		ceremonyID, options, err := f.server.BeginIdentityPasskeyRegistration(identityID)
		if err != nil {
			return httpinterface.V1EntityActionResult{}, err
		}
		return httpinterface.V1EntityActionResult{Status: http.StatusOK, Value: map[string]any{"ceremonyId": ceremonyID, "publicKey": options}}, nil
	case "finish-passkey-registration":
		value, err := f.server.FinishIdentityPasskeyRegistration(input.CeremonyID, input.Label, input.Response)
		if err != nil {
			return httpinterface.V1EntityActionResult{}, err
		}
		var passkey httpinterface.V1IdentityPasskey
		if err := projectV1(value, &passkey); err != nil {
			return httpinterface.V1EntityActionResult{}, err
		}
		return httpinterface.V1EntityActionResult{Status: http.StatusCreated, Value: passkey}, nil
	default:
		return httpinterface.V1EntityActionResult{}, errors.New("Entity security actions are export-recovery-file, begin-passkey-registration, or finish-passkey-registration")
	}
}

func (f serverInterfaceFacade) V1EntityAuthenticationAction(input httpinterface.V1EntitySecurityActionInput) (httpinterface.V1EntityActionResult, error) {
	control, ok := f.server.routing()
	if !ok {
		return httpinterface.V1EntityActionResult{}, ErrControlPlaneNotConfigured
	}
	switch input.Action {
	case "begin":
		identityID := strings.TrimSpace(input.IdentityID)
		if identityID == "" {
			setup, err := control.ProfileSetup()
			if err != nil {
				return httpinterface.V1EntityActionResult{}, err
			}
			identityID = setup.Identity.ID
		}
		ceremonyID, options, err := f.server.BeginIdentityPasskeyAuthentication(identityID)
		if err != nil {
			return httpinterface.V1EntityActionResult{}, err
		}
		return httpinterface.V1EntityActionResult{Status: http.StatusOK, Value: map[string]any{"ceremonyId": ceremonyID, "publicKey": options}}, nil
	case "finish":
		session, err := f.server.FinishIdentityPasskeyAuthentication(input.CeremonyID, input.Response)
		if err != nil {
			return httpinterface.V1EntityActionResult{}, err
		}
		var publicSession httpinterface.V1IdentitySession
		if err := projectV1(session, &publicSession); err != nil {
			return httpinterface.V1EntityActionResult{}, err
		}
		return httpinterface.V1EntityActionResult{Status: http.StatusCreated, Value: publicSession}, nil
	default:
		return httpinterface.V1EntityActionResult{}, errors.New("passkey authentication actions are begin or finish")
	}
}

func projectV1(value any, target any) error {
	body, err := json.Marshal(value)
	if err != nil {
		return err
	}
	return json.Unmarshal(body, target)
}

func projectV1EntitySetup(value ProfileSetup) (httpinterface.V1ProfileSetup, error) {
	var result httpinterface.V1ProfileSetup
	if err := projectV1(value, &result); err != nil {
		return httpinterface.V1ProfileSetup{}, err
	}
	return result, nil
}

func (s *Server) attachV1ComputerRegistration(ctx context.Context, control *ControlPlane, setup *ProfileSetup, reason string) {
	inventory, inventoryErr := s.PublishLocalRuntimeInventory(ctx)
	if inventoryErr != nil {
		setup.ComputerRegistration = EntityComputerRegistration{Status: "deferred", Message: "Xallet will retry this Computer's registration shortly"}
		control.audit(setup.Entity.ID, "COMPUTER_REGISTRATION_DEFERRED", "", map[string]any{"reason": reason})
		return
	}
	setup.ComputerRegistration = EntityComputerRegistration{Status: "ready", ComputerID: inventory.NodeID, Message: "This Computer is ready"}
}
