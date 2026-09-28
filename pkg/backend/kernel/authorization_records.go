package kernel

import "time"

type LoadGrant struct {
	ID           string         `json:"id"`
	EntityID     string         `json:"entityId"`
	Name         string         `json:"name"`
	ServiceID    string         `json:"serviceId"`
	LoadID       string         `json:"loadId,omitempty"`
	PocketID     string         `json:"pocketId,omitempty"`
	TargetNodeID string         `json:"targetNodeId,omitempty"`
	Actions      []string       `json:"actions"`
	Approval     ApprovalPolicy `json:"approval"`
	Enabled      bool           `json:"enabled"`
	RevokedAt    *time.Time     `json:"revokedAt,omitempty"`
	CreatedAt    time.Time      `json:"createdAt"`
	UpdatedAt    time.Time      `json:"updatedAt"`
}

type LoadGrantInput struct {
	ID           string         `json:"id,omitempty"`
	Name         string         `json:"name"`
	ServiceID    string         `json:"serviceId"`
	LoadID       string         `json:"loadId,omitempty"`
	PocketID     string         `json:"pocketId,omitempty"`
	TargetNodeID string         `json:"targetNodeId,omitempty"`
	Actions      []string       `json:"actions"`
	Approval     ApprovalPolicy `json:"approval"`
	Enabled      *bool          `json:"enabled,omitempty"`
}

type LoadApprovalStatus string

const (
	LoadApprovalPending  LoadApprovalStatus = "pending"
	LoadApprovalApproved LoadApprovalStatus = "approved"
	LoadApprovalRejected LoadApprovalStatus = "rejected"
)

type LoadApproval struct {
	ID                string             `json:"id"`
	EntityID          string             `json:"entityId"`
	GrantID           string             `json:"grantId"`
	LoadID            string             `json:"loadId"`
	PocketID          string             `json:"pocketId,omitempty"`
	ServiceID         string             `json:"serviceId"`
	TargetNodeID      string             `json:"targetNodeId"`
	PlacementRevision int                `json:"placementRevision"`
	Action            string             `json:"action"`
	Status            LoadApprovalStatus `json:"status"`
	RequestedByNodeID string             `json:"requestedByNodeId"`
	ApprovedByNodeID  string             `json:"approvedByNodeId,omitempty"`
	CreatedAt         time.Time          `json:"createdAt"`
	UpdatedAt         time.Time          `json:"updatedAt"`
}

type PocketGrant = LoadGrant
type PocketGrantInput = LoadGrantInput
type PocketApproval = LoadApproval
