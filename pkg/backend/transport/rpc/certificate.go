package rpc

import (
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"errors"
	"fmt"
	"math/big"
	"net/url"
	"time"
)

// NodeCertificateServerName is the stable TLS DNS name used by Xallet's
// certificate-pinned Node RPC transport. The certificate-bound Xallet Node ID
// is the authoritative remote identity; this name only supplies normal TLS
// server-name verification without binding a certificate to a mutable network
// address.
const NodeCertificateServerName = "xallet.node"

const (
	maxNodeCertificateBytes = 16 << 10
	nodeCertificateLifetime = 5 * 365 * 24 * time.Hour
)

// CreateNodeCertificate creates a durable public certificate for the supplied
// protected Node key. The same Ed25519 key continues to be the Node's signing
// key; no private certificate material is persisted in the Node record.
func CreateNodeCertificate(nodeID string, privateKey ed25519.PrivateKey, now time.Time) (tls.Certificate, string, error) {
	if len(privateKey) != ed25519.PrivateKeySize {
		return tls.Certificate{}, "", errors.New("Node certificate requires a valid Ed25519 private key")
	}
	identityURI, err := NodeIdentityURI(nodeID)
	if err != nil {
		return tls.Certificate{}, "", err
	}
	if now.IsZero() {
		now = time.Now().UTC()
	}
	serialLimit := new(big.Int).Lsh(big.NewInt(1), 128)
	serial, err := rand.Int(rand.Reader, serialLimit)
	if err != nil {
		return tls.Certificate{}, "", fmt.Errorf("generate Node certificate serial: %w", err)
	}
	if serial.Sign() == 0 {
		serial = big.NewInt(1)
	}
	template := &x509.Certificate{
		SerialNumber:          serial,
		Subject:               pkix.Name{CommonName: nodeID},
		NotBefore:             now.Add(-time.Minute),
		NotAfter:              now.Add(nodeCertificateLifetime),
		DNSNames:              []string{NodeCertificateServerName},
		URIs:                  []*url.URL{identityURI},
		KeyUsage:              x509.KeyUsageDigitalSignature | x509.KeyUsageCertSign,
		ExtKeyUsage:           []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth, x509.ExtKeyUsageServerAuth},
		BasicConstraintsValid: true,
		IsCA:                  true,
		MaxPathLen:            0,
		MaxPathLenZero:        true,
	}
	publicKey := privateKey.Public().(ed25519.PublicKey)
	der, err := x509.CreateCertificate(rand.Reader, template, template, publicKey, privateKey)
	if err != nil {
		return tls.Certificate{}, "", fmt.Errorf("create Node certificate: %w", err)
	}
	certificate, err := x509.ParseCertificate(der)
	if err != nil {
		return tls.Certificate{}, "", fmt.Errorf("parse created Node certificate: %w", err)
	}
	encoded := base64.RawStdEncoding.EncodeToString(der)
	if err := ValidateNodeCertificate(encoded, nodeID, publicKey, now); err != nil {
		return tls.Certificate{}, "", fmt.Errorf("validate created Node certificate: %w", err)
	}
	return tls.Certificate{Certificate: [][]byte{der}, PrivateKey: privateKey, Leaf: certificate}, encoded, nil
}

// TLSCertificate reconstructs a TLS certificate from a durable public Node
// certificate and a protected local Node key.
func TLSCertificate(encoded string, privateKey ed25519.PrivateKey) (tls.Certificate, error) {
	if len(privateKey) != ed25519.PrivateKeySize {
		return tls.Certificate{}, errors.New("Node certificate requires a valid Ed25519 private key")
	}
	certificate, err := ParseNodeCertificate(encoded)
	if err != nil {
		return tls.Certificate{}, err
	}
	certificatePublicKey, ok := certificate.PublicKey.(ed25519.PublicKey)
	if !ok || !bytes.Equal(certificatePublicKey, privateKey.Public().(ed25519.PublicKey)) {
		return tls.Certificate{}, errors.New("Node certificate does not match the local Node key")
	}
	return tls.Certificate{Certificate: [][]byte{append([]byte(nil), certificate.Raw...)}, PrivateKey: privateKey, Leaf: certificate}, nil
}

