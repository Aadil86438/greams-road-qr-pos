package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"sort"
	"strings"
	"time"
)

// Idempotency helper executes fn inside a transaction, or replays a completed response
// for the same (scopeKey, idempotencyKey) and requestHash.
func (app *App) runIdempotentTx(
	ctx context.Context,
	scopeKey string,
	idemKey string,
	reqHash string,
	fn func(tx *sql.Tx) (int, any, error),
) (int, any, bool, error) {
	idemKey = strings.TrimSpace(idemKey)
	if idemKey == "" {
		// No idempotency key provided; run normally inside a transaction.
		tx, err := app.db.BeginTx(ctx, nil)
		if err != nil {
			return 0, nil, false, wrapInternal("Failed to start transaction", err)
		}
		defer func() { _ = tx.Rollback() }()
		code, payload, err := fn(tx)
		if err != nil {
			return 0, nil, false, err
		}
		if err := tx.Commit(); err != nil {
			return 0, nil, false, wrapInternal("Failed to commit transaction", err)
		}
		app.wsHub.TriggerOutboxDispatch()
		return code, payload, false, nil
	}

	if len(idemKey) < 8 || len(idemKey) > 255 {
		return 0, nil, false, newAppError(http.StatusBadRequest, ErrCodeValidation, "Idempotency-Key must be between 8 and 255 characters")
	}

	tx, err := app.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, nil, false, wrapInternal("Failed to start transaction", err)
	}
	defer func() { _ = tx.Rollback() }()

	// Attempt to claim the idempotency slot. If another concurrent tx inserted the same key,
	// PostgreSQL blocks until it commits or rolls back, then ON CONFLICT DO NOTHING leaves zero rows.
	var insertedID int64
	err = tx.QueryRowContext(ctx, `
		INSERT INTO idempotency_records (scope_key, idempotency_key, request_hash, status, expires_at)
		VALUES ($1, $2, $3, 'PROCESSING', NOW() + INTERVAL '24 hours')
		ON CONFLICT (scope_key, idempotency_key) DO NOTHING
		RETURNING id
	`, scopeKey, idemKey, reqHash).Scan(&insertedID)

	if errors.Is(err, sql.ErrNoRows) {
		// Record already exists — inspect it.
		var existingHash, existingStatus string
		var respCode int
		var respBody []byte
		var expiresAt time.Time
		qErr := tx.QueryRowContext(ctx, `
			SELECT request_hash, status, response_code, COALESCE(response_body, '{}'::jsonb), expires_at
			FROM idempotency_records
			WHERE scope_key = $1 AND idempotency_key = $2
			FOR UPDATE
		`, scopeKey, idemKey).Scan(&existingHash, &existingStatus, &respCode, &respBody, &expiresAt)
		if qErr != nil {
			return 0, nil, false, wrapInternal("Failed to check idempotency record", qErr)
		}
		if time.Now().UTC().After(expiresAt) {
			// Expired key can be reclaimed.
			if _, uErr := tx.ExecContext(ctx, `
				UPDATE idempotency_records
				SET request_hash = $1, status = 'PROCESSING', response_code = 0, response_body = NULL, expires_at = NOW() + INTERVAL '24 hours'
				WHERE scope_key = $2 AND idempotency_key = $3
			`, reqHash, scopeKey, idemKey); uErr != nil {
				return 0, nil, false, wrapInternal("Failed to refresh idempotency record", uErr)
			}
		} else {
			if existingHash != reqHash {
				return 0, nil, false, newAppError(http.StatusConflict, ErrCodeIdempotency, "Idempotency-Key was already used with a different request payload")
			}
			if existingStatus != "COMPLETED" {
				return 0, nil, false, newAppError(http.StatusConflict, ErrCodeIdempotency, "A request with this Idempotency-Key is currently processing")
			}
			var cached any
			_ = json.Unmarshal(respBody, &cached)
			_ = tx.Commit()
			return respCode, cached, true, nil
		}
	} else if err != nil {
		return 0, nil, false, wrapInternal("Failed to record idempotency key", err)
	}

	code, payload, fnErr := fn(tx)
	if fnErr != nil {
		return 0, nil, false, fnErr
	}

	respBytes, err := json.Marshal(payload)
	if err != nil {
		return 0, nil, false, wrapInternal("Failed to marshal response for idempotency", err)
	}

	if _, err := tx.ExecContext(ctx, `
		UPDATE idempotency_records
		SET status = 'COMPLETED', response_code = $1, response_body = $2::jsonb
		WHERE scope_key = $3 AND idempotency_key = $4
	`, code, string(respBytes), scopeKey, idemKey); err != nil {
		return 0, nil, false, wrapInternal("Failed to finalize idempotency record", err)
	}

	if err := tx.Commit(); err != nil {
		return 0, nil, false, wrapInternal("Failed to commit transaction", err)
	}
	app.wsHub.TriggerOutboxDispatch()
	return code, payload, false, nil
}

type DemoTableCard struct {
	ID          int64  `json:"id"`
	TableNumber int    `json:"tableNumber"`
	Label       string `json:"label"`
	Capacity    int    `json:"capacity"`
	QRToken     string `json:"qrToken"`
	PinCode     string `json:"pinCode,omitempty"`
	CustomerURL string `json:"customerUrl"`
	FloorStatus string `json:"floorStatus"`
}

type DemoConfigPayload struct {
	DemoMode       bool            `json:"demoMode"`
	DemoPaymentPIN string          `json:"demoPaymentPin,omitempty"`
	Organisation   Organisation    `json:"organisation"`
	Branch         Branch          `json:"branch"`
	Tables         []DemoTableCard `json:"tables"`
	StaffAccounts  []StaffUser     `json:"staffAccounts,omitempty"`
}

