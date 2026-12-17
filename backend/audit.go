package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
)

type AuditRecord struct {
	OrganisationID int64
	BranchID       int64
	ActorType      string
	ActorUserID    *int64
	ActorSessionID *int64
	ActionType     string
	EntityType     string
	EntityID       *int64
	Reason         string
	Metadata       map[string]any
}

// WriteAuditTx persists an immutable audit log entry inside an existing transaction.
func WriteAuditTx(ctx context.Context, tx *sql.Tx, rec AuditRecord) error {
	meta := rec.Metadata
	if meta == nil {
		meta = map[string]any{}
	}
	metaBytes, err := json.Marshal(meta)
	if err != nil {
		return fmt.Errorf("marshal audit metadata: %w", err)
	}

	_, err = tx.ExecContext(ctx, `
		INSERT INTO audit_logs (
			organisation_id, branch_id, actor_type, actor_user_id, actor_session_id,
			action_type, entity_type, entity_id, reason, metadata
		)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10::jsonb)
	`,
		rec.OrganisationID,
		rec.BranchID,
		rec.ActorType,
		rec.ActorUserID,
		rec.ActorSessionID,
		rec.ActionType,
		rec.EntityType,
		rec.EntityID,
		rec.Reason,
		string(metaBytes),
	)
	if err != nil {
		return fmt.Errorf("insert audit log: %w", err)
	}
	return nil
}

// WriteOutboxTx persists an outbox event inside the same transaction as the domain mutation.
func WriteOutboxTx(ctx context.Context, tx *sql.Tx, orgID, branchID int64, sessionID *int64, channel, eventType string, payload map[string]any) error {
	if payload == nil {
		payload = map[string]any{}
	}
	data, err := json.Marshal(payload)
	if err != nil {
		return fmt.Errorf("marshal outbox payload: %w", err)
	}

	_, err = tx.ExecContext(ctx, `
		INSERT INTO outbox_events (organisation_id, branch_id, session_id, channel, event_type, payload)
		VALUES ($1, $2, $3, $4, $5, $6::jsonb)
	`, orgID, branchID, sessionID, channel, eventType, string(data))
	if err != nil {
		return fmt.Errorf("insert outbox event: %w", err)
	}
	return nil
}
