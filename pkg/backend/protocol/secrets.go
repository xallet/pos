package protocol

import (
	"fmt"
	"regexp"
)

// SecretReference identifies secret material without carrying its value. The
// host resolves the reference only for the authorized Package process.
type SecretReference struct {
	Name       string `json:"name" yaml:"name"`
	Capability string `json:"capability" yaml:"capability"`
	Required   bool   `json:"required,omitempty" yaml:"required,omitempty"`
}

var secretNamePattern = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

func (reference SecretReference) Validate() error {
	if !secretNamePattern.MatchString(reference.Name) {
		return fmt.Errorf("secret reference name %q is invalid", reference.Name)
	}
	if reference.Capability == "" {
		return fmt.Errorf("secret reference %q requires a capability", reference.Name)
	}
	return nil
}

func ValidateSecretReferences(values []SecretReference) error {
	seen := make(map[string]struct{}, len(values))
	for _, reference := range values {
		if err := reference.Validate(); err != nil {
			return err
		}
		if _, exists := seen[reference.Name]; exists {
			return fmt.Errorf("secret reference %q is declared more than once", reference.Name)
		}
		seen[reference.Name] = struct{}{}
	}
	return nil
}
