// Package ingress defines the provider-neutral contract for Entity ingress
// provisioning. DNS and certificate mechanics belong to separately installed
// Organizer Packages; xalletd supplies the scoped intent and stores only the
// normalized result.
package ingress

import (
	"fmt"
	"strings"
	"time"

	packageprotocol "github.com/akive/xallet/backend/protocol"
)

const Version = "xallet.ingress.v1"

const (
	OperationDNSEnsure             = "dns.ensure"
	OperationDNSRemove             = "dns.remove"
	OperationCertificateProvision  = "certificate.provision"
	OperationCertificateRenew      = "certificate.renew"
	OperationCertificateRevoke     = "certificate.revoke"
	CapabilityDNSManage            = "ingress.dns.manage"
	CapabilityCertificateProvision = "ingress.certificate.provision"
)

const (
	StatusPending = "pending"
	StatusReady   = "ready"
	StatusBlocked = "blocked"
	StatusFailed  = "failed"
	StatusRevoked = "revoked"
)

// Request is scoped to one Entity ingress and one selected Organizer Package.
// It contains no certificate private key, ACME account material, DNS token, or
// provider-native request body.
type Request struct {
	Protocol    string                            `json:"protocol"`
	RequestID   string                            `json:"requestId"`
	Operation   string                            `json:"operation"`
	EntityID    string                            `json:"entityId"`
	IngressID   string                            `json:"ingressId"`
	PackageID   string                            `json:"packageId"`
	NodeID      string                            `json:"nodeId"`
	ApprovalID  string                            `json:"approvalId,omitempty"`
	Capability  string                            `json:"capability"`
	Hostname    string                            `json:"hostname"`
	PathPrefix  string                            `json:"pathPrefix,omitempty"`
	TLSMode     string                            `json:"tlsMode,omitempty"`
	DNS         *DNSRecordSpec                    `json:"dns,omitempty"`
	Certificate *CertificateSpec                  `json:"certificate,omitempty"`
	SecretRefs  []packageprotocol.SecretReference `json:"secretRefs,omitempty"`
	Deadline    time.Time                         `json:"deadline,omitempty"`
}

type DNSRecordSpec struct {
	Type   string `json:"type"`
	Name   string `json:"name"`
	Target string `json:"target"`
}

type CertificateSpec struct {
	DNSNames   []string `json:"dnsNames"`
	SecretName string   `json:"secretName"`
}

type DNSObservation struct {
	Status     string    `json:"status"`
	Type       string    `json:"type,omitempty"`
	Name       string    `json:"name,omitempty"`
	Target     string    `json:"target,omitempty"`
	ObservedAt time.Time `json:"observedAt,omitempty"`
	Message    string    `json:"message,omitempty"`
}

type CertificateObservation struct {
	Status     string    `json:"status"`
	SecretName string    `json:"secretName,omitempty"`
	DNSNames   []string  `json:"dnsNames,omitempty"`
	NotBefore  time.Time `json:"notBefore,omitempty"`
	NotAfter   time.Time `json:"notAfter,omitempty"`
	ObservedAt time.Time `json:"observedAt,omitempty"`
	Message    string    `json:"message,omitempty"`
}

type Response struct {
	Protocol    string                  `json:"protocol"`
	RequestID   string                  `json:"requestId"`
	OK          bool                    `json:"ok"`
	Error       string                  `json:"error,omitempty"`
	Status      string                  `json:"status,omitempty"`
	Message     string                  `json:"message,omitempty"`
	DNS         *DNSObservation         `json:"dns,omitempty"`
	Certificate *CertificateObservation `json:"certificate,omitempty"`
}

func NewRequest(requestID, operation string) Request {
	return Request{Protocol: Version, RequestID: strings.TrimSpace(requestID), Operation: operation}
}

