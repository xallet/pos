package runtime

import (
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
)

var ErrOperationNotFound = errors.New("operation not found")

func (c *ControlPlane) CreateOperation(kind, subject string) (Operation, error) {
	entity, err := c.GetEntity()
	if err != nil {
		return Operation{}, err
	}
	now := c.now()
	value := Operation{
		ID: routingID("operation"), EntityID: entity.ID,
		Kind: strings.TrimSpace(kind), Subject: strings.TrimSpace(subject),
		Status: OperationAccepted, CreatedAt: now, UpdatedAt: now,
	}
	if value.Kind == "" || value.Subject == "" {
		return Operation{}, errors.New("operation kind and subject are required")
	}
	_, err = c.db.Exec(
		`INSERT INTO operations(id,entity_id,kind,subject,status,message,result,created_at,updated_at,completed_at) VALUES(?,?,?,?,?,?,?,?,?,NULL)`,
		value.ID, value.EntityID, value.Kind, value.Subject, value.Status, "", "{}", timeText(now), timeText(now),
	)
	if err != nil {
		return Operation{}, err
	}
	c.audit(entity.ID, "OPERATION_CREATED", value.ID, map[string]any{"kind": value.Kind, "subject": value.Subject})
	return value, nil
}

func (c *ControlPlane) UpdateOperation(id string, status OperationStatus, message string, result map[string]any) (Operation, error) {
	if status == "" {
		return Operation{}, errors.New("operation status is required")
	}
	now := c.now()
	completed := status == OperationCompleted || status == OperationBlocked || status == OperationRequiresApproval || status == OperationFailed || status == OperationCancelled
	var completedAt any
	if completed {
		completedAt = timeText(now)
	}
	update := `UPDATE operations SET status=?,message=?,result=?,updated_at=?,completed_at=? WHERE id=?`
	response, err := c.db.Exec(update, status, strings.TrimSpace(message), jsonText(result), timeText(now), completedAt, id)
	if err != nil {
		return Operation{}, err
	}
	changed, err := response.RowsAffected()
	if err != nil {
		return Operation{}, err
	}
	if changed == 0 {
		return Operation{}, ErrOperationNotFound
	}
	return c.GetOperation(id)
}

func (c *ControlPlane) GetOperation(id string) (Operation, error) {
	row := c.db.QueryRow(`SELECT id,entity_id,kind,subject,status,message,result,created_at,updated_at,completed_at FROM operations WHERE id=?`, strings.TrimSpace(id))
	return scanOperation(row)
}

func (c *ControlPlane) ListOperations(limit int) ([]Operation, error) {
	entity, err := c.GetEntity()
	if err != nil {
		return nil, err
	}
	if limit <= 0 || limit > 200 {
		limit = 100
	}
	rows, err := c.db.Query(`SELECT id,entity_id,kind,subject,status,message,result,created_at,updated_at,completed_at FROM operations WHERE entity_id=? ORDER BY created_at DESC LIMIT ?`, entity.ID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	values := []Operation{}
	for rows.Next() {
		value, scanErr := scanOperation(rows)
		if scanErr != nil {
			return nil, scanErr
		}
		values = append(values, value)
	}
	return values, rows.Err()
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
