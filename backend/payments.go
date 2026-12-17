package main

import (
	"context"
	"crypto/rand"
	"database/sql"
	"errors"
	"fmt"
	"math/big"
	"net/http"
	"strings"
	"time"
)

// PaymentGateway abstracts online settlement so a real payment processor adapter
// can replace the demo simulator without changing orders, billing, or floor flows.
type PaymentGateway interface {
	ProviderName() string
	IsSimulated() bool
	VerifyAndCapture(ctx context.Context, method string, amountPaise int64, pin string) (txRef string, err error)
}

type DemoSimulatorGateway struct {
	DemoPIN string
	Enabled bool
}

func (g *DemoSimulatorGateway) ProviderName() string { return "DEMO_SIMULATOR" }
func (g *DemoSimulatorGateway) IsSimulated() bool    { return true }

func (g *DemoSimulatorGateway) VerifyAndCapture(_ context.Context, method string, amountPaise int64, pin string) (string, error) {
	if !g.Enabled {
		return "", newAppError(http.StatusServiceUnavailable, ErrCodeInvalidState, "Demo payment simulator is disabled in production mode")
	}
	if amountPaise <= 0 {
		return "", newAppError(http.StatusBadRequest, ErrCodeValidation, "Invalid bill amount")
	}
	if !constantTimeEqual(strings.TrimSpace(pin), g.DemoPIN) {
		return "", newAppError(http.StatusUnprocessableEntity, ErrCodePaymentDeclined, "Incorrect demo payment PIN. Please try again or pay cash at the counter.")
	}
	return generatePaymentRef("UPI")
}

func generatePaymentRef(prefix string) (string, error) {
	const alphabet = "ABCDEFGHJKLMNPQRSTUVWXYZ23456789"
	buf := make([]byte, 7)
	for i := range buf {
		n, err := rand.Int(rand.Reader, big.NewInt(int64(len(alphabet))))
		if err != nil {
			return "", err
		}
		buf[i] = alphabet[n.Int64()]
	}
	return prefix + "-" + string(buf), nil
}

type OnlinePaymentRequest struct {
	Method string `json:"method"`
	PIN    string `json:"pin"`
}

var allowedOnlineMethods = map[string]bool{
	"GPAY":      true,
	"PHONEPE":   true,
	"PAYTM":     true,
	"UPI_QR":    true,
	"CARD_DEMO": true,
}