func (app *App) GetDemoConfig(ctx context.Context) (*DemoConfigPayload, error) {
	var org Organisation
	err := app.db.QueryRowContext(ctx, `
		SELECT id, name, slug, is_active FROM organisations ORDER BY id ASC LIMIT 1
	`).Scan(&org.ID, &org.Name, &org.Slug, &org.IsActive)
	if err != nil {
		return nil, wrapInternal("Failed to load organisation", err)
	}

	branch, err := app.getBranchByOrg(ctx, org.ID)
	if err != nil {
		return nil, err
	}

	floorTables, err := app.GetFloorStatus(ctx, branch.ID)
	if err != nil {
		return nil, err
	}

	cards := make([]DemoTableCard, 0, len(floorTables))
	for _, ft := range floorTables {
		pin := ""
		if app.cfg.DemoMode && ft.Table.IsDemoPin {
			pin = ft.Table.PinCode
		}
		cards = append(cards, DemoTableCard{
			ID:          ft.Table.ID,
			TableNumber: ft.Table.TableNumber,
			Label:       ft.Table.Label,
			Capacity:    ft.Table.Capacity,
			QRToken:     ft.Table.QRToken,
			PinCode:     pin,
			CustomerURL: fmt.Sprintf("%s/t/%s", app.cfg.FrontendBaseURL, ft.Table.QRToken),
			FloorStatus: ft.FloorStatus,
		})
	}

	payload := &DemoConfigPayload{
		DemoMode:     app.cfg.DemoMode,
		Organisation: org,
		Branch:       *branch,
		Tables:       cards,
	}

	if app.cfg.DemoMode {
		payload.DemoPaymentPIN = app.cfg.DemoPaymentPIN
		rows, err := app.db.QueryContext(ctx, `
			SELECT id, organisation_id, branch_id, username, full_name, role, is_demo_account, is_active
			FROM users
			WHERE branch_id = $1 AND is_demo_account = TRUE AND is_active = TRUE
			ORDER BY id ASC
		`, branch.ID)
		if err != nil {
			return nil, wrapInternal("Failed to load demo staff accounts", err)
		}
		defer rows.Close()
		for rows.Next() {
			var u StaffUser
			if scanErr := rows.Scan(&u.ID, &u.OrganisationID, &u.BranchID, &u.Username, &u.FullName, &u.Role, &u.IsDemoAccount, &u.IsActive); scanErr != nil {
				return nil, wrapInternal("Failed to scan staff account", scanErr)
			}
			payload.StaffAccounts = append(payload.StaffAccounts, u)
		}
		if err := rows.Err(); err != nil {
			return nil, wrapInternal("Failed to read staff accounts", err)
		}
	}

	return payload, nil
}

func (app *App) getBranchByOrg(ctx context.Context, orgID int64) (*Branch, error) {
	var b Branch
	err := app.db.QueryRowContext(ctx, `
		SELECT id, organisation_id, name, code, address, phone, email, opening_hours,
		       timezone, currency, currency_symbol, tax_rate_bps, service_charge_bps,
		       discount_enabled, session_inactivity_minutes, is_active
		FROM branches
		WHERE organisation_id = $1 AND is_active = TRUE
		ORDER BY id ASC LIMIT 1
	`, orgID).Scan(
		&b.ID, &b.OrganisationID, &b.Name, &b.Code, &b.Address, &b.Phone, &b.Email, &b.OpeningHours,
		&b.Timezone, &b.Currency, &b.CurrencySymbol, &b.TaxRateBps, &b.ServiceChargeBps,
		&b.DiscountEnabled, &b.SessionInactivityMinutes, &b.IsActive,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, newAppError(http.StatusNotFound, ErrCodeNotFound, "Active branch not found")
	}
	if err != nil {
		return nil, wrapInternal("Failed to load branch", err)
	}
	return &b, nil
}

func (app *App) getBranchByID(ctx context.Context, branchID int64) (*Branch, error) {
	var b Branch
	err := app.db.QueryRowContext(ctx, `
		SELECT id, organisation_id, name, code, address, phone, email, opening_hours,
		       timezone, currency, currency_symbol, tax_rate_bps, service_charge_bps,
		       discount_enabled, session_inactivity_minutes, is_active
		FROM branches
		WHERE id = $1
	`, branchID).Scan(
		&b.ID, &b.OrganisationID, &b.Name, &b.Code, &b.Address, &b.Phone, &b.Email, &b.OpeningHours,
		&b.Timezone, &b.Currency, &b.CurrencySymbol, &b.TaxRateBps, &b.ServiceChargeBps,
		&b.DiscountEnabled, &b.SessionInactivityMinutes, &b.IsActive,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, newAppError(http.StatusNotFound, ErrCodeNotFound, "Branch not found")
	}
	if err != nil {
		return nil, wrapInternal("Failed to load branch", err)
	}
	return &b, nil
}

type ResolveTableResult struct {
	Organisation Organisation `json:"organisation"`
	Branch       Branch       `json:"branch"`
	Table        struct {
		ID             int64  `json:"id"`
		TableNumber    int    `json:"tableNumber"`
		Label          string `json:"label"`
		Capacity       int    `json:"capacity"`
		PhysicalStatus string `json:"physicalStatus"`
	} `json:"table"`
	HasActiveSession   bool   `json:"hasActiveSession"`
	IsAuthorizedDevice bool   `json:"isAuthorizedDevice"`
	RequiresPin        bool   `json:"requiresPin"`
	NeedsRecovery      bool   `json:"needsRecovery"`
	SessionStatus      string `json:"sessionStatus,omitempty"`
	DemoHintPin        string `json:"demoHintPin,omitempty"`
}

func (app *App) ResolveQRToken(ctx context.Context, qrToken string, r *http.Request) (*ResolveTableResult, error) {
	qrToken = strings.TrimSpace(qrToken)
	if qrToken == "" {
		return nil, newAppError(http.StatusBadRequest, ErrCodeValidation, "QR token is required")
	}

	var res ResolveTableResult
	var pinCode string
	var isDemoPin bool
	err := app.db.QueryRowContext(ctx, `
		SELECT
			o.id, o.name, o.slug, o.is_active,
			b.id, b.organisation_id, b.name, b.code, b.address, b.phone, b.email, b.opening_hours,
			b.timezone, b.currency, b.currency_symbol, b.tax_rate_bps, b.service_charge_bps,
			b.discount_enabled, b.session_inactivity_minutes, b.is_active,
			rt.id, rt.table_number, rt.label, rt.capacity, rt.physical_status, rt.pin_code, rt.is_demo_pin
		FROM restaurant_tables rt
		JOIN branches b ON b.id = rt.branch_id
		JOIN organisations o ON o.id = rt.organisation_id
		WHERE rt.qr_token = $1 AND rt.is_active = TRUE AND b.is_active = TRUE AND o.is_active = TRUE
	`, qrToken).Scan(
		&res.Organisation.ID, &res.Organisation.Name, &res.Organisation.Slug, &res.Organisation.IsActive,
		&res.Branch.ID, &res.Branch.OrganisationID, &res.Branch.Name, &res.Branch.Code, &res.Branch.Address,
		&res.Branch.Phone, &res.Branch.Email, &res.Branch.OpeningHours, &res.Branch.Timezone,
		&res.Branch.Currency, &res.Branch.CurrencySymbol, &res.Branch.TaxRateBps, &res.Branch.ServiceChargeBps,
		&res.Branch.DiscountEnabled, &res.Branch.SessionInactivityMinutes, &res.Branch.IsActive,
		&res.Table.ID, &res.Table.TableNumber, &res.Table.Label, &res.Table.Capacity, &res.Table.PhysicalStatus,
		&pinCode, &isDemoPin,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, newAppError(http.StatusNotFound, ErrCodeNotFound, "This QR code is invalid or no longer active. Please scan the latest QR code on your table.")
	}
	if err != nil {
		return nil, wrapInternal("Failed to resolve QR token", err)
	}

	if app.cfg.DemoMode && isDemoPin {
		res.DemoHintPin = pinCode
	}

	var activeSessionID int64
	var sessionStatus string
	err = app.db.QueryRowContext(ctx, `
		SELECT id, status
		FROM table_sessions
		WHERE table_id = $1 AND status IN ('ACTIVE','CHECKOUT_LOCKED')
	`, res.Table.ID).Scan(&activeSessionID, &sessionStatus)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return nil, wrapInternal("Failed to inspect table session", err)
	}

	if errors.Is(err, sql.ErrNoRows) {
		res.HasActiveSession = false
		res.IsAuthorizedDevice = false
		res.RequiresPin = true
		res.NeedsRecovery = false
		return &res, nil
	}

	res.HasActiveSession = true
	res.SessionStatus = sessionStatus

	custAuth, authErr := AuthenticateCustomerRequest(ctx, app.db, r)
	if authErr == nil && custAuth.SessionID == activeSessionID && custAuth.TableID == res.Table.ID {
		res.IsAuthorizedDevice = true
		res.RequiresPin = false
		res.NeedsRecovery = false
	} else {
		res.IsAuthorizedDevice = false
		res.RequiresPin = false
		res.NeedsRecovery = true
	}

	return &res, nil
}