func (request Request) Validate() error {
	if request.Protocol != Version {
		return fmt.Errorf("unsupported ingress protocol %q", request.Protocol)
	}
	if strings.TrimSpace(request.RequestID) == "" {
		return fmt.Errorf("ingress request id is required")
	}
	if strings.TrimSpace(request.EntityID) == "" || strings.TrimSpace(request.IngressID) == "" {
		return fmt.Errorf("ingress request requires entity and ingress identity")
	}
	if strings.TrimSpace(request.PackageID) == "" || strings.TrimSpace(request.NodeID) == "" {
		return fmt.Errorf("ingress request requires Package and Node identity")
	}
	if strings.TrimSpace(request.Hostname) == "" || !validHostname(request.Hostname) {
		return fmt.Errorf("ingress hostname must be a DNS hostname")
	}
	if strings.TrimSpace(request.Capability) == "" {
		return fmt.Errorf("ingress capability is required")
	}
	switch request.Operation {
	case OperationDNSEnsure:
		if request.Capability != CapabilityDNSManage || request.DNS == nil {
			return fmt.Errorf("dns.ensure requires %s and a DNS record", CapabilityDNSManage)
		}
	case OperationDNSRemove:
		if request.Capability != CapabilityDNSManage {
			return fmt.Errorf("dns.remove requires %s", CapabilityDNSManage)
		}
	case OperationCertificateProvision, OperationCertificateRenew:
		if request.Capability != CapabilityCertificateProvision || request.Certificate == nil {
			return fmt.Errorf("%s requires %s and a certificate", request.Operation, CapabilityCertificateProvision)
		}
	case OperationCertificateRevoke:
		if request.Capability != CapabilityCertificateProvision {
			return fmt.Errorf("certificate.revoke requires %s", CapabilityCertificateProvision)
		}
	default:
		return fmt.Errorf("unsupported ingress operation %q", request.Operation)
	}
	if err := packageprotocol.ValidateSecretReferences(request.SecretRefs); err != nil {
		return fmt.Errorf("ingress request: %w", err)
	}
	if request.DNS != nil && strings.TrimSpace(request.DNS.Name) != "" && !validHostname(request.DNS.Name) {
		return fmt.Errorf("ingress DNS record name must be a DNS hostname")
	}
	if request.Certificate != nil {
		if strings.TrimSpace(request.Certificate.SecretName) == "" {
			return fmt.Errorf("certificate secret name is required")
		}
		if len(request.Certificate.DNSNames) == 0 {
			return fmt.Errorf("certificate requires at least one DNS name")
		}
		for _, name := range request.Certificate.DNSNames {
			if !validHostname(name) {
				return fmt.Errorf("certificate DNS name must be a DNS hostname")
			}
		}
	}
	return nil
}

func (response Response) Validate(request Request) error {
	if response.Protocol != Version {
		return fmt.Errorf("unsupported ingress response protocol %q", response.Protocol)
	}
	if response.RequestID != request.RequestID {
		return fmt.Errorf("ingress response request id %q does not match %q", response.RequestID, request.RequestID)
	}
	if response.OK && response.Error != "" {
		return fmt.Errorf("successful ingress response contains an error")
	}
	if !response.OK && strings.TrimSpace(response.Error) == "" {
		return fmt.Errorf("failed ingress response is missing an error")
	}
	if response.Status != "" && !validStatus(response.Status) {
		return fmt.Errorf("unsupported ingress response status %q", response.Status)
	}
	return nil
}

func NewResponse(request Request, status, message string) Response {
	return Response{Protocol: Version, RequestID: request.RequestID, OK: true, Status: status, Message: message}
}

func ErrorResponse(request Request, err error) Response {
	message := "ingress Package request failed"
	if err != nil {
		message = err.Error()
	}
	return Response{Protocol: Version, RequestID: request.RequestID, OK: false, Status: StatusFailed, Error: message}
}

func validStatus(status string) bool {
	switch status {
	case StatusPending, StatusReady, StatusBlocked, StatusFailed, StatusRevoked:
		return true
	default:
		return false
	}
}

func validHostname(value string) bool {
	value = strings.ToLower(strings.TrimSpace(value))
	if len(value) == 0 || len(value) > 253 || strings.HasPrefix(value, ".") || strings.HasSuffix(value, ".") {
		return false
	}
	for _, label := range strings.Split(value, ".") {
		if len(label) == 0 || len(label) > 63 || strings.HasPrefix(label, "-") || strings.HasSuffix(label, "-") {
			return false
		}
		for _, character := range label {
			if (character < 'a' || character > 'z') && (character < '0' || character > '9') && character != '-' {
				return false
			}
		}
	}
	return true
}
