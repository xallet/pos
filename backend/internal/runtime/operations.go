package runtime

import (
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
)

var ErrOperationNotFound = errors.New("operation not found")

func (c *ControlPlane) CreateOperation(kind, subject string) (Operation, error) {
	entityID := ""
	entity, err := c.GetEntity()
	if err == nil {
		entityID = entity.ID
	} else if !errors.Is(err, ErrControlPlaneNotConfigured) {
		return Operation{}, err
	}
	now := c.now()
	value := Operation{
		ID: routingID("operation"), EntityID: entityID,
		Kind: strings.TrimSpace(kind), Subject: strings.TrimSpace(subject),
		Status: OperationAccepted, CreatedAt: now, UpdatedAt: now,
	}
	if value.Kind == "" || value.Subject == "" {
		return Operation{}, errors.New("operation kind and subject are required")
	}
	if err := c.operationRepository().CreateOperation(value); err != nil {
		return Operation{}, err
	}
	if entityID != "" {
		c.audit(entityID, "OPERATION_CREATED", value.ID, map[string]any{"kind": value.Kind, "subject": value.Subject})
	}
	return value, nil
}

func (c *ControlPlane) UpdateOperation(id string, status OperationStatus, message string, result map[string]any) (Operation, error) {
	if status == "" {
		return Operation{}, errors.New("operation status is required")
	}
	now := c.now()
	completed := status == OperationCompleted || status == OperationBlocked || status == OperationRequiresApproval || status == OperationFailed || status == OperationCancelled
	value, err := c.operationRepository().GetOperation(strings.TrimSpace(id))
	if err != nil {
		return Operation{}, err
	}
	value.Status = status
	value.Message = strings.TrimSpace(message)
	value.Result = result
	value.UpdatedAt = now
	if completed {
		value.CompletedAt = &now
	} else {
		value.CompletedAt = nil
	}
	changed, err := c.operationRepository().UpdateOperation(value)
	if err != nil {
		return Operation{}, err
	}
	if !changed {
		return Operation{}, ErrOperationNotFound
	}
	return value, nil
}

func (c *ControlPlane) GetOperation(id string) (Operation, error) {
	return c.operationRepository().GetOperation(strings.TrimSpace(id))
}

func (c *ControlPlane) ListOperations(limit int) ([]Operation, error) {
	entity, err := c.GetEntity()
	if err != nil {
		return nil, err
	}
	return c.operationRepository().ListOperations(entity.ID, limit)
}

type operationScanner interface{ Scan(...any) error }

func scanOperation(row operationScanner) (Operation, error) {
	var value Operation
	var result, created, updated string
	var completed sql.NullString
	err := row.Scan(&value.ID, &value.EntityID, &value.Kind, &value.Subject, &value.Status, &value.Message, &result, &created, &updated, &completed)
	if errors.Is(err, sql.ErrNoRows) {
		return Operation{}, ErrOperationNotFound
	}
	if err != nil {
		return Operation{}, err
	}
	_ = json.Unmarshal([]byte(result), &value.Result)
	value.CreatedAt, value.UpdatedAt = parseTime(created), parseTime(updated)
	if completed.Valid {
		at := parseTime(completed.String)
		value.CompletedAt = &at
	}
	return value, nil
}