func (app *App) StartTableSession(ctx context.Context, qrToken, pin, clientIP string) (*CustomerAuthContext, string, error) {
	qrToken = strings.TrimSpace(qrToken)
	pin = strings.TrimSpace(pin)
	if qrToken == "" || len(pin) != 4 {
		return nil, "", newAppError(http.StatusBadRequest, ErrCodeValidation, "QR token and 4-digit Table PIN are required")
	}

	var tableID, orgID, branchID int64
	var tableNum int
	var tableLabel, expectedPin, physicalStatus string
	err := app.db.QueryRowContext(ctx, `
		SELECT id, organisation_id, branch_id, table_number, label, pin_code, physical_status
		FROM restaurant_tables
		WHERE qr_token = $1 AND is_active = TRUE
	`, qrToken).Scan(&tableID, &orgID, &branchID, &tableNum, &tableLabel, &expectedPin, &physicalStatus)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, "", newAppError(http.StatusNotFound, ErrCodeNotFound, "Table QR code not found")
	}
	if err != nil {
		return nil, "", wrapInternal("Failed to lookup table", err)
	}

	scopeKey := fmt.Sprintf("table:%d:%s", tableID, clientIP)
	if lockErr := CheckPINLockout(ctx, app.db, "TABLE_PIN", scopeKey); lockErr != nil {
		return nil, "", lockErr
	}

	if !constantTimeEqual(pin, expectedPin) {
		_ = RecordPINFailure(ctx, app.db, app.cfg, "TABLE_PIN", scopeKey)
		_ = app.recordStandaloneAudit(ctx, AuditRecord{
			OrganisationID: orgID,
			BranchID:       branchID,
			ActorType:      "CUSTOMER_SESSION",
			ActionType:     "TABLE_PIN_FAILED",
			EntityType:     "restaurant_table",
			EntityID:       &tableID,
			Metadata:       map[string]any{"tableNumber": tableNum, "mode": "start"},
		})
		return nil, "", newAppError(http.StatusUnauthorized, ErrCodeInvalidPIN, "Incorrect Table PIN. Please check the PIN on your table tent.")
	}

	ClearPINFailures(ctx, app.db, "TABLE_PIN", scopeKey)

	if physicalStatus == PhysicalTableOutOfService {
		return nil, "", newAppError(http.StatusConflict, ErrCodeInvalidState, "This table is currently out of service")
	}

	rawToken, err := generateRandomHex(32)
	if err != nil {
		return nil, "", wrapInternal("Failed to generate session token", err)
	}
	tokenHash := hashToken(rawToken)

	tx, err := app.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, "", wrapInternal("Failed to start session transaction", err)
	}
	defer func() { _ = tx.Rollback() }()

	// Lock table row to serialize session creation on this table.
	var curPhys string
	if err := tx.QueryRowContext(ctx, `SELECT physical_status FROM restaurant_tables WHERE id = $1 FOR UPDATE`, tableID).Scan(&curPhys); err != nil {
		return nil, "", wrapInternal("Failed to lock table", err)
	}

	var existingID int64
	err = tx.QueryRowContext(ctx, `
		SELECT id FROM table_sessions
		WHERE table_id = $1 AND status IN ('ACTIVE','CHECKOUT_LOCKED')
	`, tableID).Scan(&existingID)
	if err == nil {
		return nil, "", newAppError(http.StatusConflict, ErrCodeSessionConflict, fmt.Sprintf("Table %d already has an active ordering session. Use Recover Table Session if control should move to this device.", tableNum))
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return nil, "", wrapInternal("Failed to check existing session", err)
	}

	if curPhys == PhysicalTableOutOfService {
		return nil, "", newAppError(http.StatusConflict, ErrCodeInvalidState, fmt.Sprintf("Table %d is currently out of service.", tableNum))
	}

	var sessionID int64
	err = tx.QueryRowContext(ctx, `
		INSERT INTO table_sessions (organisation_id, branch_id, table_id, status, started_by_type)
		VALUES ($1, $2, $3, 'ACTIVE', 'CUSTOMER')
		RETURNING id
	`, orgID, branchID, tableID).Scan(&sessionID)
	if err != nil {
		return nil, "", wrapInternal("Failed to create table session", err)
	}

	var deviceID int64
	err = tx.QueryRowContext(ctx, `
		INSERT INTO session_devices (session_id, token_hash, device_label, is_active)
		VALUES ($1, $2, 'Primary Customer Device', TRUE)
		RETURNING id
	`, sessionID, tokenHash).Scan(&deviceID)
	if err != nil {
		return nil, "", wrapInternal("Failed to bind ordering device", err)
	}

	if _, err := tx.ExecContext(ctx, `
		INSERT INTO carts (organisation_id, branch_id, session_id, status)
		VALUES ($1, $2, $3, 'OPEN')
	`, orgID, branchID, sessionID); err != nil {
		return nil, "", wrapInternal("Failed to initialize cart", err)
	}

	if err := WriteAuditTx(ctx, tx, AuditRecord{
		OrganisationID: orgID,
		BranchID:       branchID,
		ActorType:      "CUSTOMER_SESSION",
		ActorSessionID: &sessionID,
		ActionType:     "SESSION_CREATED",
		EntityType:     "table_session",
		EntityID:       &sessionID,
		Metadata:       map[string]any{"tableId": tableID, "tableNumber": tableNum},
	}); err != nil {
		return nil, "", wrapInternal("Failed to write audit log", err)
	}

	sid := sessionID
	_ = WriteOutboxTx(ctx, tx, orgID, branchID, &sid, "customer", "SESSION_CREATED", map[string]any{"sessionId": sessionID, "tableNumber": tableNum})
	_ = WriteOutboxTx(ctx, tx, orgID, branchID, &sid, "cashier", "TABLE_STATUS_UPDATED", map[string]any{"tableId": tableID, "tableNumber": tableNum, "floorStatus": FloorStatusOccupied})

	if err := tx.Commit(); err != nil {
		return nil, "", wrapInternal("Failed to commit session", err)
	}
	app.wsHub.TriggerOutboxDispatch()

	return &CustomerAuthContext{
		SessionID:      sessionID,
		OrganisationID: orgID,
		BranchID:       branchID,
		TableID:        tableID,
		TableNumber:    tableNum,
		TableLabel:     tableLabel,
		DeviceID:       deviceID,
		SessionStatus:  SessionStatusActive,
	}, rawToken, nil
}