func (app *App) ProcessOnlineDemoPayment(ctx context.Context, auth *CustomerAuthContext, req OnlinePaymentRequest, idemKey, reqHash string) (int, any, bool, error) {
	method := strings.ToUpper(strings.TrimSpace(req.Method))
	if !allowedOnlineMethods[method] {
		return 0, nil, false, newAppError(http.StatusBadRequest, ErrCodeValidation, "Unsupported demo payment method")
	}
	pin := strings.TrimSpace(req.PIN)
	if len(pin) != 4 {
		return 0, nil, false, newAppError(http.StatusBadRequest, ErrCodeValidation, "Please enter the 4-digit demo payment PIN")
	}

	// Find active bill first for rate-limit scoping.
	var preBillID int64
	err := app.db.QueryRowContext(ctx, `
		SELECT id FROM bills
		WHERE session_id = $1 AND status IN ('GENERATED','AWAITING_CASH','PAYMENT_PENDING','PAID')
		ORDER BY id DESC LIMIT 1
	`, auth.SessionID).Scan(&preBillID)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, nil, false, newAppError(http.StatusConflict, ErrCodeInvalidState, "Please generate your bill before attempting payment")
	}
	if err != nil {
		return 0, nil, false, wrapInternal("Failed to locate bill", err)
	}

	scopeLock := fmt.Sprintf("bill:%d", preBillID)
	if lockErr := CheckPINLockout(ctx, app.db, "PAYMENT_PIN", scopeLock); lockErr != nil {
		return 0, nil, false, lockErr
	}

	// Verify against payment gateway boundary BEFORE mutating settlement state,
	// or persist FAILED attempt if PIN is rejected!
	txRef, gwErr := app.paymentGW.VerifyAndCapture(ctx, method, 1, pin)
	if gwErr != nil {
		// If it was a PIN decline, persist a FAILED payment attempt + audit log (never log PIN).
		var appErr *AppError
		if errors.As(gwErr, &appErr) && appErr.Code == ErrCodePaymentDeclined {
			_ = RecordPINFailure(ctx, app.db, app.cfg, "PAYMENT_PIN", scopeLock)
			_ = app.recordFailedPaymentAttempt(ctx, auth, preBillID, method, appErr.Message)
		}
		return 0, nil, false, gwErr
	}

	ClearPINFailures(ctx, app.db, "PAYMENT_PIN", scopeLock)

	idemScope := fmt.Sprintf("pay-online:session:%d", auth.SessionID)
	return app.runIdempotentTx(ctx, idemScope, idemKey, reqHash, func(tx *sql.Tx) (int, any, error) {
		var sessionStatus string
		if err := tx.QueryRowContext(ctx, `SELECT status FROM table_sessions WHERE id = $1 FOR UPDATE`, auth.SessionID).Scan(&sessionStatus); err != nil {
			return 0, nil, wrapInternal("Failed to lock session", err)
		}

		var billID, billNumber, grandTotal int64
		var billStatus string
		err := tx.QueryRowContext(ctx, `
			SELECT id, bill_number, status, grand_total_paise
			FROM bills
			WHERE session_id = $1 AND status IN ('GENERATED','AWAITING_CASH','PAYMENT_PENDING','PAID')
			FOR UPDATE
		`, auth.SessionID).Scan(&billID, &billNumber, &billStatus, &grandTotal)
		if errors.Is(err, sql.ErrNoRows) {
			return 0, nil, newAppError(http.StatusConflict, ErrCodeInvalidState, "No active bill found for this session")
		}
		if err != nil {
			return 0, nil, wrapInternal("Failed to lock bill", err)
		}

		if billStatus == BillStatusPaid {
			return 0, nil, newAppError(http.StatusConflict, ErrCodeInvalidState, "This bill has already been paid")
		}
		if billStatus == BillStatusAwaitingCash {
			return 0, nil, newAppError(http.StatusConflict, ErrCodePaymentLocked, "Bill is currently awaiting cash at the counter. Switch to online payment first.")
		}

		var attemptID int64
		err = tx.QueryRowContext(ctx, `
			INSERT INTO payment_attempts (
				organisation_id, branch_id, bill_id, session_id, method, provider,
				status, amount_paise, transaction_ref, idempotency_key, is_simulated, completed_at
			)
			VALUES ($1, $2, $3, $4, $5, $6, 'SUCCEEDED', $7, $8, $9, $10, NOW())
			RETURNING id
		`, auth.OrganisationID, auth.BranchID, billID, auth.SessionID, method, app.paymentGW.ProviderName(), grandTotal, txRef, idemKey, app.paymentGW.IsSimulated()).Scan(&attemptID)
		if err != nil {
			return 0, nil, wrapInternal("Failed to record payment attempt", err)
		}

		if _, err := tx.ExecContext(ctx, `
			UPDATE bills
			SET status = 'PAID', paid_method = $1, paid_reference = $2, paid_at = NOW(), version = version + 1, updated_at = NOW()
			WHERE id = $3
		`, method, txRef, billID); err != nil {
			return 0, nil, wrapInternal("Failed to mark bill paid", err)
		}

		if _, err := tx.ExecContext(ctx, `
			UPDATE table_sessions
			SET status = 'CLOSED', closed_at = NOW(), closed_reason = 'Settled via online payment', version = version + 1, last_activity_at = NOW(), updated_at = NOW()
			WHERE id = $1
		`, auth.SessionID); err != nil {
			return 0, nil, wrapInternal("Failed to close settled session", err)
		}

		if _, err := tx.ExecContext(ctx, `
			UPDATE restaurant_tables SET physical_status = 'AVAILABLE', updated_at = NOW() WHERE id = $1
		`, auth.TableID); err != nil {
			return 0, nil, wrapInternal("Failed to release table after payment", err)
		}

		sid := auth.SessionID
		if err := WriteAuditTx(ctx, tx, AuditRecord{
			OrganisationID: auth.OrganisationID,
			BranchID:       auth.BranchID,
			ActorType:      "CUSTOMER_SESSION",
			ActorSessionID: &sid,
			ActionType:     "DEMO_PAYMENT_SUCCEEDED",
			EntityType:     "bill",
			EntityID:       &billID,
			Metadata: map[string]any{
				"billNumber":     billNumber,
				"method":         method,
				"amountPaise":    grandTotal,
				"transactionRef": txRef,
				"simulated":      true,
			},
		}); err != nil {
			return 0, nil, wrapInternal("Failed to write payment audit", err)
		}

		evtPayload := map[string]any{
			"billId":         billID,
			"billNumber":     billNumber,
			"tableId":        auth.TableID,
			"tableNumber":    auth.TableNumber,
			"method":         method,
			"transactionRef": txRef,
			"amountPaise":    grandTotal,
			"status":         BillStatusPaid,
		}
		_ = WriteOutboxTx(ctx, tx, auth.OrganisationID, auth.BranchID, &sid, "customer", "PAYMENT_SUCCEEDED", evtPayload)
		_ = WriteOutboxTx(ctx, tx, auth.OrganisationID, auth.BranchID, &sid, "cashier", "PAYMENT_SUCCEEDED", evtPayload)
		_ = WriteOutboxTx(ctx, tx, auth.OrganisationID, auth.BranchID, &sid, "cashier", "TABLE_STATUS_UPDATED", evtPayload)
		_ = WriteOutboxTx(ctx, tx, auth.OrganisationID, auth.BranchID, nil, "admin", "REVENUE_UPDATED", evtPayload)

		bill, err := loadBillByIDTx(ctx, tx, billID)
		if err != nil {
			return 0, nil, err
		}
		return http.StatusOK, bill, nil
	})
}

func (app *App) recordFailedPaymentAttempt(ctx context.Context, auth *CustomerAuthContext, billID int64, method, reason string) error {
	tx, err := app.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	var grandTotal int64
	var status string
	if err := tx.QueryRowContext(ctx, `SELECT grand_total_paise, status FROM bills WHERE id = $1 FOR UPDATE`, billID).Scan(&grandTotal, &status); err != nil {
		return err
	}
	if status == BillStatusPaid {
		return nil
	}

	_, err = tx.ExecContext(ctx, `
		INSERT INTO payment_attempts (
			organisation_id, branch_id, bill_id, session_id, method, provider,
			status, amount_paise, failure_reason, is_simulated
		)
		VALUES ($1, $2, $3, $4, $5, $6, 'FAILED', $7, $8, TRUE)
	`, auth.OrganisationID, auth.BranchID, billID, auth.SessionID, method, app.paymentGW.ProviderName(), grandTotal, reason)
	if err != nil {
		return err
	}

	sid := auth.SessionID
	_ = WriteAuditTx(ctx, tx, AuditRecord{
		OrganisationID: auth.OrganisationID,
		BranchID:       auth.BranchID,
		ActorType:      "CUSTOMER_SESSION",
		ActorSessionID: &sid,
		ActionType:     "DEMO_PAYMENT_FAILED",
		EntityType:     "bill",
		EntityID:       &billID,
		Reason:         reason,
		Metadata:       map[string]any{"method": method, "amountPaise": grandTotal},
	})
	return tx.Commit()
}

