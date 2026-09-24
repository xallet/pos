package kernel

import (
	"fmt"
	"strings"
)

// PocketItemKind is the provider-neutral product shape of a Pocket Item.
// Container is an isolation choice, not a Package role; it becomes a Load
// only when a Manager materializes it for execution.
type PocketItemKind string

const (
	PocketItemNetwork     PocketItemKind = "network"
	PocketItemStorage     PocketItemKind = "storage"
	PocketItemDisplay     PocketItemKind = "display"
	PocketItemWorker      PocketItemKind = "worker"
	PocketItemContainer   PocketItemKind = "container"
	PocketItemVirtualizer PocketItemKind = "virtualizer"
	PocketItemOrganizer   PocketItemKind = "organizer"
)

type PocketItemGroup string

const (
	PocketItemGroupCore PocketItemGroup = "core"
	PocketItemGroupEdge PocketItemGroup = "edge"
)

// PocketUse is a named dependency on another Pocket Item. Provider-specific
// mounts, commands, and connection payloads stay outside this Kernel shape.
type PocketUse struct {
	Kind   PocketItemKind `json:"kind"`
	Target string         `json:"target"`
}

type PocketItem struct {
	ID            string          `json:"id"`
	Group         PocketItemGroup `json:"group"`
	Kind          PocketItemKind  `json:"kind"`
	DesiredStatus string          `json:"desiredStatus,omitempty"`
	Uses          []PocketUse     `json:"uses,omitempty"`
}

type Pocket struct {
	ID       string       `json:"id"`
	EntityID string       `json:"entityId,omitempty"`
	Name     string       `json:"name,omitempty"`
	Items    []PocketItem `json:"items"`
}

// Validate checks only the portable Pocket contract. Native runner details,
// provider names, credentials, and placement mechanics remain runtime or
// Package concerns.
func (p Pocket) Validate() error {
	if strings.TrimSpace(p.ID) == "" {
		return fmt.Errorf("Pocket requires an id")
	}
	items := make(map[string]PocketItem, len(p.Items))
	for _, item := range p.Items {
		item.ID = strings.TrimSpace(item.ID)
		if item.ID == "" {
			return fmt.Errorf("Pocket Item requires an id")
		}
		if _, exists := items[item.ID]; exists {
			return fmt.Errorf("Pocket contains duplicate Item %s", item.ID)
		}
		if !validPocketItemKind(item.Kind) {
			return fmt.Errorf("Pocket Item %s has unsupported kind %q", item.ID, item.Kind)
		}
		if item.Group == "" {
			if isPocketCoreKind(item.Kind) {
				item.Group = PocketItemGroupCore
			} else {
				item.Group = PocketItemGroupEdge
			}
		}
		if (isPocketCoreKind(item.Kind) && item.Group != PocketItemGroupCore) || (!isPocketCoreKind(item.Kind) && item.Group != PocketItemGroupEdge) {
			return fmt.Errorf("Pocket Item %s kind %q must be in its canonical group", item.ID, item.Kind)
		}
		if item.DesiredStatus != "" && item.DesiredStatus != "running" && item.DesiredStatus != "stopped" {
			return fmt.Errorf("Pocket Item %s has unsupported desired status %q", item.ID, item.DesiredStatus)
		}
		items[item.ID] = item
	}
	for _, item := range items {
		for _, use := range item.Uses {
			use.Target = strings.TrimSpace(use.Target)
			if use.Target == "" {
				return fmt.Errorf("Pocket Item %s has a use without a target", item.ID)
			}
			target, exists := items[use.Target]
			if !exists {
				return fmt.Errorf("Pocket Item %s uses unknown Item %s", item.ID, use.Target)
			}
			if use.Kind != target.Kind {
				return fmt.Errorf("Pocket Item %s uses Item %s as %s, but it is %s", item.ID, use.Target, use.Kind, target.Kind)
			}
			if !isPocketCoreKind(use.Kind) {
				return fmt.Errorf("Pocket Item %s can use only a core Item", item.ID)
			}
		}
	}
	return nil
}

// MaterializedLoadIntents derives the live execution units from a Pocket.
// Core foundations and Organizer coordination are stateful control objects;
// Worker, Container, and Virtualizer Items become live Loads.
func (p Pocket) MaterializedLoadIntents() ([]LoadIntent, error) {
	if err := p.Validate(); err != nil {
		return nil, err
	}
	loads := make([]LoadIntent, 0)
	for _, item := range p.Items {
		if isPocketCoreKind(item.Kind) || item.Kind == PocketItemOrganizer {
			continue
		}
		loads = append(loads, LoadIntent{
			ID: p.ID + ":" + item.ID, PocketID: p.ID, ItemID: item.ID,
			Kind: item.Kind, DesiredStatus: item.DesiredStatus,
		})
	}
	return loads, nil
}

type LoadIntent struct {
	ID            string         `json:"id"`
	PocketID      string         `json:"pocketId"`
	ItemID        string         `json:"itemId"`
	Kind          PocketItemKind `json:"kind"`
	DesiredStatus string         `json:"desiredStatus,omitempty"`
}

func validPocketItemKind(kind PocketItemKind) bool {
	switch kind {
	case PocketItemNetwork, PocketItemStorage, PocketItemDisplay,
		PocketItemWorker, PocketItemContainer, PocketItemVirtualizer,
		PocketItemOrganizer:
		return true
	default:
		return false
	}
}

func isPocketCoreKind(kind PocketItemKind) bool {
	switch kind {
	case PocketItemNetwork, PocketItemStorage, PocketItemDisplay:
		return true
	default:
		return false
	}
}
