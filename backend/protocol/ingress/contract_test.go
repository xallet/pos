package ingress

import (
	"testing"
)

func TestRequestValidatesScopedDNSIntent(t *testing.T) {
	request := NewRequest("dns-1", OperationDNSEnsure)
	request.EntityID = "entity-1"
	request.IngressID = "ingress-1"
	request.PackageID = "xallet.dns"
	request.NodeID = "node-1"
	request.Capability = CapabilityDNSManage
	request.Hostname = "api.example.test"
	request.DNS = &DNSRecordSpec{Type: "A", Name: "api.example.test", Target: "203.0.113.10"}
	if err := request.Validate(); err != nil {
		t.Fatal(err)
	}
	request.DNS.Name = "../private"
	if err := request.Validate(); err == nil {
		t.Fatal("expected unsafe DNS name to be rejected")
	}
}

func TestCertificateRequestRejectsSecretMaterialAndInvalidResponse(t *testing.T) {
	request := NewRequest("cert-1", OperationCertificateProvision)
	request.EntityID = "entity-1"
	request.IngressID = "ingress-1"
	request.PackageID = "xallet.acme"
	request.NodeID = "node-1"
	request.Capability = CapabilityCertificateProvision
	request.Hostname = "api.example.test"
	request.Certificate = &CertificateSpec{DNSNames: []string{"api.example.test"}, SecretName: "entity-ingress-cert"}
	if err := request.Validate(); err != nil {
		t.Fatal(err)
	}
	response := Response{Protocol: Version, RequestID: request.RequestID, OK: true, Status: StatusReady}
	if err := response.Validate(request); err != nil {
		t.Fatal(err)
	}
	response = NewResponse(request, StatusReady, "certificate is ready")
	if err := response.Validate(request); err != nil || response.Message != "certificate is ready" {
		t.Fatalf("unexpected normalized response: %+v err=%v", response, err)
	}
	response.OK = false
	if err := response.Validate(request); err == nil {
		t.Fatal("expected failed response without error to be rejected")
	}
}