func (app *App) RecoverTableSession(ctx context.Context, qrToken, pin, clientIP string) (*CustomerAuthContext, string, error) {
	qrToken = strings.TrimSpace(qrToken)
	pin = strings.TrimSpace(pin)
	if qrToken == "" || len(pin) != 4 {
		return nil, "", newAppError(http.StatusBadRequest, ErrCodeValidation, "QR token and 4-digit Table PIN are required")
	}

	var tableID, orgID, branchID int64
	var tableNum int
	var tableLabel, expectedPin string
	err := app.db.QueryRowContext(ctx, `
		SELECT id, organisation_id, branch_id, table_number, label, pin_code
		FROM restaurant_tables
		WHERE qr_token = $1 AND is_active = TRUE
	`, qrToken).Scan(&tableID, &orgID, &branchID, &tableNum, &tableLabel, &expectedPin)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, "", newAppError(http.StatusNotFound, ErrCodeNotFound, "Table QR code not found")
	}
	if err != nil {
		return nil, "", wrapInternal("Failed to lookup table", err)
	}

	scopeKey := fmt.Sprintf("table:%d:%s", tableID, clientIP)
	if lockErr := CheckPINLockout(ctx, app.db, "TABLE_PIN", scopeKey); lockErr != nil {
		return nil, "", lockErr
	}

	if !constantTimeEqual(pin, expectedPin) {
		_ = RecordPINFailure(ctx, app.db, app.cfg, "TABLE_PIN", scopeKey)
		_ = app.recordStandaloneAudit(ctx, AuditRecord{
			OrganisationID: orgID,
			BranchID:       branchID,
			ActorType:      "CUSTOMER_SESSION",
			ActionType:     "TABLE_PIN_FAILED",
			EntityType:     "restaurant_table",
			EntityID:       &tableID,
			Metadata:       map[string]any{"tableNumber": tableNum, "mode": "recover"},
		})
		return nil, "", newAppError(http.StatusUnauthorized, ErrCodeInvalidPIN, "Incorrect Table PIN. Recovery denied.")
	}

	ClearPINFailures(ctx, app.db, "TABLE_PIN", scopeKey)

	rawToken, err := generateRandomHex(32)
	if err != nil {
		return nil, "", wrapInternal("Failed to generate recovery token", err)
	}
	tokenHash := hashToken(rawToken)

	tx, err := app.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, "", wrapInternal("Failed to begin recovery transaction", err)
	}
	defer func() { _ = tx.Rollback() }()

	var sessionID int64
	var sessionStatus string
	err = tx.QueryRowContext(ctx, `
		SELECT id, status
		FROM table_sessions
		WHERE table_id = $1 AND status IN ('ACTIVE','CHECKOUT_LOCKED')
		FOR UPDATE
	`, tableID).Scan(&sessionID, &sessionStatus)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, "", newAppError(http.StatusNotFound, ErrCodeNotFound, "No active session exists for this table. Please start a fresh session.")
	}
	if err != nil {
		return nil, "", wrapInternal("Failed to lock table session", err)
	}

	if _, err := tx.ExecContext(ctx, `
		UPDATE session_devices
		SET is_active = FALSE, revoked_at = NOW()
		WHERE session_id = $1 AND is_active = TRUE
	`, sessionID); err != nil {
		return nil, "", wrapInternal("Failed to revoke previous device", err)
	}

	var newDeviceID int64
	err = tx.QueryRowContext(ctx, `
		INSERT INTO session_devices (session_id, token_hash, device_label, is_active)
		VALUES ($1, $2, 'Recovered Customer Device', TRUE)
		RETURNING id
	`, sessionID, tokenHash).Scan(&newDeviceID)
	if err != nil {
		return nil, "", wrapInternal("Failed to register recovered device", err)
	}

	if _, err := tx.ExecContext(ctx, `
		UPDATE table_sessions SET last_activity_at = NOW(), version = version + 1, updated_at = NOW() WHERE id = $1
	`, sessionID); err != nil {
		return nil, "", wrapInternal("Failed to update session activity", err)
	}

	if err := WriteAuditTx(ctx, tx, AuditRecord{
		OrganisationID: orgID,
		BranchID:       branchID,
		ActorType:      "CUSTOMER_SESSION",
		ActorSessionID: &sessionID,
		ActionType:     "DEVICE_RECOVERED",
		EntityType:     "table_session",
		EntityID:       &sessionID,
		Reason:         "Customer recovered table session using valid PIN",
		Metadata:       map[string]any{"tableNumber": tableNum, "newDeviceId": newDeviceID},
	}); err != nil {
		return nil, "", wrapInternal("Failed to write recovery audit", err)
	}

	sid := sessionID
	_ = WriteOutboxTx(ctx, tx, orgID, branchID, &sid, "customer", "SESSION_RECOVERED", map[string]any{
		"sessionId":   sessionID,
		"newDeviceId": newDeviceID,
		"message":     "Ordering control has moved to your current device.",
	})

	if err := tx.Commit(); err != nil {
		return nil, "", wrapInternal("Failed to commit recovery", err)
	}
	app.wsHub.TriggerOutboxDispatch()

	return &CustomerAuthContext{
		SessionID:      sessionID,
		OrganisationID: orgID,
		BranchID:       branchID,
		TableID:        tableID,
		TableNumber:    tableNum,
		TableLabel:     tableLabel,
		DeviceID:       newDeviceID,
		SessionStatus:  sessionStatus,
	}, rawToken, nil
}

