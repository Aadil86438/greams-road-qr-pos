package main

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"
)

func (app *App) GenerateBillForSession(ctx context.Context, auth *CustomerAuthContext, idemKey, reqHash string) (int, any, bool, error) {
	scopeKey := fmt.Sprintf("bill-gen:session:%d", auth.SessionID)
	return app.runIdempotentTx(ctx, scopeKey, idemKey, reqHash, func(tx *sql.Tx) (int, any, error) {
		var sessionStatus string
		err := tx.QueryRowContext(ctx, `SELECT status FROM table_sessions WHERE id = $1 FOR UPDATE`, auth.SessionID).Scan(&sessionStatus)
		if err != nil {
			return 0, nil, wrapInternal("Failed to lock session", err)
		}

		// If a non-voided bill already exists, return it idempotently.
		var existingBillID int64
		err = tx.QueryRowContext(ctx, `
			SELECT id FROM bills
			WHERE session_id = $1 AND status IN ('GENERATED','AWAITING_CASH','PAYMENT_PENDING','PAID')
			LIMIT 1
		`, auth.SessionID).Scan(&existingBillID)
		if err == nil {
			bill, bErr := loadBillByIDTx(ctx, tx, existingBillID)
			if bErr != nil {
				return 0, nil, bErr
			}
			return http.StatusOK, bill, nil
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return 0, nil, wrapInternal("Failed to check existing bill", err)
		}

		if sessionStatus != SessionStatusActive {
			return 0, nil, newAppError(http.StatusConflict, ErrCodeInvalidState, "Session cannot generate a bill in its current state")
		}

		// Ensure cart has zero unsubmitted items.
		var cartID int64
		err = tx.QueryRowContext(ctx, `
			SELECT id FROM carts WHERE session_id = $1 AND status = 'OPEN' FOR UPDATE
		`, auth.SessionID).Scan(&cartID)
		if err == nil {
			var cartItemCount int
			if err := tx.QueryRowContext(ctx, `SELECT COALESCE(SUM(quantity), 0) FROM cart_items WHERE cart_id = $1`, cartID).Scan(&cartItemCount); err != nil {
				return 0, nil, wrapInternal("Failed to inspect cart", err)
			}
			if cartItemCount > 0 {
				return 0, nil, newAppError(
					http.StatusUnprocessableEntity,
					ErrCodeUnsubmittedCart,
					fmt.Sprintf("You have %d unsubmitted item(s) in your cart. Submit them to the kitchen or discard them before generating the final bill.", cartItemCount),
					map[string]any{"unsubmittedCount": cartItemCount},
				)
			}
			if _, err := tx.ExecContext(ctx, `UPDATE carts SET status = 'LOCKED', version = version + 1, updated_at = NOW() WHERE id = $1`, cartID); err != nil {
				return 0, nil, wrapInternal("Failed to lock cart", err)
			}
		} else if !errors.Is(err, sql.ErrNoRows) {
			return 0, nil, wrapInternal("Failed to lock cart", err)
		}

		// Allocate bill number and read branch service charge config.
		var billNumber int64
		var serviceChargeBps int
		if err := tx.QueryRowContext(ctx, `
			UPDATE branches SET bill_seq = bill_seq + 1, updated_at = NOW()
			WHERE id = $1
			RETURNING bill_seq, service_charge_bps
		`, auth.BranchID).Scan(&billNumber, &serviceChargeBps); err != nil {
			return 0, nil, wrapInternal("Failed to allocate bill number", err)
		}

		bill, err := buildBillFromOrdersTx(ctx, tx, auth.OrganisationID, auth.BranchID, auth.TableID, auth.SessionID, billNumber, serviceChargeBps)
		if err != nil {
			return 0, nil, err
		}

		if _, err := tx.ExecContext(ctx, `
			UPDATE table_sessions
			SET status = 'CHECKOUT_LOCKED', version = version + 1, last_activity_at = NOW(), updated_at = NOW()
			WHERE id = $1
		`, auth.SessionID); err != nil {
			return 0, nil, wrapInternal("Failed to lock session for checkout", err)
		}

		sid := auth.SessionID
		if err := WriteAuditTx(ctx, tx, AuditRecord{
			OrganisationID: auth.OrganisationID,
			BranchID:       auth.BranchID,
			ActorType:      "CUSTOMER_SESSION",
			ActorSessionID: &sid,
			ActionType:     "BILL_GENERATED",
			EntityType:     "bill",
			EntityID:       &bill.ID,
			Metadata: map[string]any{
				"billNumber":      bill.BillNumber,
				"grandTotalPaise": bill.GrandTotalPaise,
			},
		}); err != nil {
			return 0, nil, wrapInternal("Failed to write bill audit", err)
		}

		payload := map[string]any{
			"billId":          bill.ID,
			"billNumber":      bill.BillNumber,
			"tableId":         auth.TableID,
			"grandTotalPaise": bill.GrandTotalPaise,
			"status":          bill.Status,
		}
		_ = WriteOutboxTx(ctx, tx, auth.OrganisationID, auth.BranchID, &sid, "customer", "BILL_GENERATED", payload)
		_ = WriteOutboxTx(ctx, tx, auth.OrganisationID, auth.BranchID, &sid, "cashier", "BILL_GENERATED", payload)

		return http.StatusCreated, bill, nil
	})
}

