package pluginprotocol

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
)

// ConfigPresent reports whether raw contains a Package configuration object.
// An omitted or explicit null config means that the driver should use its
// defaults. All other values are considered present so malformed values are
// reported by ValidateConfig instead of being silently ignored.
func ConfigPresent(raw []byte) bool {
	trimmed := bytes.TrimSpace(raw)
	return len(raw) > 0 && !bytes.Equal(trimmed, []byte("null"))
}

// ValidateConfig checks the driver-neutral part of a Package configuration.
// The kernel owns this envelope check; the selected driver owns the typed
// fields and their semantics.
func ValidateConfig(raw []byte) error {
	if !ConfigPresent(raw) {
		return nil
	}
	var object map[string]json.RawMessage
	if err := decodeSingleJSON(raw, &object, false); err != nil {
		return fmt.Errorf("Package config must be a JSON object: %w", err)
	}
	if object == nil {
		return fmt.Errorf("Package config must be a JSON object")
	}
	return nil
}

// DecodeConfig strictly decodes driver-owned configuration. Drivers should
// use a concrete struct as target so a typo in registry data cannot silently
// change the driver's behavior. Unknown driver fields and trailing JSON are
// rejected.
func DecodeConfig(raw []byte, target any) error {
	if !ConfigPresent(raw) {
		return nil
	}
	if target == nil {
		return fmt.Errorf("Package config target is required")
	}
	if err := ValidateConfig(raw); err != nil {
		return err
	}
	if err := decodeSingleJSON(raw, target, true); err != nil {
		return fmt.Errorf("decode Package config: %w", err)
	}
	return nil
}

func decodeSingleJSON(raw []byte, target any, disallowUnknownFields bool) error {
	decoder := json.NewDecoder(bytes.NewReader(raw))
	if disallowUnknownFields {
		decoder.DisallowUnknownFields()
	}
	if err := decoder.Decode(target); err != nil {
		return err
	}
	var trailing any
	if err := decoder.Decode(&trailing); err != io.EOF {
		if err == nil {
			return fmt.Errorf("multiple JSON values are not allowed")
		}
		return err
	}
	return nil
}