func (app *App) SelectCashAtCounter(ctx context.Context, auth *CustomerAuthContext) (*Bill, error) {
	tx, err := app.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, wrapInternal("Failed to start cash selection tx", err)
	}
	defer func() { _ = tx.Rollback() }()

	var billID, billNumber, grandTotal int64
	var status string
	err = tx.QueryRowContext(ctx, `
		SELECT id, bill_number, status, grand_total_paise
		FROM bills
		WHERE session_id = $1 AND status IN ('GENERATED','AWAITING_CASH','PAYMENT_PENDING','PAID')
		FOR UPDATE
	`, auth.SessionID).Scan(&billID, &billNumber, &status, &grandTotal)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, newAppError(http.StatusConflict, ErrCodeInvalidState, "Generate your bill before selecting cash payment")
	}
	if err != nil {
		return nil, wrapInternal("Failed to lock bill", err)
	}

	if status == BillStatusPaid {
		return nil, newAppError(http.StatusConflict, ErrCodeInvalidState, "This bill is already paid")
	}
	if status == BillStatusPaymentPending {
		return nil, newAppError(http.StatusConflict, ErrCodePaymentLocked, "An online payment is currently in progress")
	}

	if status != BillStatusAwaitingCash {
		if _, err := tx.ExecContext(ctx, `
			UPDATE bills SET status = 'AWAITING_CASH', version = version + 1, updated_at = NOW() WHERE id = $1
		`, billID); err != nil {
			return nil, wrapInternal("Failed to mark bill awaiting cash", err)
		}
	}

	sid := auth.SessionID
	_ = WriteAuditTx(ctx, tx, AuditRecord{
		OrganisationID: auth.OrganisationID,
		BranchID:       auth.BranchID,
		ActorType:      "CUSTOMER_SESSION",
		ActorSessionID: &sid,
		ActionType:     "CASH_PAYMENT_SELECTED",
		EntityType:     "bill",
		EntityID:       &billID,
		Metadata:       map[string]any{"billNumber": billNumber, "amountPaise": grandTotal},
	})

	payload := map[string]any{
		"billId":          billID,
		"billNumber":      billNumber,
		"tableId":         auth.TableID,
		"tableNumber":     auth.TableNumber,
		"grandTotalPaise": grandTotal,
		"status":          BillStatusAwaitingCash,
	}
	_ = WriteOutboxTx(ctx, tx, auth.OrganisationID, auth.BranchID, &sid, "customer", "PAYMENT_STATUS_UPDATED", payload)
	_ = WriteOutboxTx(ctx, tx, auth.OrganisationID, auth.BranchID, &sid, "cashier", "CASH_AWAITING", payload)
	_ = WriteOutboxTx(ctx, tx, auth.OrganisationID, auth.BranchID, &sid, "cashier", "TABLE_STATUS_UPDATED", payload)

	if err := tx.Commit(); err != nil {
		return nil, wrapInternal("Failed to commit cash selection", err)
	}
	app.wsHub.TriggerOutboxDispatch()

	return app.getActiveOrPaidBillForSession(ctx, auth.SessionID)
}

func (app *App) SwitchCashToOnline(ctx context.Context, auth *CustomerAuthContext) (*Bill, error) {
	tx, err := app.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, wrapInternal("Failed to start switch payment tx", err)
	}
	defer func() { _ = tx.Rollback() }()

	var billID, billNumber int64
	var status string
	err = tx.QueryRowContext(ctx, `
		SELECT id, bill_number, status
		FROM bills
		WHERE session_id = $1 AND status IN ('GENERATED','AWAITING_CASH','PAYMENT_PENDING','PAID')
		FOR UPDATE
	`, auth.SessionID).Scan(&billID, &billNumber, &status)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, newAppError(http.StatusNotFound, ErrCodeNotFound, "Active bill not found")
	}
	if err != nil {
		return nil, wrapInternal("Failed to lock bill", err)
	}
	if status == BillStatusPaid {
		return nil, newAppError(http.StatusConflict, ErrCodeInvalidState, "Cash payment has already been confirmed by the cashier")
	}
	if status != BillStatusAwaitingCash {
		return app.getActiveOrPaidBillForSession(ctx, auth.SessionID)
	}

	if _, err := tx.ExecContext(ctx, `
		UPDATE bills SET status = 'GENERATED', version = version + 1, updated_at = NOW() WHERE id = $1
	`, billID); err != nil {
		return nil, wrapInternal("Failed to switch bill to online payment", err)
	}

	sid := auth.SessionID
	_ = WriteAuditTx(ctx, tx, AuditRecord{
		OrganisationID: auth.OrganisationID,
		BranchID:       auth.BranchID,
		ActorType:      "CUSTOMER_SESSION",
		ActorSessionID: &sid,
		ActionType:     "PAYMENT_SWITCHED_TO_ONLINE",
		EntityType:     "bill",
		EntityID:       &billID,
		Metadata:       map[string]any{"billNumber": billNumber},
	})

	payload := map[string]any{"billId": billID, "billNumber": billNumber, "tableId": auth.TableID, "status": BillStatusGenerated}
	_ = WriteOutboxTx(ctx, tx, auth.OrganisationID, auth.BranchID, &sid, "customer", "PAYMENT_STATUS_UPDATED", payload)
	_ = WriteOutboxTx(ctx, tx, auth.OrganisationID, auth.BranchID, &sid, "cashier", "TABLE_STATUS_UPDATED", payload)

	if err := tx.Commit(); err != nil {
		return nil, wrapInternal("Failed to commit switch to online", err)
	}
	app.wsHub.TriggerOutboxDispatch()
	return app.getActiveOrPaidBillForSession(ctx, auth.SessionID)
}