func buildBillFromOrdersTx(ctx context.Context, tx *sql.Tx, orgID, branchID, tableID, sessionID, billNumber int64, serviceChargeBps int) (*Bill, error) {
	rows, err := tx.QueryContext(ctx, `
		SELECT oi.id, oi.order_id, oi.item_name_snapshot, oi.quantity, oi.unit_price_paise,
		       oi.modifiers_total_paise, oi.tax_rate_bps, oi.line_subtotal_paise, oi.line_tax_paise, oi.line_total_paise
		FROM order_items oi
		JOIN orders o ON o.id = oi.order_id
		WHERE o.session_id = $1 AND o.status != 'CANCELLED' AND oi.status = 'ACTIVE'
		ORDER BY o.round_number ASC, oi.id ASC
	`, sessionID)
	if err != nil {
		return nil, wrapInternal("Failed to query session order items", err)
	}

	type lineRow struct {
		OrderItemID int64
		OrderID     int64
		Name        string
		Qty         int
		UnitPrice   int64
		ModTotal    int64
		TaxBps      int
		Sub         int64
		Tax         int64
		Total       int64
	}
	var lines []lineRow
	var itemIDs []int64
	for rows.Next() {
		var r lineRow
		if scanErr := rows.Scan(&r.OrderItemID, &r.OrderID, &r.Name, &r.Qty, &r.UnitPrice, &r.ModTotal, &r.TaxBps, &r.Sub, &r.Tax, &r.Total); scanErr != nil {
			_ = rows.Close()
			return nil, wrapInternal("Failed to scan order item for bill", scanErr)
		}
		lines = append(lines, r)
		itemIDs = append(itemIDs, r.OrderItemID)
	}
	_ = rows.Close()

	if len(lines) == 0 {
		return nil, newAppError(http.StatusUnprocessableEntity, ErrCodeInvalidState, "Please place at least one order before generating a bill")
	}

	// Batch load modifiers summary per order_item_id
	modSummaries := make(map[int64]string)
	mRows, err := tx.QueryContext(ctx, `
		SELECT order_item_id, modifier_name_snapshot
		FROM order_item_modifiers
		WHERE order_item_id = ANY($1)
		ORDER BY id ASC
	`, itemIDs)
	if err != nil {
		return nil, wrapInternal("Failed to load modifiers for bill", err)
	}
	modNames := make(map[int64][]string)
	for mRows.Next() {
		var oiID int64
		var mName string
		if scanErr := mRows.Scan(&oiID, &mName); scanErr != nil {
			_ = mRows.Close()
			return nil, wrapInternal("Failed to scan bill modifier", scanErr)
		}
		modNames[oiID] = append(modNames[oiID], mName)
	}
	_ = mRows.Close()
	for id, names := range modNames {
		modSummaries[id] = strings.Join(names, ", ")
	}

	var subTotal, taxTotal int64
	for _, ln := range lines {
		subTotal += ln.Sub
		taxTotal += ln.Tax
	}
	serviceCharge := calcTaxPaise(subTotal, serviceChargeBps)
	grandTotal := subTotal + serviceCharge + taxTotal

	var billID int64
	err = tx.QueryRowContext(ctx, `
		INSERT INTO bills (
			organisation_id, branch_id, table_id, session_id, bill_number, status,
			subtotal_paise, discount_paise, service_charge_paise, tax_paise, grand_total_paise
		)
		VALUES ($1, $2, $3, $4, $5, 'GENERATED', $6, 0, $7, $8, $9)
		RETURNING id
	`, orgID, branchID, tableID, sessionID, billNumber, subTotal, serviceCharge, taxTotal, grandTotal).Scan(&billID)
	if err != nil {
		return nil, wrapInternal("Failed to insert bill", err)
	}

	for _, ln := range lines {
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO bill_items (
				bill_id, order_id, order_item_id, item_name_snapshot, modifiers_summary,
				quantity, unit_price_paise, modifiers_total_paise, tax_rate_bps,
				line_subtotal_paise, line_tax_paise, line_total_paise
			)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12)
		`, billID, ln.OrderID, ln.OrderItemID, ln.Name, modSummaries[ln.OrderItemID], ln.Qty, ln.UnitPrice, ln.ModTotal, ln.TaxBps, ln.Sub, ln.Tax, ln.Total); err != nil {
			return nil, wrapInternal("Failed to insert bill item", err)
		}
	}

	return loadBillByIDTx(ctx, tx, billID)
}

func recalculateGeneratedBillTx(ctx context.Context, tx *sql.Tx, billID, sessionID, branchID int64) error {
	if _, err := tx.ExecContext(ctx, `DELETE FROM bill_items WHERE bill_id = $1`, billID); err != nil {
		return wrapInternal("Failed to clear old bill items", err)
	}

	var serviceChargeBps int
	if err := tx.QueryRowContext(ctx, `SELECT service_charge_bps FROM branches WHERE id = $1`, branchID).Scan(&serviceChargeBps); err != nil {
		return wrapInternal("Failed to read branch settings", err)
	}

	rows, err := tx.QueryContext(ctx, `
		SELECT oi.id, oi.order_id, oi.item_name_snapshot, oi.quantity, oi.unit_price_paise,
		       oi.modifiers_total_paise, oi.tax_rate_bps, oi.line_subtotal_paise, oi.line_tax_paise, oi.line_total_paise
		FROM order_items oi
		JOIN orders o ON o.id = oi.order_id
		WHERE o.session_id = $1 AND o.status != 'CANCELLED' AND oi.status = 'ACTIVE'
		ORDER BY o.round_number ASC, oi.id ASC
	`, sessionID)
	if err != nil {
		return wrapInternal("Failed to query active items for bill recalculation", err)
	}
	var subTotal, taxTotal int64
	type itemRec struct {
		OrderItemID int64
		OrderID     int64
		Name        string
		Qty         int
		Unit        int64
		Mod         int64
		TaxBps      int
		Sub         int64
		Tax         int64
		Tot         int64
	}
	var items []itemRec
	for rows.Next() {
		var r itemRec
		if sErr := rows.Scan(&r.OrderItemID, &r.OrderID, &r.Name, &r.Qty, &r.Unit, &r.Mod, &r.TaxBps, &r.Sub, &r.Tax, &r.Tot); sErr != nil {
			_ = rows.Close()
			return wrapInternal("Failed to scan item for bill recalculation", sErr)
		}
		subTotal += r.Sub
		taxTotal += r.Tax
		items = append(items, r)
	}
	_ = rows.Close()

	if len(items) == 0 {
		// Void the bill and reopen session since zero active items remain.
		if _, err := tx.ExecContext(ctx, `
			UPDATE bills SET status = 'VOIDED', void_reason = 'All items cancelled', voided_at = NOW(), subtotal_paise = 0, tax_paise = 0, grand_total_paise = 0, updated_at = NOW()
			WHERE id = $1
		`, billID); err != nil {
			return wrapInternal("Failed to void empty bill", err)
		}
		if _, err := tx.ExecContext(ctx, `UPDATE table_sessions SET status = 'ACTIVE', version = version + 1, updated_at = NOW() WHERE id = $1`, sessionID); err != nil {
			return wrapInternal("Failed to unlock session", err)
		}
		_, _ = tx.ExecContext(ctx, `UPDATE carts SET status = 'OPEN', version = version + 1, updated_at = NOW() WHERE session_id = $1 AND status = 'LOCKED'`, sessionID)
		return nil
	}

	svc := calcTaxPaise(subTotal, serviceChargeBps)
	grand := subTotal + svc + taxTotal
	for _, ln := range items {
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO bill_items (
				bill_id, order_id, order_item_id, item_name_snapshot, modifiers_summary,
				quantity, unit_price_paise, modifiers_total_paise, tax_rate_bps,
				line_subtotal_paise, line_tax_paise, line_total_paise
			)
			VALUES ($1, $2, $3, $4, '', $5, $6, $7, $8, $9, $10, $11)
		`, billID, ln.OrderID, ln.OrderItemID, ln.Name, ln.Qty, ln.Unit, ln.Mod, ln.TaxBps, ln.Sub, ln.Tax, ln.Tot); err != nil {
			return wrapInternal("Failed to insert recalculated bill item", err)
		}
	}
	if _, err := tx.ExecContext(ctx, `
		UPDATE bills SET subtotal_paise = $1, service_charge_paise = $2, tax_paise = $3, grand_total_paise = $4, version = version + 1, updated_at = NOW()
		WHERE id = $5
	`, subTotal, svc, taxTotal, grand, billID); err != nil {
		return wrapInternal("Failed to update recalculated bill", err)
	}
	return nil
}