// ParseNodeCertificate decodes the bounded public certificate representation
// stored on a Node identity or paired Node record.
func ParseNodeCertificate(encoded string) (*x509.Certificate, error) {
	if encoded == "" {
		return nil, errors.New("Node RPC certificate is required")
	}
	der, err := base64.RawStdEncoding.DecodeString(encoded)
	if err != nil || len(der) == 0 || len(der) > maxNodeCertificateBytes {
		return nil, errors.New("Node RPC certificate is invalid")
	}
	certificate, err := x509.ParseCertificate(der)
	if err != nil {
		return nil, fmt.Errorf("parse Node RPC certificate: %w", err)
	}
	return certificate, nil
}

// ValidateNodeCertificate confirms that a paired Node's public certificate is
// self-consistent, currently usable, and binds exactly the expected Node ID
// and Ed25519 public key.
func ValidateNodeCertificate(encoded, nodeID string, publicKey ed25519.PublicKey, now time.Time) error {
	if len(publicKey) != ed25519.PublicKeySize {
		return errors.New("Node certificate requires a valid Ed25519 public key")
	}
	certificate, err := ParseNodeCertificate(encoded)
	if err != nil {
		return err
	}
	certificateNodeID, err := NodeIDFromCertificate(certificate)
	if err != nil {
		return err
	}
	if certificateNodeID != nodeID {
		return fmt.Errorf("Node RPC certificate targets %q, expected %q", certificateNodeID, nodeID)
	}
	certificatePublicKey, ok := certificate.PublicKey.(ed25519.PublicKey)
	if !ok || !bytes.Equal(certificatePublicKey, publicKey) {
		return errors.New("Node RPC certificate does not match the Node public key")
	}
	if err := certificate.CheckSignatureFrom(certificate); err != nil {
		return fmt.Errorf("Node RPC certificate signature is invalid: %w", err)
	}
	if now.IsZero() {
		now = time.Now().UTC()
	}
	if now.Before(certificate.NotBefore) || !now.Before(certificate.NotAfter) {
		return errors.New("Node RPC certificate is not currently valid")
	}
	if !certificateHasDNSName(certificate, NodeCertificateServerName) {
		return errors.New("Node RPC certificate is missing the Xallet RPC server name")
	}
	if !certificateSupportsNodeRPC(certificate) {
		return errors.New("Node RPC certificate is not valid for client and server authentication")
	}
	return nil
}

func certificateHasDNSName(certificate *x509.Certificate, expected string) bool {
	if certificate == nil {
		return false
	}
	for _, value := range certificate.DNSNames {
		if value == expected {
			return true
		}
	}
	return false
}

func certificateSupportsNodeRPC(certificate *x509.Certificate) bool {
	if certificate == nil || certificate.KeyUsage&x509.KeyUsageDigitalSignature == 0 {
		return false
	}
	var client, server bool
	for _, usage := range certificate.ExtKeyUsage {
		switch usage {
		case x509.ExtKeyUsageAny:
			return true
		case x509.ExtKeyUsageClientAuth:
			client = true
		case x509.ExtKeyUsageServerAuth:
			server = true
		}
	}
	return client && server
}

// CertificatePool returns a trust pool whose entries are the exact public
// certificates exchanged during pairing.
func CertificatePool(encoded ...string) (*x509.CertPool, error) {
	pool := x509.NewCertPool()
	for _, value := range encoded {
		certificate, err := ParseNodeCertificate(value)
		if err != nil {
			return nil, err
		}
		pool.AddCert(certificate)
	}
	return pool, nil
}
