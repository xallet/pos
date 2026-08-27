// Package packageprobe contains generic native candidate discovery mechanics
// for a registry-configured Package Observer. It has no knowledge of a
// software family; Package identity, roles, capabilities, and relationships
// come from the selected Package configuration.
package packageprobe

import (
	"fmt"
	"os"
	"os/exec"
	"sort"
	"strings"

	packageprotocol "github.com/akive/xallet/backend/protocol"
	pluginprotocol "github.com/akive/xallet/backend/protocol/plugin"
)

// PackageDefinition describes a Package that becomes visible when its parent
// candidate is found. It is declarative metadata, not an inferred type.
type PackageDefinition struct {
	PackageID    string   `json:"packageId"`
	Name         string   `json:"name"`
	Kind         string   `json:"kind,omitempty"`
	SourceKind   string   `json:"sourceKind,omitempty"`
	Roles        []string `json:"roles"`
	Capabilities []string `json:"capabilities"`
}

func (definition PackageDefinition) Validate(label string) error {
	label = strings.TrimSpace(label)
	if label == "" {
		label = "Package"
	}
	if strings.TrimSpace(definition.PackageID) == "" {
		return fmt.Errorf("%s packageId is required", label)
	}
	if strings.TrimSpace(definition.Name) == "" {
		return fmt.Errorf("%s %s name is required", label, definition.PackageID)
	}
	if len(definition.Roles) == 0 {
		return fmt.Errorf("%s %s requires at least one role", label, definition.PackageID)
	}
	return nil
}

// RelationshipDefinition describes an edge between the candidate Package or
// one of its related Packages. From defaults to the candidate Package ID.
type RelationshipDefinition struct {
	From       string   `json:"from,omitempty"`
	Kind       string   `json:"kind"`
	Target     string   `json:"target"`
	Evidence   []string `json:"evidence,omitempty"`
	Confidence string   `json:"confidence,omitempty"`
}

func (definition RelationshipDefinition) Validate() error {
	kind := packageprotocol.PackageRelationshipKind(strings.TrimSpace(definition.Kind))
	if err := (packageprotocol.PackageRelationship{Kind: kind, Target: definition.Target}).Validate(); err != nil {
		return err
	}
	if strings.ContainsAny(definition.From, "\r\n") {
		return fmt.Errorf("Package relationship source contains a line break")
	}
	return nil
}

// Candidate describes how to discover one Package. The observer checks only
// the declared paths or executable names; it does not identify software from
// a filename, process name, or hardcoded family catalog.
type Candidate struct {
	PackageID       string                   `json:"packageId"`
	Name            string                   `json:"name"`
	Kind            string                   `json:"kind,omitempty"`
	SourceKind      string                   `json:"sourceKind,omitempty"`
	Roles           []string                 `json:"roles"`
	Capabilities    []string                 `json:"capabilities"`
	Paths           []string                 `json:"paths"`
	RelatedPackages []PackageDefinition      `json:"relatedPackages,omitempty"`
	Relationships   []RelationshipDefinition `json:"relationships,omitempty"`
}

func (candidate Candidate) definition() PackageDefinition {
	return PackageDefinition{
		PackageID: candidate.PackageID, Name: candidate.Name, Kind: candidate.Kind,
		SourceKind: candidate.SourceKind, Roles: append([]string(nil), candidate.Roles...),
		Capabilities: append([]string(nil), candidate.Capabilities...),
	}
}

func (candidate Candidate) Validate() error {
	if err := candidate.definition().Validate("candidate"); err != nil {
		return err
	}
	if len(candidate.Paths) == 0 {
		return fmt.Errorf("candidate %s requires a path or executable", candidate.PackageID)
	}
	for _, path := range candidate.Paths {
		if strings.TrimSpace(path) == "" {
			return fmt.Errorf("candidate %s contains an empty path", candidate.PackageID)
		}
	}
	known := map[string]struct{}{strings.ToLower(strings.TrimSpace(candidate.PackageID)): {}}
	for _, related := range candidate.RelatedPackages {
		if err := related.Validate("related Package"); err != nil {
			return err
		}
		id := strings.ToLower(strings.TrimSpace(related.PackageID))
		if _, exists := known[id]; exists {
			return fmt.Errorf("candidate %s declares Package %q more than once", candidate.PackageID, related.PackageID)
		}
		known[id] = struct{}{}
	}
	for _, relationship := range candidate.Relationships {
		if err := relationship.Validate(); err != nil {
			return fmt.Errorf("candidate %s relationship: %w", candidate.PackageID, err)
		}
		from := strings.ToLower(strings.TrimSpace(relationship.From))
		if from != "" {
			if _, exists := known[from]; !exists {
				return fmt.Errorf("candidate %s relationship source %q is not declared", candidate.PackageID, relationship.From)
			}
		}
		if _, exists := known[strings.ToLower(strings.TrimSpace(relationship.Target))]; !exists {
			return fmt.Errorf("candidate %s relationship target %q is not declared", candidate.PackageID, relationship.Target)
		}
	}
	return nil
}