func (app *App) recordStandaloneAudit(ctx context.Context, rec AuditRecord) error {
	tx, err := app.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if err := WriteAuditTx(ctx, tx, rec); err != nil {
		return err
	}
	return tx.Commit()
}

type MenuPayload struct {
	Branch         Branch          `json:"branch"`
	Categories     []MenuCategory  `json:"categories"`
	Items          []MenuItem      `json:"items"`
	ModifierGroups []ModifierGroup `json:"modifierGroups"`
}

func (app *App) GetBranchMenu(ctx context.Context, branchID int64, includeInactive bool) (*MenuPayload, error) {
	branch, err := app.getBranchByID(ctx, branchID)
	if err != nil {
		return nil, err
	}

	catQuery := `
		SELECT id, branch_id, name, slug, description, sort_order, is_active
		FROM menu_categories
		WHERE branch_id = $1
	`
	if !includeInactive {
		catQuery += ` AND is_active = TRUE`
	}
	catQuery += ` ORDER BY sort_order ASC, id ASC`

	catRows, err := app.db.QueryContext(ctx, catQuery, branchID)
	if err != nil {
		return nil, wrapInternal("Failed to query menu categories", err)
	}
	defer catRows.Close()

	var categories []MenuCategory
	catNameByID := make(map[int64]string)
	for catRows.Next() {
		var c MenuCategory
		if err := catRows.Scan(&c.ID, &c.BranchID, &c.Name, &c.Slug, &c.Description, &c.SortOrder, &c.IsActive); err != nil {
			return nil, wrapInternal("Failed to scan category", err)
		}
		categories = append(categories, c)
		catNameByID[c.ID] = c.Name
	}
	if err := catRows.Err(); err != nil {
		return nil, wrapInternal("Failed to read categories", err)
	}

	// Load modifier groups and modifiers.
	mgRows, err := app.db.QueryContext(ctx, `
		SELECT id, branch_id, name, selection_type, is_active
		FROM modifier_groups
		WHERE branch_id = $1 AND is_active = TRUE
		ORDER BY id ASC
	`, branchID)
	if err != nil {
		return nil, wrapInternal("Failed to query modifier groups", err)
	}
	defer mgRows.Close()

	mgMap := make(map[int64]*ModifierGroup)
	var mgOrder []int64
	for mgRows.Next() {
		var mg ModifierGroup
		if err := mgRows.Scan(&mg.ID, &mg.BranchID, &mg.Name, &mg.SelectionType, &mg.IsActive); err != nil {
			return nil, wrapInternal("Failed to scan modifier group", err)
		}
		mg.Modifiers = []Modifier{}
		mgMap[mg.ID] = &mg
		mgOrder = append(mgOrder, mg.ID)
	}
	if err := mgRows.Err(); err != nil {
		return nil, wrapInternal("Failed to read modifier groups", err)
	}

	modRows, err := app.db.QueryContext(ctx, `
		SELECT id, group_id, name, price_delta_paise, is_available, sort_order
		FROM modifiers
		WHERE branch_id = $1
		ORDER BY sort_order ASC, id ASC
	`, branchID)
	if err != nil {
		return nil, wrapInternal("Failed to query modifiers", err)
	}
	defer modRows.Close()

	for modRows.Next() {
		var m Modifier
		if err := modRows.Scan(&m.ID, &m.GroupID, &m.Name, &m.PriceDeltaPaise, &m.IsAvailable, &m.SortOrder); err != nil {
			return nil, wrapInternal("Failed to scan modifier", err)
		}
		if mg, ok := mgMap[m.GroupID]; ok {
			if includeInactive || m.IsAvailable {
				mg.Modifiers = append(mg.Modifiers, m)
			}
		}
	}
	if err := modRows.Err(); err != nil {
		return nil, wrapInternal("Failed to read modifiers", err)
	}

	var modifierGroups []ModifierGroup
	for _, id := range mgOrder {
		modifierGroups = append(modifierGroups, *mgMap[id])
	}

	// Load item <-> modifier group associations.
	linkRows, err := app.db.QueryContext(ctx, `
		SELECT mimg.menu_item_id, mimg.modifier_group_id
		FROM menu_item_modifier_groups mimg
		JOIN menu_items mi ON mi.id = mimg.menu_item_id
		WHERE mi.branch_id = $1
		ORDER BY mimg.modifier_group_id ASC
	`, branchID)
	if err != nil {
		return nil, wrapInternal("Failed to query item modifier links", err)
	}
	defer linkRows.Close()

	itemGroups := make(map[int64][]int64)
	for linkRows.Next() {
		var itemID, groupID int64
		if err := linkRows.Scan(&itemID, &groupID); err != nil {
			return nil, wrapInternal("Failed to scan item modifier link", err)
		}
		itemGroups[itemID] = append(itemGroups[itemID], groupID)
	}
	if err := linkRows.Err(); err != nil {
		return nil, wrapInternal("Failed to read item modifier links", err)
	}

	itemQuery := `
		SELECT mi.id, mi.branch_id, mi.category_id, mi.name, mi.slug, mi.description,
		       mi.price_paise, mi.tax_rate_bps, mi.prep_time_minutes, mi.is_veg,
		       mi.is_available, mi.stock_qty, mi.image_url, mi.sort_order
		FROM menu_items mi
		JOIN menu_categories mc ON mc.id = mi.category_id
		WHERE mi.branch_id = $1
	`
	if !includeInactive {
		itemQuery += ` AND mc.is_active = TRUE`
	}
	itemQuery += ` ORDER BY mc.sort_order ASC, mi.sort_order ASC, mi.id ASC`

	itemRows, err := app.db.QueryContext(ctx, itemQuery, branchID)
	if err != nil {
		return nil, wrapInternal("Failed to query menu items", err)
	}
	defer itemRows.Close()

	var items []MenuItem
	for itemRows.Next() {
		var it MenuItem
		var taxNull sql.NullInt64
		var stockNull sql.NullInt64
		if err := itemRows.Scan(
			&it.ID, &it.BranchID, &it.CategoryID, &it.Name, &it.Slug, &it.Description,
			&it.PricePaise, &taxNull, &it.PrepTimeMinutes, &it.IsVeg,
			&it.IsAvailable, &stockNull, &it.ImageURL, &it.SortOrder,
		); err != nil {
			return nil, wrapInternal("Failed to scan menu item", err)
		}
		if taxNull.Valid {
			v := int(taxNull.Int64)
			it.TaxRateBps = &v
			it.EffectiveTaxBps = v
		} else {
			it.EffectiveTaxBps = branch.TaxRateBps
		}
		if stockNull.Valid {
			v := int(stockNull.Int64)
			it.StockQty = &v
			if v == 0 {
				it.IsAvailable = false
			}
		}
		it.CategoryName = catNameByID[it.CategoryID]
		gIDs := itemGroups[it.ID]
		it.ModifierGroupIDs = gIDs
		for _, gid := range gIDs {
			if mg, ok := mgMap[gid]; ok {
				it.ModifierGroups = append(it.ModifierGroups, *mg)
			}
		}
		items = append(items, it)
	}
	if err := itemRows.Err(); err != nil {
		return nil, wrapInternal("Failed to read menu items", err)
	}

	return &MenuPayload{
		Branch:         *branch,
		Categories:     categories,
		Items:          items,
		ModifierGroups: modifierGroups,
	}, nil
}

