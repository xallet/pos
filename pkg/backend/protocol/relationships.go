package protocol

import (
	"fmt"
	"strings"
)

// PackageRelationshipKind is the canonical vocabulary for edges between
// Xallet Packages and the software objects they compose.
type PackageRelationshipKind string

const (
	RelationshipProvides PackageRelationshipKind = "provides"
	RelationshipRequires PackageRelationshipKind = "requires"
	RelationshipHosts    PackageRelationshipKind = "hosts"
	RelationshipCreates  PackageRelationshipKind = "creates"
	RelationshipContains PackageRelationshipKind = "contains"
	RelationshipObserves PackageRelationshipKind = "observes"
	RelationshipUses     PackageRelationshipKind = "uses"
)

// PackageRelationship is a directed edge declared or observed at the
// Package boundary. Target is an Xallet graph identity, such as a Package,
// Worker, or Container ID. Capabilities and role requirements remain
// structured in Requirement when a relationship does not name one object.
type PackageRelationship struct {
	Kind   PackageRelationshipKind `json:"kind" yaml:"kind"`
	Target string                  `json:"target" yaml:"target"`
}

// GraphRelationship is the wire-neutral directed edge used by the kernel
// graph. PackageRelationship is the declaration form used by manifests;
// GraphRelationship adds the observed source identity.
type GraphRelationship struct {
	From string                  `json:"from" yaml:"from"`
	To   string                  `json:"to" yaml:"to"`
	Kind PackageRelationshipKind `json:"kind" yaml:"kind"`
}

func (relationship GraphRelationship) Validate() error {
	if strings.TrimSpace(relationship.From) == "" || strings.TrimSpace(relationship.To) == "" {
		return fmt.Errorf("graph relationship requires from and to identities")
	}
	if relationship.From == relationship.To {
		return fmt.Errorf("graph relationship cannot point to itself")
	}
	return (PackageRelationship{Kind: relationship.Kind, Target: relationship.To}).Validate()
}

func (relationship PackageRelationship) Validate() error {
	if !relationshipKindValid(relationship.Kind) {
		return fmt.Errorf("unsupported Package relationship %q", relationship.Kind)
	}
	if strings.TrimSpace(relationship.Target) == "" {
		return fmt.Errorf("Package relationship %q requires a target", relationship.Kind)
	}
	if strings.ContainsAny(relationship.Target, "\r\n") {
		return fmt.Errorf("Package relationship %q target contains a line break", relationship.Kind)
	}
	return nil
}

func PackageRelationshipKinds() []PackageRelationshipKind {
	return []PackageRelationshipKind{
		RelationshipProvides,
		RelationshipRequires,
		RelationshipHosts,
		RelationshipCreates,
		RelationshipContains,
		RelationshipObserves,
		RelationshipUses,
	}
}

func relationshipKindValid(kind PackageRelationshipKind) bool {
	switch kind {
	case RelationshipProvides, RelationshipRequires, RelationshipHosts,
		RelationshipCreates, RelationshipContains, RelationshipObserves,
		RelationshipUses:
		return true
	default:
		return false
	}
}