func (app *App) ReopenMenuFromBill(ctx context.Context, auth *CustomerAuthContext) (*CustomerSessionState, error) {
	tx, err := app.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, wrapInternal("Failed to start reopen tx", err)
	}
	defer func() { _ = tx.Rollback() }()

	var sessionStatus string
	if err := tx.QueryRowContext(ctx, `SELECT status FROM table_sessions WHERE id = $1 FOR UPDATE`, auth.SessionID).Scan(&sessionStatus); err != nil {
		return nil, wrapInternal("Failed to lock session", err)
	}

	var billID, billNumber int64
	var billStatus string
	err = tx.QueryRowContext(ctx, `
		SELECT id, bill_number, status
		FROM bills
		WHERE session_id = $1 AND status IN ('GENERATED','AWAITING_CASH','PAYMENT_PENDING','PAID')
		FOR UPDATE
	`, auth.SessionID).Scan(&billID, &billNumber, &billStatus)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, newAppError(http.StatusConflict, ErrCodeInvalidState, "No active bill to reopen")
	}
	if err != nil {
		return nil, wrapInternal("Failed to lock bill", err)
	}

	if billStatus != BillStatusGenerated {
		return nil, newAppError(http.StatusConflict, ErrCodeInvalidState, fmt.Sprintf("Cannot reopen menu while bill is in %s state", billStatus))
	}

	var activePayCount int
	if err := tx.QueryRowContext(ctx, `
		SELECT COUNT(*) FROM payment_attempts
		WHERE bill_id = $1 AND status IN ('PENDING','SUCCEEDED')
	`, billID).Scan(&activePayCount); err != nil {
		return nil, wrapInternal("Failed to check payment attempts", err)
	}
	if activePayCount > 0 {
		return nil, newAppError(http.StatusConflict, ErrCodeInvalidState, "Cannot reopen menu because a payment is already pending or completed")
	}

	if _, err := tx.ExecContext(ctx, `
		UPDATE bills
		SET status = 'VOIDED', void_reason = 'Customer reopened menu to add more items', voided_at = NOW(), version = version + 1, updated_at = NOW()
		WHERE id = $1
	`, billID); err != nil {
		return nil, wrapInternal("Failed to supersede bill", err)
	}

	if _, err := tx.ExecContext(ctx, `
		UPDATE table_sessions
		SET status = 'ACTIVE', version = version + 1, last_activity_at = NOW(), updated_at = NOW()
		WHERE id = $1
	`, auth.SessionID); err != nil {
		return nil, wrapInternal("Failed to reopen session", err)
	}

	res, err := tx.ExecContext(ctx, `
		UPDATE carts SET status = 'OPEN', version = version + 1, updated_at = NOW()
		WHERE session_id = $1 AND status = 'LOCKED'
	`, auth.SessionID)
	if err != nil {
		return nil, wrapInternal("Failed to unlock cart", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO carts (organisation_id, branch_id, session_id, status)
			VALUES ($1, $2, $3, 'OPEN')
			ON CONFLICT DO NOTHING
		`, auth.OrganisationID, auth.BranchID, auth.SessionID); err != nil {
			return nil, wrapInternal("Failed to recreate open cart", err)
		}
	}

	sid := auth.SessionID
	if err := WriteAuditTx(ctx, tx, AuditRecord{
		OrganisationID: auth.OrganisationID,
		BranchID:       auth.BranchID,
		ActorType:      "CUSTOMER_SESSION",
		ActorSessionID: &sid,
		ActionType:     "BILL_REOPENED",
		EntityType:     "bill",
		EntityID:       &billID,
		Reason:         "Customer reopened menu before payment",
		Metadata:       map[string]any{"billNumber": billNumber},
	}); err != nil {
		return nil, wrapInternal("Failed to write reopen audit", err)
	}

	_ = WriteOutboxTx(ctx, tx, auth.OrganisationID, auth.BranchID, &sid, "customer", "BILL_REOPENED", map[string]any{"billId": billID})
	_ = WriteOutboxTx(ctx, tx, auth.OrganisationID, auth.BranchID, &sid, "cashier", "TABLE_STATUS_UPDATED", map[string]any{"tableId": auth.TableID})

	if err := tx.Commit(); err != nil {
		return nil, wrapInternal("Failed to commit reopen", err)
	}
	app.wsHub.TriggerOutboxDispatch()

	return app.GetCustomerSessionState(ctx, auth)
}

func (app *App) getActiveOrPaidBillForSession(ctx context.Context, sessionID int64) (*Bill, error) {
	var billID int64
	err := app.db.QueryRowContext(ctx, `
		SELECT id FROM bills
		WHERE session_id = $1 AND status IN ('GENERATED','AWAITING_CASH','PAYMENT_PENDING','PAID','REFUNDED')
		ORDER BY id DESC LIMIT 1
	`, sessionID).Scan(&billID)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, wrapInternal("Failed to find session bill", err)
	}
	tx, err := app.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return nil, wrapInternal("Failed to start read tx", err)
	}
	defer func() { _ = tx.Rollback() }()
	return loadBillByIDTx(ctx, tx, billID)
}

func loadBillByIDTx(ctx context.Context, tx *sql.Tx, billID int64) (*Bill, error) {
	var b Bill
	err := tx.QueryRowContext(ctx, `
		SELECT b.id, b.branch_id, b.table_id, rt.table_number, rt.label, b.session_id,
		       b.bill_number, b.status, b.subtotal_paise, b.discount_paise, b.service_charge_paise,
		       b.tax_paise, b.grand_total_paise, b.paid_method, b.paid_reference, b.paid_at,
		       b.version, b.created_at
		FROM bills b
		JOIN restaurant_tables rt ON rt.id = b.table_id
		WHERE b.id = $1
	`, billID).Scan(
		&b.ID, &b.BranchID, &b.TableID, &b.TableNumber, &b.TableLabel, &b.SessionID,
		&b.BillNumber, &b.Status, &b.SubtotalPaise, &b.DiscountPaise, &b.ServiceChargePaise,
		&b.TaxPaise, &b.GrandTotalPaise, &b.PaidMethod, &b.PaidReference, &b.PaidAt,
		&b.Version, &b.CreatedAt,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, newAppError(http.StatusNotFound, ErrCodeNotFound, "Bill not found")
	}
	if err != nil {
		return nil, wrapInternal("Failed to load bill", err)
	}
	b.Items = []BillItem{}
	b.PaymentAttempts = []PaymentAttempt{}

	iRows, err := tx.QueryContext(ctx, `
		SELECT id, order_id, order_item_id, item_name_snapshot, modifiers_summary,
		       quantity, unit_price_paise, modifiers_total_paise, tax_rate_bps,
		       line_subtotal_paise, line_tax_paise, line_total_paise
		FROM bill_items
		WHERE bill_id = $1
		ORDER BY id ASC
	`, billID)
	if err != nil {
		return nil, wrapInternal("Failed to query bill items", err)
	}
	defer iRows.Close()
	for iRows.Next() {
		var bi BillItem
		if err := iRows.Scan(
			&bi.ID, &bi.OrderID, &bi.OrderItemID, &bi.ItemName, &bi.ModifiersSummary,
			&bi.Quantity, &bi.UnitPricePaise, &bi.ModifiersTotalPaise, &bi.TaxRateBps,
			&bi.LineSubtotalPaise, &bi.LineTaxPaise, &bi.LineTotalPaise,
		); err != nil {
			return nil, wrapInternal("Failed to scan bill item", err)
		}
		b.Items = append(b.Items, bi)
	}
	if err := iRows.Err(); err != nil {
		return nil, wrapInternal("Failed to read bill items", err)
	}

	pRows, err := tx.QueryContext(ctx, `
		SELECT id, bill_id, method, provider, status, amount_paise,
		       COALESCE(transaction_ref, ''), failure_reason, is_simulated, completed_at, created_at
		FROM payment_attempts
		WHERE bill_id = $1
		ORDER BY id DESC
	`, billID)
	if err != nil {
		return nil, wrapInternal("Failed to query payment attempts", err)
	}
	defer pRows.Close()
	for pRows.Next() {
		var pa PaymentAttempt
		if err := pRows.Scan(
			&pa.ID, &pa.BillID, &pa.Method, &pa.Provider, &pa.Status, &pa.AmountPaise,
			&pa.TransactionRef, &pa.FailureReason, &pa.IsSimulated, &pa.CompletedAt, &pa.CreatedAt,
		); err != nil {
			return nil, wrapInternal("Failed to scan payment attempt", err)
		}
		b.PaymentAttempts = append(b.PaymentAttempts, pa)
	}
	if err := pRows.Err(); err != nil {
		return nil, wrapInternal("Failed to read payment attempts", err)
	}

	return &b, nil
}

type RevenueSummary struct {
	Date                  string `json:"date"`
	Timezone              string `json:"timezone"`
	TotalOrders           int    `json:"totalOrders"`
	CancelledOrders       int    `json:"cancelledOrders"`
	PaidBillsCount        int    `json:"paidBillsCount"`
	GrossSalesPaise       int64  `json:"grossSalesPaise"`
	DiscountsPaise        int64  `json:"discountsPaise"`
	TaxCollectedPaise     int64  `json:"taxCollectedPaise"`
	ServiceChargePaise    int64  `json:"serviceChargePaise"`
	RefundsPaise          int64  `json:"refundsPaise"`
	NetRevenuePaise       int64  `json:"netRevenuePaise"`
	OnlineDemoTotalPaise  int64  `json:"onlineDemoTotalPaise"`
	CashTotalPaise        int64  `json:"cashTotalPaise"`
	OutstandingBillsCount int    `json:"outstandingBillsCount"`
	OutstandingPaise      int64  `json:"outstandingPaise"`
	AverageOrderPaise     int64  `json:"averageOrderPaise"`
}

func (app *App) GetDailyRevenueSummary(ctx context.Context, branchID int64, dateStr string) (*RevenueSummary, error) {
	branch, err := app.getBranchByID(ctx, branchID)
	if err != nil {
		return nil, err
	}

	loc, err := time.LoadLocation(branch.Timezone)
	if err != nil {
		loc = time.FixedZone("IST", 5*3600+30*60)
	}

	if strings.TrimSpace(dateStr) == "" {
		dateStr = time.Now().In(loc).Format("2006-01-02")
	}
	dayStartLocal, err := time.ParseInLocation("2006-01-02", dateStr, loc)
	if err != nil {
		return nil, newAppError(http.StatusBadRequest, ErrCodeValidation, "Date must be YYYY-MM-DD")
	}
	dayEndLocal := dayStartLocal.Add(24 * time.Hour)
	startUTC := dayStartLocal.UTC()
	endUTC := dayEndLocal.UTC()

	sum := &RevenueSummary{
		Date:     dateStr,
		Timezone: branch.Timezone,
	}

	if err := app.db.QueryRowContext(ctx, `
		SELECT
			COUNT(*) FILTER (WHERE status != 'CANCELLED'),
			COUNT(*) FILTER (WHERE status = 'CANCELLED')
		FROM orders
		WHERE branch_id = $1 AND created_at >= $2 AND created_at < $3
	`, branchID, startUTC, endUTC).Scan(&sum.TotalOrders, &sum.CancelledOrders); err != nil {
		return nil, wrapInternal("Failed to query order counts", err)
	}

	if err := app.db.QueryRowContext(ctx, `
		SELECT
			COUNT(*) FILTER (WHERE status IN ('PAID','REFUNDED')),
			COALESCE(SUM(subtotal_paise) FILTER (WHERE status IN ('PAID','REFUNDED')), 0),
			COALESCE(SUM(discount_paise) FILTER (WHERE status IN ('PAID','REFUNDED')), 0),
			COALESCE(SUM(tax_paise) FILTER (WHERE status IN ('PAID','REFUNDED')), 0),
			COALESCE(SUM(service_charge_paise) FILTER (WHERE status IN ('PAID','REFUNDED')), 0),
			COALESCE(SUM(grand_total_paise) FILTER (WHERE status IN ('PAID','REFUNDED')), 0),
			COALESCE(SUM(grand_total_paise) FILTER (WHERE status IN ('PAID','REFUNDED') AND paid_method != 'CASH'), 0),
			COALESCE(SUM(grand_total_paise) FILTER (WHERE status IN ('PAID','REFUNDED') AND paid_method = 'CASH'), 0),
			COUNT(*) FILTER (WHERE status IN ('GENERATED','AWAITING_CASH','PAYMENT_PENDING')),
			COALESCE(SUM(grand_total_paise) FILTER (WHERE status IN ('GENERATED','AWAITING_CASH','PAYMENT_PENDING')), 0)
		FROM bills
		WHERE branch_id = $1 AND created_at >= $2 AND created_at < $3
	`, branchID, startUTC, endUTC).Scan(
		&sum.PaidBillsCount,
		&sum.GrossSalesPaise,
		&sum.DiscountsPaise,
		&sum.TaxCollectedPaise,
		&sum.ServiceChargePaise,
		&sum.NetRevenuePaise,
		&sum.OnlineDemoTotalPaise,
		&sum.CashTotalPaise,
		&sum.OutstandingBillsCount,
		&sum.OutstandingPaise,
	); err != nil {
		return nil, wrapInternal("Failed to query bill revenue", err)
	}

	if err := app.db.QueryRowContext(ctx, `
		SELECT COALESCE(SUM(amount_paise), 0)
		FROM refunds
		WHERE branch_id = $1 AND created_at >= $2 AND created_at < $3
	`, branchID, startUTC, endUTC).Scan(&sum.RefundsPaise); err != nil {
		return nil, wrapInternal("Failed to query refunds", err)
	}

	sum.NetRevenuePaise = sum.NetRevenuePaise - sum.RefundsPaise
	if sum.PaidBillsCount > 0 {
		sum.AverageOrderPaise = sum.NetRevenuePaise / int64(sum.PaidBillsCount)
	}

	return sum, nil
}