type CustomerSessionState struct {
	Session TableSession `json:"session"`
	Table   struct {
		ID          int64  `json:"id"`
		TableNumber int    `json:"tableNumber"`
		Label       string `json:"label"`
	} `json:"table"`
	Branch Branch  `json:"branch"`
	Cart   *Cart   `json:"cart,omitempty"`
	Orders []Order `json:"orders"`
	Bill   *Bill   `json:"bill,omitempty"`
}

func (app *App) GetCustomerSessionState(ctx context.Context, auth *CustomerAuthContext) (*CustomerSessionState, error) {
	var state CustomerSessionState
	err := app.db.QueryRowContext(ctx, `
		SELECT id, organisation_id, branch_id, table_id, status, started_by_type,
		       order_rounds_count, version, last_activity_at, closed_at, closed_reason, created_at
		FROM table_sessions
		WHERE id = $1
	`, auth.SessionID).Scan(
		&state.Session.ID, &state.Session.OrganisationID, &state.Session.BranchID,
		&state.Session.TableID, &state.Session.Status, &state.Session.StartedByType,
		&state.Session.OrderRoundsCount, &state.Session.Version, &state.Session.LastActivityAt,
		&state.Session.ClosedAt, &state.Session.ClosedReason, &state.Session.CreatedAt,
	)
	if err != nil {
		return nil, wrapInternal("Failed to load session", err)
	}
	state.Table.ID = auth.TableID
	state.Table.TableNumber = auth.TableNumber
	state.Table.Label = auth.TableLabel

	branch, err := app.getBranchByID(ctx, auth.BranchID)
	if err != nil {
		return nil, err
	}
	state.Branch = *branch

	cart, err := app.loadSessionCart(ctx, auth.SessionID)
	if err != nil {
		return nil, err
	}
	state.Cart = cart

	orders, err := app.listOrdersForSession(ctx, auth.SessionID)
	if err != nil {
		return nil, err
	}
	state.Orders = orders

	bill, err := app.getActiveOrPaidBillForSession(ctx, auth.SessionID)
	if err != nil {
		return nil, err
	}
	state.Bill = bill

	return &state, nil
}

func (app *App) loadSessionCart(ctx context.Context, sessionID int64) (*Cart, error) {
	var cart Cart
	err := app.db.QueryRowContext(ctx, `
		SELECT id, session_id, status, version
		FROM carts
		WHERE session_id = $1 AND status IN ('OPEN','LOCKED')
		ORDER BY id DESC LIMIT 1
	`, sessionID).Scan(&cart.ID, &cart.SessionID, &cart.Status, &cart.Version)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, wrapInternal("Failed to load cart", err)
	}
	cart.Items = []CartItem{}

	rows, err := app.db.QueryContext(ctx, `
		SELECT ci.id, ci.cart_id, ci.menu_item_id, mi.name, mi.image_url, mi.is_veg, mi.is_available,
		       ci.quantity, ci.modifier_ids, ci.special_instructions,
		       ci.unit_price_paise, ci.modifiers_total_paise, ci.line_total_paise
		FROM cart_items ci
		JOIN menu_items mi ON mi.id = ci.menu_item_id
		WHERE ci.cart_id = $1
		ORDER BY ci.id ASC
	`, cart.ID)
	if err != nil {
		return nil, wrapInternal("Failed to query cart items", err)
	}
	defer rows.Close()

	allModIDs := make(map[int64]bool)
	for rows.Next() {
		var item CartItem
		var rawModIDs Int64Array
		if err := rows.Scan(
			&item.ID, &item.CartID, &item.MenuItemID, &item.ItemName, &item.ImageURL, &item.IsVeg, &item.IsAvailable,
			&item.Quantity, &rawModIDs, &item.SpecialInstructions,
			&item.UnitPricePaise, &item.ModifiersTotalPaise, &item.LineTotalPaise,
		); err != nil {
			return nil, wrapInternal("Failed to scan cart item", err)
		}
		if rawModIDs == nil {
			rawModIDs = Int64Array{}
		}
		item.ModifierIDs = []int64(rawModIDs)
		item.Modifiers = []CartItemModifier{}
		for _, mid := range rawModIDs {
			allModIDs[mid] = true
		}
		cart.Items = append(cart.Items, item)
		cart.ItemCount += item.Quantity
		cart.SubtotalPaise += item.LineTotalPaise
	}
	if err := rows.Err(); err != nil {
		return nil, wrapInternal("Failed to read cart items", err)
	}

	if len(allModIDs) > 0 {
		ids := make([]int64, 0, len(allModIDs))
		for id := range allModIDs {
			ids = append(ids, id)
		}
		mRows, err := app.db.QueryContext(ctx, `
			SELECT id, name, price_delta_paise FROM modifiers WHERE id = ANY($1)
		`, ids)
		if err != nil {
			return nil, wrapInternal("Failed to load cart item modifiers", err)
		}
		defer mRows.Close()
		modLookup := make(map[int64]CartItemModifier)
		for mRows.Next() {
			var cm CartItemModifier
			if err := mRows.Scan(&cm.ID, &cm.Name, &cm.PriceDeltaPaise); err != nil {
				return nil, wrapInternal("Failed to scan modifier", err)
			}
			modLookup[cm.ID] = cm
		}
		for i := range cart.Items {
			for _, mid := range cart.Items[i].ModifierIDs {
				if cm, ok := modLookup[mid]; ok {
					cart.Items[i].Modifiers = append(cart.Items[i].Modifiers, cm)
				}
			}
		}
	}

	return &cart, nil
}