type Config struct {
	Candidates []Candidate
	LookPath   func(string) (string, error)
	PathExists func(string) bool
}

type Probe struct {
	config Config
}

func New(config Config) Probe {
	if config.LookPath == nil {
		config.LookPath = exec.LookPath
	}
	if config.PathExists == nil {
		config.PathExists = func(path string) bool {
			_, err := os.Stat(path)
			return err == nil
		}
	}
	return Probe{config: config}
}

func (p Probe) Observe() pluginprotocol.Observation {
	packages := make([]pluginprotocol.PackageObservation, 0, len(p.config.Candidates))
	relations := make([]pluginprotocol.PackageRelationObservation, 0)
	seenPackages := make(map[string]struct{})

	for _, candidate := range p.config.Candidates {
		if !p.available(candidate.Paths) {
			continue
		}
		candidateID := strings.TrimSpace(candidate.PackageID)
		if candidateID == "" {
			continue
		}
		availableIDs := map[string]struct{}{strings.ToLower(candidateID): {}}
		p.appendPackage(&packages, seenPackages, candidate.definition())
		for _, related := range candidate.RelatedPackages {
			availableIDs[strings.ToLower(strings.TrimSpace(related.PackageID))] = struct{}{}
			p.appendPackage(&packages, seenPackages, related)
		}
		for _, relationship := range candidate.Relationships {
			from := strings.TrimSpace(relationship.From)
			if from == "" {
				from = candidateID
			}
			if _, exists := availableIDs[strings.ToLower(from)]; !exists {
				continue
			}
			if _, exists := availableIDs[strings.ToLower(strings.TrimSpace(relationship.Target))]; !exists {
				continue
			}
			relations = append(relations, pluginprotocol.PackageRelationObservation{
				From: from, To: strings.TrimSpace(relationship.Target), Kind: strings.TrimSpace(relationship.Kind),
				Evidence: append([]string(nil), relationship.Evidence...), Confidence: relationship.Confidence,
			})
		}
	}

	sort.Slice(packages, func(i, j int) bool { return packages[i].ID < packages[j].ID })
	sort.Slice(relations, func(i, j int) bool {
		if relations[i].From == relations[j].From {
			if relations[i].To == relations[j].To {
				return relations[i].Kind < relations[j].Kind
			}
			return relations[i].To < relations[j].To
		}
		return relations[i].From < relations[j].From
	})
	return pluginprotocol.Observation{
		ResourceCount: len(packages), ReadyCount: len(packages), Packages: packages, Relations: relations,
	}
}

func (p Probe) appendPackage(packages *[]pluginprotocol.PackageObservation, seen map[string]struct{}, definition PackageDefinition) {
	id := strings.TrimSpace(definition.PackageID)
	if id == "" {
		return
	}
	key := strings.ToLower(id)
	if _, exists := seen[key]; exists {
		return
	}
	seen[key] = struct{}{}
	*packages = append(*packages, pluginprotocol.PackageObservation{
		ID: id, Name: definition.Name, Kind: definition.Kind, SourceKind: definition.SourceKind,
		Roles: append([]string(nil), definition.Roles...), Status: "available", Health: "available", Ready: true,
		Capabilities: append([]string(nil), definition.Capabilities...),
	})
}

func (p Probe) available(paths []string) bool {
	for _, path := range paths {
		path = strings.TrimSpace(path)
		if path == "" {
			continue
		}
		if strings.ContainsAny(path, `/\\`) {
			if p.config.PathExists(path) {
				return true
			}
			continue
		}
		if _, err := p.config.LookPath(path); err == nil {
			return true
		}
	}
	return false
}
