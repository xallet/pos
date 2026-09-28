package httpinterface

import _ "embed"

// openAPIV1 is the public HTTP Interface Package's V1 contract. Keeping the
// document here means the runtime only serves the interface artifact; it does
// not own the wire contract.
//
//go:embed openapi_v1.json
var openAPIV1 []byte

// OpenAPIV1 returns a copy of the public V1 OpenAPI document so callers cannot
// mutate the package-owned contract.
func OpenAPIV1() []byte {
	return append([]byte(nil), openAPIV1...)
}
