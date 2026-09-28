package installerprobe

import (
	"bytes"
	"encoding/json"
	"io"
	"sort"
	"strings"
)

// nixProfileEntry is the privacy-safe subset of a nix profile element that
// can be exposed as an installation observation. Store paths are intentionally
// ignored because they are host-private paths, not package identity.
type nixProfileEntry struct {
	Name        string `json:"name"`
	AttrPath    string `json:"attrPath"`
	OriginalURL string `json:"originalUrl"`
	Active      *bool  `json:"active"`
}

type nixProfileDocument struct {
	Elements []nixProfileEntry `json:"elements"`
}

type nixInstallation struct {
	Name    string
	Version string
}

func parseNixProfileEntries(output []byte) []nixInstallation {
	decoder := json.NewDecoder(bytes.NewReader(output))
	entries := make([]nixInstallation, 0)
	for {
		var document nixProfileDocument
		if err := decoder.Decode(&document); err != nil {
			if err == io.EOF {
				break
			}
			return nil
		}
		for _, element := range document.Elements {
			if element.Active != nil && !*element.Active {
				continue
			}
			name := strings.TrimSpace(element.Name)
			if name == "" {
				name = nixProfileName(element.AttrPath)
			}
			if name == "" {
				continue
			}
			version := strings.TrimSpace(element.OriginalURL)
			if version == "" {
				version = "installed"
			}
			entries = append(entries, nixInstallation{Name: name, Version: version})
		}
	}
	sort.Slice(entries, func(i, j int) bool {
		if entries[i].Name == entries[j].Name {
			return entries[i].Version < entries[j].Version
		}
		return entries[i].Name < entries[j].Name
	})
	return entries
}

func nixProfileName(attrPath string) string {
	parts := strings.Split(strings.TrimSpace(attrPath), ".")
	if len(parts) == 0 {
		return ""
	}
	return strings.TrimSpace(parts[len(parts)-1])
}