type CartItemMutation struct {
	CartItemID          int64   `json:"cartItemId"`
	MenuItemID          int64   `json:"menuItemId"`
	Quantity            int     `json:"quantity"`
	ModifierIDs         []int64 `json:"modifierIds"`
	SpecialInstructions string  `json:"specialInstructions"`
	ExpectedCartVersion *int64  `json:"expectedCartVersion"`
}

func (app *App) AddOrUpdateCartItem(ctx context.Context, auth *CustomerAuthContext, req CartItemMutation) (*Cart, error) {
	if req.Quantity < 0 || req.Quantity > 50 {
		return nil, newAppError(http.StatusBadRequest, ErrCodeValidation, "Quantity must be between 0 and 50")
	}

	tx, err := app.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, wrapInternal("Failed to begin cart tx", err)
	}
	defer func() { _ = tx.Rollback() }()

	var sessionStatus string
	if err := tx.QueryRowContext(ctx, `SELECT status FROM table_sessions WHERE id = $1 FOR UPDATE`, auth.SessionID).Scan(&sessionStatus); err != nil {
		return nil, wrapInternal("Failed to lock session", err)
	}
	if sessionStatus != SessionStatusActive {
		return nil, newAppError(http.StatusConflict, ErrCodeInvalidState, "Ordering is locked because a bill has been generated. Reopen menu to add items.")
	}

	var cartID, cartVersion int64
	var cartStatus string
	err = tx.QueryRowContext(ctx, `
		SELECT id, status, version FROM carts
		WHERE session_id = $1 AND status IN ('OPEN','LOCKED')
		FOR UPDATE
	`, auth.SessionID).Scan(&cartID, &cartStatus, &cartVersion)
	if errors.Is(err, sql.ErrNoRows) {
		// Recreate open cart if missing during active session.
		err = tx.QueryRowContext(ctx, `
			INSERT INTO carts (organisation_id, branch_id, session_id, status)
			VALUES ($1, $2, $3, 'OPEN')
			RETURNING id, status, version
		`, auth.OrganisationID, auth.BranchID, auth.SessionID).Scan(&cartID, &cartStatus, &cartVersion)
	}
	if err != nil {
		return nil, wrapInternal("Failed to lock cart", err)
	}
	if cartStatus != CartStatusOpen {
		return nil, newAppError(http.StatusConflict, ErrCodeInvalidState, "Cart is currently locked")
	}
	if req.ExpectedCartVersion != nil && *req.ExpectedCartVersion != cartVersion {
		return nil, newAppError(http.StatusConflict, ErrCodeVersionConflict, "Your cart changed in another action. Please review the latest cart.")
	}

	// Delete item when Quantity == 0 on an existing cart item.
	if req.CartItemID > 0 && req.Quantity == 0 {
		res, err := tx.ExecContext(ctx, `DELETE FROM cart_items WHERE id = $1 AND cart_id = $2`, req.CartItemID, cartID)
		if err != nil {
			return nil, wrapInternal("Failed to remove cart item", err)
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return nil, newAppError(http.StatusNotFound, ErrCodeNotFound, "Cart item not found")
		}
	} else {
		if req.Quantity <= 0 {
			return nil, newAppError(http.StatusBadRequest, ErrCodeValidation, "Quantity must be at least 1")
		}
		menuItemID := req.MenuItemID
		if req.CartItemID > 0 && menuItemID == 0 {
			err = tx.QueryRowContext(ctx, `SELECT menu_item_id FROM cart_items WHERE id = $1 AND cart_id = $2`, req.CartItemID, cartID).Scan(&menuItemID)
			if errors.Is(err, sql.ErrNoRows) {
				return nil, newAppError(http.StatusNotFound, ErrCodeNotFound, "Cart item not found")
			}
			if err != nil {
				return nil, wrapInternal("Failed to inspect cart item", err)
			}
		}

		unitPrice, modIDs, modTotal, err := resolveAndPriceItemTx(ctx, tx, auth.BranchID, menuItemID, req.ModifierIDs, req.Quantity)
		if err != nil {
			return nil, err
		}
		lineTotal := (unitPrice + modTotal) * int64(req.Quantity)
		notes := strings.TrimSpace(req.SpecialInstructions)
		if len(notes) > 250 {
			notes = notes[:250]
		}

		if req.CartItemID > 0 {
			res, err := tx.ExecContext(ctx, `
				UPDATE cart_items
				SET quantity = $1, modifier_ids = $2, special_instructions = $3,
				    unit_price_paise = $4, modifiers_total_paise = $5, line_total_paise = $6, updated_at = NOW()
				WHERE id = $7 AND cart_id = $8
			`, req.Quantity, Int64Array(modIDs), notes, unitPrice, modTotal, lineTotal, req.CartItemID, cartID)
			if err != nil {
				return nil, wrapInternal("Failed to update cart item", err)
			}
			if n, _ := res.RowsAffected(); n == 0 {
				return nil, newAppError(http.StatusNotFound, ErrCodeNotFound, "Cart item not found")
			}
		} else {
			// Check if identical item+modifiers+notes already exists; if so merge quantities.
			var existingItemID int64
			var existingQty int
			err = tx.QueryRowContext(ctx, `
				SELECT id, quantity FROM cart_items
				WHERE cart_id = $1 AND menu_item_id = $2 AND modifier_ids = $3 AND special_instructions = $4
				LIMIT 1
			`, cartID, menuItemID, Int64Array(modIDs), notes).Scan(&existingItemID, &existingQty)
			if err == nil {
				newQty := existingQty + req.Quantity
				if newQty > 50 {
					return nil, newAppError(http.StatusBadRequest, ErrCodeValidation, "Maximum 50 of the same item allowed")
				}
				newLine := (unitPrice + modTotal) * int64(newQty)
				if _, err := tx.ExecContext(ctx, `
					UPDATE cart_items
					SET quantity = $1, unit_price_paise = $2, modifiers_total_paise = $3, line_total_paise = $4, updated_at = NOW()
					WHERE id = $5
				`, newQty, unitPrice, modTotal, newLine, existingItemID); err != nil {
					return nil, wrapInternal("Failed to merge cart item", err)
				}
			} else if errors.Is(err, sql.ErrNoRows) {
				if _, err := tx.ExecContext(ctx, `
					INSERT INTO cart_items (cart_id, menu_item_id, quantity, modifier_ids, special_instructions, unit_price_paise, modifiers_total_paise, line_total_paise)
					VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
				`, cartID, menuItemID, req.Quantity, Int64Array(modIDs), notes, unitPrice, modTotal, lineTotal); err != nil {
					return nil, wrapInternal("Failed to insert cart item", err)
				}
			} else {
				return nil, wrapInternal("Failed to check existing cart item", err)
			}
		}
	}

	if _, err := tx.ExecContext(ctx, `UPDATE carts SET version = version + 1, updated_at = NOW() WHERE id = $1`, cartID); err != nil {
		return nil, wrapInternal("Failed to increment cart version", err)
	}
	if _, err := tx.ExecContext(ctx, `UPDATE table_sessions SET last_activity_at = NOW(), updated_at = NOW() WHERE id = $1`, auth.SessionID); err != nil {
		return nil, wrapInternal("Failed to update session activity", err)
	}

	sid := auth.SessionID
	_ = WriteOutboxTx(ctx, tx, auth.OrganisationID, auth.BranchID, &sid, "customer", "CART_UPDATED", map[string]any{"sessionId": auth.SessionID})
	_ = WriteOutboxTx(ctx, tx, auth.OrganisationID, auth.BranchID, &sid, "cashier", "TABLE_STATUS_UPDATED", map[string]any{"tableId": auth.TableID})

	if err := tx.Commit(); err != nil {
		return nil, wrapInternal("Failed to commit cart update", err)
	}
	app.wsHub.TriggerOutboxDispatch()
	return app.loadSessionCart(ctx, auth.SessionID)
}

