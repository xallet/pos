package provideradapter

import "testing"

func TestTerraformObservationNormalizesResourcesAndSafeEndpoint(t *testing.T) {
	result := TerraformObservation([]byte(`{"values":{"outputs":{"public_url":{"sensitive":false,"value":"https://example.test"},"secret_url":{"sensitive":true,"value":"https://secret.test"}},"root_module":{"resources":[{"address":"cloudflare_worker.demo"}],"child_modules":[{"resources":[{"address":"vercel_project.demo"}]}]}}}`))
	if result.Status != "running" || result.Endpoint != "https://example.test" || result.Observation == nil || result.Observation.ResourceCount != 2 || result.NativeID != "cloudflare_worker.demo" {
		t.Fatalf("unexpected terraform observation: %+v", result)
	}
}

func TestKubernetesObservationNormalizesResourcesAndReadiness(t *testing.T) {
	result := KubernetesObservation([]byte(`{"items":[{"kind":"Deployment","metadata":{"uid":"deployment-1","name":"api","namespace":"default"},"spec":{"replicas":3},"status":{"readyReplicas":2}},{"kind":"Service","metadata":{"uid":"service-1","name":"api","namespace":"default"},"status":{"loadBalancer":{"ingress":[{"hostname":"api.example.test"}]}}}]}`))
	if result.Status != "running" || result.Endpoint != "api.example.test" || result.Observation == nil || result.Observation.ResourceCount != 2 || result.Observation.DesiredCount != 4 || result.Observation.ReadyCount != 2 {
		t.Fatalf("unexpected kubernetes observation: %+v", result)
	}
}

func TestObservationFallbackDoesNotReturnProviderPayload(t *testing.T) {
	result := TerraformObservation([]byte(`{"invalid":`))
	if result.Output != "" || result.Status != "unknown" {
		t.Fatalf("observation fallback leaked provider output: %+v", result)
	}
}