func (app *App) ConfirmCashReceived(ctx context.Context, staff *StaffAuthContext, billID int64, idemKey, reqHash string) (int, any, bool, error) {
	if staff.Role != RoleCashier && staff.Role != RoleManager && staff.Role != RoleAdmin {
		return 0, nil, false, newAppError(http.StatusForbidden, ErrCodeForbidden, "Only cashier or management can confirm cash collection")
	}

	idemScope := fmt.Sprintf("confirm-cash:branch:%d:bill:%d", staff.BranchID, billID)
	return app.runIdempotentTx(ctx, idemScope, idemKey, reqHash, func(tx *sql.Tx) (int, any, error) {
		var orgID, branchID, tableID, sessionID, billNumber, grandTotal int64
		var billStatus string
		err := tx.QueryRowContext(ctx, `
			SELECT organisation_id, branch_id, table_id, session_id, bill_number, status, grand_total_paise
			FROM bills
			WHERE id = $1 AND branch_id = $2
			FOR UPDATE
		`, billID, staff.BranchID).Scan(&orgID, &branchID, &tableID, &sessionID, &billNumber, &billStatus, &grandTotal)
		if errors.Is(err, sql.ErrNoRows) {
			return 0, nil, newAppError(http.StatusNotFound, ErrCodeNotFound, "Bill not found")
		}
		if err != nil {
			return 0, nil, wrapInternal("Failed to lock bill", err)
		}

		if billStatus == BillStatusPaid {
			return 0, nil, newAppError(http.StatusConflict, ErrCodeInvalidState, "This bill has already been settled")
		}
		if billStatus != BillStatusAwaitingCash {
			return 0, nil, newAppError(http.StatusConflict, ErrCodeInvalidState, fmt.Sprintf("Cash confirmation requires bill status AWAITING_CASH (current: %s)", billStatus))
		}

		if _, err := tx.ExecContext(ctx, `SELECT status FROM table_sessions WHERE id = $1 FOR UPDATE`, sessionID); err != nil {
			return 0, nil, wrapInternal("Failed to lock table session", err)
		}

		cashRef, refErr := generatePaymentRef("CASH")
		if refErr != nil {
			return 0, nil, wrapInternal("Failed to generate cash reference", refErr)
		}

		uid := staff.UserID
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO payment_attempts (
				organisation_id, branch_id, bill_id, session_id, method, provider,
				status, amount_paise, transaction_ref, idempotency_key, is_simulated, initiated_by_user_id, completed_at
			)
			VALUES ($1, $2, $3, $4, 'CASH', 'COUNTER_CASH', 'SUCCEEDED', $5, $6, $7, FALSE, $8, NOW())
		`, orgID, branchID, billID, sessionID, grandTotal, cashRef, idemKey, uid); err != nil {
			return 0, nil, wrapInternal("Failed to insert cash payment record", err)
		}

		if _, err := tx.ExecContext(ctx, `
			UPDATE bills
			SET status = 'PAID', paid_method = 'CASH', paid_reference = $1, paid_at = NOW(),
			    cashier_user_id = $2, version = version + 1, updated_at = NOW()
			WHERE id = $3
		`, cashRef, uid, billID); err != nil {
			return 0, nil, wrapInternal("Failed to mark bill paid", err)
		}

		if _, err := tx.ExecContext(ctx, `
			UPDATE table_sessions
			SET status = 'CLOSED', closed_at = NOW(), closed_reason = 'Settled in cash at counter', closed_by_user_id = $1, version = version + 1, last_activity_at = NOW(), updated_at = NOW()
			WHERE id = $2
		`, uid, sessionID); err != nil {
			return 0, nil, wrapInternal("Failed to close cash-settled session", err)
		}

		if _, err := tx.ExecContext(ctx, `
			UPDATE restaurant_tables SET physical_status = 'AVAILABLE', updated_at = NOW() WHERE id = $1
		`, tableID); err != nil {
			return 0, nil, wrapInternal("Failed to release table after cash payment", err)
		}

		sid := sessionID
		if err := WriteAuditTx(ctx, tx, AuditRecord{
			OrganisationID: orgID,
			BranchID:       branchID,
			ActorType:      "STAFF",
			ActorUserID:    &uid,
			ActorSessionID: &sid,
			ActionType:     "CASH_SETTLEMENT_CONFIRMED",
			EntityType:     "bill",
			EntityID:       &billID,
			Metadata: map[string]any{
				"billNumber":     billNumber,
				"amountPaise":    grandTotal,
				"transactionRef": cashRef,
				"cashier":        staff.FullName,
			},
		}); err != nil {
			return 0, nil, wrapInternal("Failed to write cash audit", err)
		}

		payload := map[string]any{
			"billId":         billID,
			"billNumber":     billNumber,
			"tableId":        tableID,
			"method":         "CASH",
			"transactionRef": cashRef,
			"amountPaise":    grandTotal,
			"status":         BillStatusPaid,
		}
		_ = WriteOutboxTx(ctx, tx, orgID, branchID, &sid, "customer", "PAYMENT_SUCCEEDED", payload)
		_ = WriteOutboxTx(ctx, tx, orgID, branchID, &sid, "cashier", "PAYMENT_SUCCEEDED", payload)
		_ = WriteOutboxTx(ctx, tx, orgID, branchID, &sid, "cashier", "TABLE_STATUS_UPDATED", payload)
		_ = WriteOutboxTx(ctx, tx, orgID, branchID, nil, "admin", "REVENUE_UPDATED", payload)

		bill, err := loadBillByIDTx(ctx, tx, billID)
		if err != nil {
			return 0, nil, err
		}
		return http.StatusOK, bill, nil
	})
}

// StaffGenerateBill allows cashier to generate a bill on behalf of a walk-in or active table session.
func (app *App) StaffGenerateBillForTable(ctx context.Context, staff *StaffAuthContext, tableID int64, requestCash bool) (*Bill, error) {
	if staff.Role != RoleCashier && staff.Role != RoleManager && staff.Role != RoleAdmin {
		return nil, newAppError(http.StatusForbidden, ErrCodeForbidden, "Only cashier or management can generate counter bills")
	}

	tx, err := app.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, wrapInternal("Failed to start staff bill tx", err)
	}
	defer func() { _ = tx.Rollback() }()

	var sessionID int64
	var sessionStatus string
	err = tx.QueryRowContext(ctx, `
		SELECT id, status FROM table_sessions
		WHERE table_id = $1 AND branch_id = $2 AND status IN ('ACTIVE','CHECKOUT_LOCKED','PAID')
		FOR UPDATE
	`, tableID, staff.BranchID).Scan(&sessionID, &sessionStatus)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, newAppError(http.StatusConflict, ErrCodeInvalidState, "No active session on this table")
	}
	if err != nil {
		return nil, wrapInternal("Failed to lock table session", err)
	}

	var billID int64
	err = tx.QueryRowContext(ctx, `
		SELECT id FROM bills WHERE session_id = $1 AND status IN ('GENERATED','AWAITING_CASH','PAYMENT_PENDING','PAID') FOR UPDATE
	`, sessionID).Scan(&billID)
	if errors.Is(err, sql.ErrNoRows) {
		// Discard empty/lock cart if cashier triggers billing
		_, _ = tx.ExecContext(ctx, `UPDATE carts SET status = 'LOCKED', version = version + 1, updated_at = NOW() WHERE session_id = $1 AND status = 'OPEN'`, sessionID)

		var billNumber int64
		var svcBps int
		if err := tx.QueryRowContext(ctx, `
			UPDATE branches SET bill_seq = bill_seq + 1, updated_at = NOW()
			WHERE id = $1 RETURNING bill_seq, service_charge_bps
		`, staff.BranchID).Scan(&billNumber, &svcBps); err != nil {
			return nil, wrapInternal("Failed to allocate bill number", err)
		}
		bill, bErr := buildBillFromOrdersTx(ctx, tx, staff.OrganisationID, staff.BranchID, tableID, sessionID, billNumber, svcBps)
		if bErr != nil {
			return nil, bErr
		}
		billID = bill.ID
		if _, err := tx.ExecContext(ctx, `
			UPDATE table_sessions SET status = 'CHECKOUT_LOCKED', version = version + 1, updated_at = NOW() WHERE id = $1
		`, sessionID); err != nil {
			return nil, wrapInternal("Failed to lock session", err)
		}
	} else if err != nil {
		return nil, wrapInternal("Failed to check bill", err)
	}

	if requestCash {
		if _, err := tx.ExecContext(ctx, `
			UPDATE bills SET status = 'AWAITING_CASH', version = version + 1, updated_at = NOW()
			WHERE id = $1 AND status = 'GENERATED'
		`, billID); err != nil {
			return nil, wrapInternal("Failed to set awaiting cash", err)
		}
	}

	uid := staff.UserID
	sid := sessionID
	_ = WriteAuditTx(ctx, tx, AuditRecord{
		OrganisationID: staff.OrganisationID,
		BranchID:       staff.BranchID,
		ActorType:      "STAFF",
		ActorUserID:    &uid,
		ActorSessionID: &sid,
		ActionType:     "STAFF_BILL_GENERATED",
		EntityType:     "bill",
		EntityID:       &billID,
		Metadata:       map[string]any{"tableId": tableID, "requestCash": requestCash},
	})
	_ = WriteOutboxTx(ctx, tx, staff.OrganisationID, staff.BranchID, &sid, "customer", "BILL_GENERATED", map[string]any{"billId": billID})
	_ = WriteOutboxTx(ctx, tx, staff.OrganisationID, staff.BranchID, &sid, "cashier", "TABLE_STATUS_UPDATED", map[string]any{"tableId": tableID})

	if err := tx.Commit(); err != nil {
		return nil, wrapInternal("Failed to commit staff bill", err)
	}
	app.wsHub.TriggerOutboxDispatch()

	txRead, err := app.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return nil, wrapInternal("Failed to read bill", err)
	}
	defer func() { _ = txRead.Rollback() }()
	return loadBillByIDTx(ctx, txRead, billID)
}

func (app *App) ClosePaidSessionToCleaning(ctx context.Context, staff *StaffAuthContext, tableID int64) error {
	if staff.Role != RoleCashier && staff.Role != RoleWaiter && staff.Role != RoleManager && staff.Role != RoleAdmin {
		return newAppError(http.StatusForbidden, ErrCodeForbidden, "Insufficient permissions for table turnover")
	}

	tx, err := app.db.BeginTx(ctx, nil)
	if err != nil {
		return wrapInternal("Failed to start close session tx", err)
	}
	defer func() { _ = tx.Rollback() }()

	var sessionID int64
	var sessionStatus string
	err = tx.QueryRowContext(ctx, `
		SELECT id, status FROM table_sessions
		WHERE table_id = $1 AND branch_id = $2 AND status IN ('ACTIVE','CHECKOUT_LOCKED','PAID')
		FOR UPDATE
	`, tableID, staff.BranchID).Scan(&sessionID, &sessionStatus)
	if errors.Is(err, sql.ErrNoRows) {
		return newAppError(http.StatusConflict, ErrCodeInvalidState, "No active or paid session on this table")
	}
	if err != nil {
		return wrapInternal("Failed to lock session", err)
	}
	if sessionStatus != SessionStatusPaid {
		return newAppError(http.StatusConflict, ErrCodeInvalidState, "Session must be PAID before closing for cleaning. Use Force Close for unpaid sessions.")
	}

	uid := staff.UserID
	if _, err := tx.ExecContext(ctx, `
		UPDATE table_sessions
		SET status = 'CLOSED', closed_at = NOW(), closed_reason = 'Paid session closed for table turnover', closed_by_user_id = $1, version = version + 1, updated_at = NOW()
		WHERE id = $2
	`, uid, sessionID); err != nil {
		return wrapInternal("Failed to close paid session", err)
	}

	if _, err := tx.ExecContext(ctx, `
		UPDATE session_devices SET is_active = FALSE, revoked_at = NOW() WHERE session_id = $1 AND is_active = TRUE
	`, sessionID); err != nil {
		return wrapInternal("Failed to revoke customer devices", err)
	}

	if _, err := tx.ExecContext(ctx, `
		UPDATE restaurant_tables SET physical_status = 'NEEDS_CLEANING', updated_at = NOW() WHERE id = $1
	`, tableID); err != nil {
		return wrapInternal("Failed to set table needs cleaning", err)
	}

	sid := sessionID
	_ = WriteAuditTx(ctx, tx, AuditRecord{
		OrganisationID: staff.OrganisationID,
		BranchID:       staff.BranchID,
		ActorType:      "STAFF",
		ActorUserID:    &uid,
		ActorSessionID: &sid,
		ActionType:     "SESSION_CLOSED_FOR_CLEANING",
		EntityType:     "table_session",
		EntityID:       &sessionID,
		Metadata:       map[string]any{"tableId": tableID},
	})
	_ = WriteOutboxTx(ctx, tx, staff.OrganisationID, staff.BranchID, &sid, "customer", "SESSION_CLOSED", map[string]any{"sessionId": sessionID})
	_ = WriteOutboxTx(ctx, tx, staff.OrganisationID, staff.BranchID, &sid, "cashier", "TABLE_STATUS_UPDATED", map[string]any{"tableId": tableID, "floorStatus": FloorStatusNeedsCleaning})

	if err := tx.Commit(); err != nil {
		return wrapInternal("Failed to commit session close", err)
	}
	app.wsHub.TriggerOutboxDispatch()
	return nil
}

func (app *App) MarkTableReadyAvailable(ctx context.Context, staff *StaffAuthContext, tableID int64) error {
	if staff.Role != RoleCashier && staff.Role != RoleWaiter && staff.Role != RoleManager && staff.Role != RoleAdmin {
		return newAppError(http.StatusForbidden, ErrCodeForbidden, "Insufficient permissions to confirm table turnover")
	}

	tx, err := app.db.BeginTx(ctx, nil)
	if err != nil {
		return wrapInternal("Failed to start mark ready tx", err)
	}
	defer func() { _ = tx.Rollback() }()

	var physStatus string
	var tableNum int
	err = tx.QueryRowContext(ctx, `
		SELECT physical_status, table_number FROM restaurant_tables
		WHERE id = $1 AND branch_id = $2
		FOR UPDATE
	`, tableID, staff.BranchID).Scan(&physStatus, &tableNum)
	if errors.Is(err, sql.ErrNoRows) {
		return newAppError(http.StatusNotFound, ErrCodeNotFound, "Table not found")
	}
	if err != nil {
		return wrapInternal("Failed to lock table", err)
	}

	// Ensure no unclosed active/paid session exists.
	var activeSessID int64
	var activeSessStatus string
	err = tx.QueryRowContext(ctx, `
		SELECT id, status FROM table_sessions
		WHERE table_id = $1 AND status IN ('ACTIVE','CHECKOUT_LOCKED','PAID')
		FOR UPDATE
	`, tableID).Scan(&activeSessID, &activeSessStatus)
	if err == nil {
		if activeSessStatus == SessionStatusPaid {
			// Allow direct turnover if paid, or close it cleanly first!
			uid := staff.UserID
			_, _ = tx.ExecContext(ctx, `
				UPDATE table_sessions
				SET status = 'CLOSED', closed_at = NOW(), closed_reason = 'Confirmed turnover', closed_by_user_id = $1, updated_at = NOW()
				WHERE id = $2
			`, uid, activeSessID)
			_, _ = tx.ExecContext(ctx, `UPDATE session_devices SET is_active = FALSE, revoked_at = NOW() WHERE session_id = $1 AND is_active = TRUE`, activeSessID)
			sid := activeSessID
			_ = WriteOutboxTx(ctx, tx, staff.OrganisationID, staff.BranchID, &sid, "customer", "SESSION_CLOSED", map[string]any{"sessionId": activeSessID})
		} else {
			return newAppError(http.StatusConflict, ErrCodeInvalidState, "Cannot mark table available while an unpaid session is active")
		}
	}

	if _, err := tx.ExecContext(ctx, `
		UPDATE restaurant_tables SET physical_status = 'AVAILABLE', updated_at = NOW() WHERE id = $1
	`, tableID); err != nil {
		return wrapInternal("Failed to mark table available", err)
	}

	uid := staff.UserID
	_ = WriteAuditTx(ctx, tx, AuditRecord{
		OrganisationID: staff.OrganisationID,
		BranchID:       staff.BranchID,
		ActorType:      "STAFF",
		ActorUserID:    &uid,
		ActionType:     "TABLE_TURNOVER_CONFIRMED",
		EntityType:     "restaurant_table",
		EntityID:       &tableID,
		Metadata:       map[string]any{"tableNumber": tableNum},
	})
	_ = WriteOutboxTx(ctx, tx, staff.OrganisationID, staff.BranchID, nil, "cashier", "TABLE_STATUS_UPDATED", map[string]any{"tableId": tableID, "floorStatus": FloorStatusAvailable})

	if err := tx.Commit(); err != nil {
		return wrapInternal("Failed to commit table turnover", err)
	}
	app.wsHub.TriggerOutboxDispatch()
	return nil
}

func (app *App) ForceCloseTableSession(ctx context.Context, staff *StaffAuthContext, tableID int64, reason string) error {
	if staff.Role != RoleManager && staff.Role != RoleAdmin {
		return newAppError(http.StatusForbidden, ErrCodeForbidden, "Force-closing a table session requires Manager or Admin permission")
	}
	reason = strings.TrimSpace(reason)
	if len(reason) < 3 {
		return newAppError(http.StatusBadRequest, ErrCodeValidation, "A mandatory reason is required to force-close a table session")
	}

	tx, err := app.db.BeginTx(ctx, nil)
	if err != nil {
		return wrapInternal("Failed to start force-close tx", err)
	}
	defer func() { _ = tx.Rollback() }()

	var sessionID int64
	var sessionStatus string
	err = tx.QueryRowContext(ctx, `
		SELECT id, status FROM table_sessions
		WHERE table_id = $1 AND branch_id = $2 AND status IN ('ACTIVE','CHECKOUT_LOCKED','PAID')
		FOR UPDATE
	`, tableID, staff.BranchID).Scan(&sessionID, &sessionStatus)
	if errors.Is(err, sql.ErrNoRows) {
		return newAppError(http.StatusConflict, ErrCodeInvalidState, "No active session on this table")
	}
	if err != nil {
		return wrapInternal("Failed to lock session", err)
	}

	newStatus := SessionStatusAbandoned
	if sessionStatus == SessionStatusPaid {
		newStatus = SessionStatusClosed
	}

	uid := staff.UserID
	if _, err := tx.ExecContext(ctx, `
		UPDATE table_sessions
		SET status = $1, closed_at = NOW(), closed_reason = $2, closed_by_user_id = $3, version = version + 1, updated_at = NOW()
		WHERE id = $4
	`, newStatus, reason, uid, sessionID); err != nil {
		return wrapInternal("Failed to force-close session", err)
	}

	_, _ = tx.ExecContext(ctx, `UPDATE carts SET status = 'DISCARDED', updated_at = NOW() WHERE session_id = $1 AND status IN ('OPEN','LOCKED')`, sessionID)
	_, _ = tx.ExecContext(ctx, `UPDATE bills SET status = 'VOIDED', void_reason = $1, voided_at = NOW(), updated_at = NOW() WHERE session_id = $2 AND status IN ('GENERATED','AWAITING_CASH','PAYMENT_PENDING')`, "Force-closed: "+reason, sessionID)
	_, _ = tx.ExecContext(ctx, `UPDATE session_devices SET is_active = FALSE, revoked_at = NOW() WHERE session_id = $1 AND is_active = TRUE`, sessionID)
	_, _ = tx.ExecContext(ctx, `UPDATE restaurant_tables SET physical_status = 'NEEDS_CLEANING', updated_at = NOW() WHERE id = $1`, tableID)

	sid := sessionID
	if err := WriteAuditTx(ctx, tx, AuditRecord{
		OrganisationID: staff.OrganisationID,
		BranchID:       staff.BranchID,
		ActorType:      "STAFF",
		ActorUserID:    &uid,
		ActorSessionID: &sid,
		ActionType:     "SESSION_FORCE_CLOSED",
		EntityType:     "table_session",
		EntityID:       &sessionID,
		Reason:         reason,
		Metadata:       map[string]any{"tableId": tableID, "previousStatus": sessionStatus},
	}); err != nil {
		return wrapInternal("Failed to write force-close audit", err)
	}

	_ = WriteOutboxTx(ctx, tx, staff.OrganisationID, staff.BranchID, &sid, "customer", "SESSION_CLOSED", map[string]any{"sessionId": sessionID, "reason": reason})
	_ = WriteOutboxTx(ctx, tx, staff.OrganisationID, staff.BranchID, &sid, "cashier", "TABLE_STATUS_UPDATED", map[string]any{"tableId": tableID})

	if err := tx.Commit(); err != nil {
		return wrapInternal("Failed to commit force-close", err)
	}
	app.wsHub.TriggerOutboxDispatch()
	return nil
}

func (app *App) GetFloorStatus(ctx context.Context, branchID int64) ([]FloorTableSummary, error) {
	branch, err := app.getBranchByID(ctx, branchID)
	if err != nil {
		return nil, err
	}

	tRows, err := app.db.QueryContext(ctx, `
		SELECT id, organisation_id, branch_id, table_number, label, capacity, qr_token,
		       pin_code, is_demo_pin, physical_status, is_active
		FROM restaurant_tables
		WHERE branch_id = $1 AND is_active = TRUE
		ORDER BY table_number ASC
	`, branchID)
	if err != nil {
		return nil, wrapInternal("Failed to load floor tables", err)
	}
	defer tRows.Close()

	var tables []RestaurantTable
	tableIdxByID := make(map[int64]int)
	for tRows.Next() {
		var tbl RestaurantTable
		if err := tRows.Scan(
			&tbl.ID, &tbl.OrganisationID, &tbl.BranchID, &tbl.TableNumber, &tbl.Label,
			&tbl.Capacity, &tbl.QRToken, &tbl.PinCode, &tbl.IsDemoPin, &tbl.PhysicalStatus, &tbl.IsActive,
		); err != nil {
			return nil, wrapInternal("Failed to scan floor table", err)
		}
		if !app.cfg.DemoMode && !tbl.IsDemoPin {
			tbl.PinCode = ""
		}
		tableIdxByID[tbl.ID] = len(tables)
		tables = append(tables, tbl)
	}
	if err := tRows.Err(); err != nil {
		return nil, wrapInternal("Failed to read floor tables", err)
	}

	result := make([]FloorTableSummary, len(tables))
	for i, tbl := range tables {
		result[i] = FloorTableSummary{
			Table:       tbl,
			FloorStatus: FloorStatusAvailable,
		}
	}

	// Load active sessions for this branch.
	sRows, err := app.db.QueryContext(ctx, `
		SELECT id, organisation_id, branch_id, table_id, status, started_by_type,
		       order_rounds_count, version, last_activity_at, created_at
		FROM table_sessions
		WHERE branch_id = $1 AND status IN ('ACTIVE','CHECKOUT_LOCKED')
	`, branchID)
	if err != nil {
		return nil, wrapInternal("Failed to load active sessions", err)
	}
	defer sRows.Close()

	var sessionIDs []int64
	tableIdxBySession := make(map[int64]int)
	inactivityThreshold := time.Now().UTC().Add(-time.Duration(branch.SessionInactivityMinutes) * time.Minute)

	for sRows.Next() {
		var s TableSession
		if err := sRows.Scan(
			&s.ID, &s.OrganisationID, &s.BranchID, &s.TableID, &s.Status,
			&s.StartedByType, &s.OrderRoundsCount, &s.Version, &s.LastActivityAt, &s.CreatedAt,
		); err != nil {
			return nil, wrapInternal("Failed to scan active session", err)
		}
		if idx, ok := tableIdxByID[s.TableID]; ok {
			sCopy := s
			result[idx].Session = &sCopy
			tCopy := s.LastActivityAt
			result[idx].LastActivityAt = &tCopy
			result[idx].IsAbandoned = s.Status != SessionStatusPaid && s.LastActivityAt.Before(inactivityThreshold)
			result[idx].FloorStatus = FloorStatusOccupied
			sessionIDs = append(sessionIDs, s.ID)
			tableIdxBySession[s.ID] = idx
		}
	}
	if err := sRows.Err(); err != nil {
		return nil, wrapInternal("Failed to read active sessions", err)
	}

	if len(sessionIDs) == 0 {
		return result, nil
	}

	// Batch order status counts per session.
	oRows, err := app.db.QueryContext(ctx, `
		SELECT session_id,
		       COUNT(*) FILTER (WHERE status != 'CANCELLED'),
		       COUNT(*) FILTER (WHERE status = 'NEW'),
		       COUNT(*) FILTER (WHERE status = 'PREPARING'),
		       COUNT(*) FILTER (WHERE status = 'READY'),
		       COUNT(*) FILTER (WHERE status = 'SERVED')
		FROM orders
		WHERE session_id = ANY($1)
		GROUP BY session_id
	`, sessionIDs)
	if err != nil {
		return nil, wrapInternal("Failed to query session order counts", err)
	}
	defer oRows.Close()
	for oRows.Next() {
		var sid int64
		var tot, n, p, r, sv int
		if err := oRows.Scan(&sid, &tot, &n, &p, &r, &sv); err != nil {
			return nil, wrapInternal("Failed to scan order counts", err)
		}
		if idx, ok := tableIdxBySession[sid]; ok {
			result[idx].ActiveOrders = tot
			result[idx].NewCount = n
			result[idx].PreparingCount = p
			result[idx].ReadyCount = r
			result[idx].ServedCount = sv
		}
	}
	if err := oRows.Err(); err != nil {
		return nil, wrapInternal("Failed to read order counts", err)
	}

	// Batch cart item counts per session.
	cRows, err := app.db.QueryContext(ctx, `
		SELECT c.session_id, COALESCE(SUM(ci.quantity), 0)
		FROM carts c
		LEFT JOIN cart_items ci ON ci.cart_id = c.id
		WHERE c.session_id = ANY($1) AND c.status = 'OPEN'
		GROUP BY c.session_id
	`, sessionIDs)
	if err != nil {
		return nil, wrapInternal("Failed to query cart item counts", err)
	}
	defer cRows.Close()
	for cRows.Next() {
		var sid int64
		var cnt int
		if err := cRows.Scan(&sid, &cnt); err != nil {
			return nil, wrapInternal("Failed to scan cart count", err)
		}
		if idx, ok := tableIdxBySession[sid]; ok {
			result[idx].CartItemCount = cnt
		}
	}

	// Batch active/paid bills per session.
	bRows, err := app.db.QueryContext(ctx, `
		SELECT id, session_id, bill_number, status, subtotal_paise, tax_paise, grand_total_paise, paid_method, paid_reference, paid_at
		FROM bills
		WHERE session_id = ANY($1) AND status IN ('GENERATED','AWAITING_CASH','PAYMENT_PENDING','PAID')
	`, sessionIDs)
	if err != nil {
		return nil, wrapInternal("Failed to query session bills", err)
	}
	defer bRows.Close()
	for bRows.Next() {
		var b Bill
		if err := bRows.Scan(&b.ID, &b.SessionID, &b.BillNumber, &b.Status, &b.SubtotalPaise, &b.TaxPaise, &b.GrandTotalPaise, &b.PaidMethod, &b.PaidReference, &b.PaidAt); err != nil {
			return nil, wrapInternal("Failed to scan session bill", err)
		}
		if idx, ok := tableIdxBySession[b.SessionID]; ok {
			bCopy := b
			result[idx].Bill = &bCopy
		}
	}
	if err := bRows.Err(); err != nil {
		return nil, wrapInternal("Failed to read session bills", err)
	}

	return result, nil
}
