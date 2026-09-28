package runtime

import (
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"
)

const pluginManifestSignatureProtocol = "xallet.registry.signature.v1"

// PluginManifestSignature binds a Package manifest to a registry trust key.
// The signature covers the canonical manifest with this field omitted.
type PluginManifestSignature struct {
	Protocol  string `json:"protocol"`
	KeyID     string `json:"keyId"`
	Signature string `json:"signature"`
}

// RegistryTrustPolicy contains the public keys a host accepts for trusted
// Package manifests. Local development manifests remain usable without a
// signature; trusted manifests require one when RequireTrustedSignatures is
// enabled.
type RegistryTrustPolicy struct {
	TrustedKeys              map[string]ed25519.PublicKey
	RequireTrustedSignatures bool
}

func RegistryTrustPolicyFromEnv() (RegistryTrustPolicy, error) {
	policy := RegistryTrustPolicy{}
	requireSignatures := strings.TrimSpace(os.Getenv("XALLET_REGISTRY_REQUIRE_SIGNATURES"))
	if requireSignatures != "" {
		value, err := strconv.ParseBool(requireSignatures)
		if err != nil {
			return RegistryTrustPolicy{}, fmt.Errorf("XALLET_REGISTRY_REQUIRE_SIGNATURES must be boolean: %w", err)
		}
		policy.RequireTrustedSignatures = value
	}
	keysValue := strings.TrimSpace(os.Getenv("XALLET_REGISTRY_TRUST_KEYS"))
	if keysValue == "" {
		return policy, nil
	}
	payload := []byte(keysValue)
	if !strings.HasPrefix(keysValue, "{") {
		filePayload, err := os.ReadFile(keysValue)
		if err != nil {
			return RegistryTrustPolicy{}, fmt.Errorf("read XALLET_REGISTRY_TRUST_KEYS %q: %w", keysValue, err)
		}
		payload = filePayload
	}
	keys, err := parseRegistryTrustKeys(payload)
	if err != nil {
		return RegistryTrustPolicy{}, err
	}
	policy.TrustedKeys = keys
	return policy, nil
}

func parseRegistryTrustKeys(payload []byte) (map[string]ed25519.PublicKey, error) {
	var encoded map[string]string
	if err := json.Unmarshal(payload, &encoded); err != nil {
		return nil, fmt.Errorf("parse registry trust keys: %w", err)
	}
	keys := make(map[string]ed25519.PublicKey, len(encoded))
	for keyID, value := range encoded {
		keyID = strings.TrimSpace(keyID)
		if keyID == "" {
			return nil, errors.New("registry trust key id is required")
		}
		publicKey, err := decodeBase64Key(value, ed25519.PublicKeySize)
		if err != nil {
			return nil, fmt.Errorf("registry trust key %s: %w", keyID, err)
		}
		keys[keyID] = ed25519.PublicKey(publicKey)
	}
	return keys, nil
}

func SignPluginManifest(manifest PluginManifest, keyID string, privateKey ed25519.PrivateKey) (PluginManifestSignature, error) {
	keyID = strings.TrimSpace(keyID)
	if keyID == "" {
		return PluginManifestSignature{}, errors.New("registry signing key id is required")
	}
	if len(privateKey) != ed25519.PrivateKeySize {
		return PluginManifestSignature{}, errors.New("registry signing key must be an Ed25519 private key")
	}
	payload, err := canonicalPluginManifest(manifest)
	if err != nil {
		return PluginManifestSignature{}, err
	}
	return PluginManifestSignature{
		Protocol:  pluginManifestSignatureProtocol,
		KeyID:     keyID,
		Signature: base64.RawStdEncoding.EncodeToString(ed25519.Sign(privateKey, payload)),
	}, nil
}

func (policy RegistryTrustPolicy) VerifyPluginManifests(manifests []PluginManifest) error {
	for index := range manifests {
		if err := policy.VerifyPluginManifest(&manifests[index]); err != nil {
			return err
		}
	}
	return nil
}

func (policy RegistryTrustPolicy) VerifyPluginManifest(manifest *PluginManifest) error {
	if manifest == nil {
		return errors.New("registry Package manifest is required")
	}
	manifest.SignatureVerified = false
	if manifest.Signature == nil {
		if policy.RequireTrustedSignatures && manifest.EffectiveTrust() == PackageTrustTrusted {
			return fmt.Errorf("Package %s is trusted but has no registry signature", manifest.ID)
		}
		return nil
	}
	if err := validatePluginManifestSignature(*manifest); err != nil {
		return err
	}
	publicKey, ok := policy.TrustedKeys[strings.TrimSpace(manifest.Signature.KeyID)]
	if !ok {
		return fmt.Errorf("Package %s uses unknown registry trust key %q", manifest.ID, manifest.Signature.KeyID)
	}
	payload, err := canonicalPluginManifest(*manifest)
	if err != nil {
		return err
	}
	signature, err := decodeBase64Key(manifest.Signature.Signature, ed25519.SignatureSize)
	if err != nil {
		return fmt.Errorf("Package %s registry signature: %w", manifest.ID, err)
	}
	if !ed25519.Verify(publicKey, payload, signature) {
		return fmt.Errorf("Package %s registry signature is invalid", manifest.ID)
	}
	manifest.SignatureVerified = true
	return nil
}

func validatePluginManifestSignature(manifest PluginManifest) error {
	if manifest.Signature == nil {
		return nil
	}
	if manifest.Signature.Protocol != pluginManifestSignatureProtocol {
		return fmt.Errorf("unsupported registry signature protocol %q", manifest.Signature.Protocol)
	}
	if strings.TrimSpace(manifest.Signature.KeyID) == "" {
		return errors.New("registry signature key id is required")
	}
	if strings.TrimSpace(manifest.Signature.Signature) == "" {
		return errors.New("registry signature value is required")
	}
	return nil
}

func canonicalPluginManifest(manifest PluginManifest) ([]byte, error) {
	manifest.Signature = nil
	manifest.SignatureVerified = false
	payload, err := json.Marshal(manifest)
	if err != nil {
		return nil, fmt.Errorf("canonicalize Package manifest: %w", err)
	}
	return payload, nil
}

func decodeBase64Key(value string, size int) ([]byte, error) {
	value = strings.TrimSpace(value)
	decoded, err := base64.RawStdEncoding.DecodeString(value)
	if err != nil {
		decoded, err = base64.StdEncoding.DecodeString(value)
	}
	if err != nil {
		return nil, errors.New("must be base64")
	}
	if len(decoded) != size {
		return nil, fmt.Errorf("must contain %d bytes", size)
	}
	return decoded, nil
}