func (app *App) DiscardCart(ctx context.Context, auth *CustomerAuthContext) (*Cart, error) {
	tx, err := app.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, wrapInternal("Failed to begin discard cart tx", err)
	}
	defer func() { _ = tx.Rollback() }()

	var cartID int64
	var cartStatus string
	err = tx.QueryRowContext(ctx, `
		SELECT id, status FROM carts WHERE session_id = $1 AND status = 'OPEN' FOR UPDATE
	`, auth.SessionID).Scan(&cartID, &cartStatus)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, newAppError(http.StatusConflict, ErrCodeInvalidState, "No open cart to discard")
	}
	if err != nil {
		return nil, wrapInternal("Failed to lock cart", err)
	}

	if _, err := tx.ExecContext(ctx, `DELETE FROM cart_items WHERE cart_id = $1`, cartID); err != nil {
		return nil, wrapInternal("Failed to clear cart items", err)
	}
	if _, err := tx.ExecContext(ctx, `UPDATE carts SET version = version + 1, updated_at = NOW() WHERE id = $1`, cartID); err != nil {
		return nil, wrapInternal("Failed to update cart version", err)
	}

	sid := auth.SessionID
	_ = WriteOutboxTx(ctx, tx, auth.OrganisationID, auth.BranchID, &sid, "customer", "CART_UPDATED", map[string]any{"sessionId": auth.SessionID})
	_ = WriteOutboxTx(ctx, tx, auth.OrganisationID, auth.BranchID, &sid, "cashier", "TABLE_STATUS_UPDATED", map[string]any{"tableId": auth.TableID})

	if err := tx.Commit(); err != nil {
		return nil, wrapInternal("Failed to commit cart discard", err)
	}
	app.wsHub.TriggerOutboxDispatch()
	return app.loadSessionCart(ctx, auth.SessionID)
}

// resolveAndPriceItemTx validates menu item availability, stock, and permitted modifiers for the item.
func resolveAndPriceItemTx(ctx context.Context, tx *sql.Tx, branchID, menuItemID int64, requestedModIDs []int64, qty int) (int64, []int64, int64, error) {
	var pricePaise int64
	var isAvailable bool
	var stockQty sql.NullInt64
	var catActive bool
	err := tx.QueryRowContext(ctx, `
		SELECT mi.price_paise, mi.is_available, mi.stock_qty, mc.is_active
		FROM menu_items mi
		JOIN menu_categories mc ON mc.id = mi.category_id
		WHERE mi.id = $1 AND mi.branch_id = $2
	`, menuItemID, branchID).Scan(&pricePaise, &isAvailable, &stockQty, &catActive)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, nil, 0, newAppError(http.StatusNotFound, ErrCodeNotFound, "Menu item not found")
	}
	if err != nil {
		return 0, nil, 0, wrapInternal("Failed to load menu item", err)
	}
	if !isAvailable || !catActive {
		return 0, nil, 0, newAppError(http.StatusUnprocessableEntity, ErrCodeItemUnavailable, "This item is currently out of stock")
	}
	if stockQty.Valid && int(stockQty.Int64) < qty {
		return 0, nil, 0, newAppError(http.StatusUnprocessableEntity, ErrCodeItemUnavailable, fmt.Sprintf("Only %d remaining in stock", stockQty.Int64))
	}

	// Deduplicate and sort modifier IDs deterministically.
	uniqueMap := make(map[int64]bool)
	var cleanIDs []int64
	for _, id := range requestedModIDs {
		if id > 0 && !uniqueMap[id] {
			uniqueMap[id] = true
			cleanIDs = append(cleanIDs, id)
		}
	}
	sort.Slice(cleanIDs, func(i, j int) bool { return cleanIDs[i] < cleanIDs[j] })

	if len(cleanIDs) == 0 {
		return pricePaise, []int64{}, 0, nil
	}

	rows, err := tx.QueryContext(ctx, `
		SELECT m.id, m.price_delta_paise, m.is_available
		FROM modifiers m
		JOIN modifier_groups mg ON mg.id = m.group_id
		JOIN menu_item_modifier_groups mimg ON mimg.modifier_group_id = mg.id
		WHERE mimg.menu_item_id = $1 AND m.id = ANY($2) AND mg.is_active = TRUE
	`, menuItemID, cleanIDs)
	if err != nil {
		return 0, nil, 0, wrapInternal("Failed to validate modifiers", err)
	}
	defer rows.Close()

	found := make(map[int64]int64)
	for rows.Next() {
		var id, delta int64
		var avail bool
		if err := rows.Scan(&id, &delta, &avail); err != nil {
			return 0, nil, 0, wrapInternal("Failed to scan modifier", err)
		}
		if !avail {
			return 0, nil, 0, newAppError(http.StatusUnprocessableEntity, ErrCodeItemUnavailable, "One of the selected modifiers is currently unavailable")
		}
		found[id] = delta
	}
	if err := rows.Err(); err != nil {
		return 0, nil, 0, wrapInternal("Failed to read modifiers", err)
	}
	if len(found) != len(cleanIDs) {
		return 0, nil, 0, newAppError(http.StatusBadRequest, ErrCodeValidation, "One or more modifiers are not valid for this item")
	}

	var modTotal int64
	for _, id := range cleanIDs {
		modTotal += found[id]
	}
	return pricePaise, cleanIDs, modTotal, nil
}
