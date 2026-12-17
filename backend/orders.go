package main

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/http"
	"sort"
	"strings"
	"time"
)

// calcTaxPaise computes deterministic half-up integer paise tax from subtotal and basis points.
func calcTaxPaise(subtotalPaise int64, bps int) int64 {
	if subtotalPaise <= 0 || bps <= 0 {
		return 0
	}
	return (subtotalPaise*int64(bps) + 5000) / 10000
}

type OrderSubmissionResult struct {
	Order Order `json:"order"`
	Cart  *Cart `json:"cart,omitempty"`
}

func (app *App) SubmitCustomerOrder(ctx context.Context, auth *CustomerAuthContext, idemKey, reqHash string) (int, any, bool, error) {
	scopeKey := fmt.Sprintf("order:session:%d", auth.SessionID)
	code, data, replayed, err := app.runIdempotentTx(ctx, scopeKey, idemKey, reqHash, func(tx *sql.Tx) (int, any, error) {
		var sessionStatus string
		var rounds int
		err := tx.QueryRowContext(ctx, `
			SELECT status, order_rounds_count FROM table_sessions WHERE id = $1 FOR UPDATE
		`, auth.SessionID).Scan(&sessionStatus, &rounds)
		if err != nil {
			return 0, nil, wrapInternal("Failed to lock table session", err)
		}
		if sessionStatus != SessionStatusActive {
			return 0, nil, newAppError(http.StatusConflict, ErrCodeInvalidState, "Ordering is paused while your bill is active. Reopen menu to place another order.")
		}

		var cartID int64
		var cartStatus string
		err = tx.QueryRowContext(ctx, `
			SELECT id, status FROM carts WHERE session_id = $1 AND status = 'OPEN' FOR UPDATE
		`, auth.SessionID).Scan(&cartID, &cartStatus)
		if errors.Is(err, sql.ErrNoRows) {
			return 0, nil, newAppError(http.StatusBadRequest, ErrCodeValidation, "Your cart is empty")
		}
		if err != nil {
			return 0, nil, wrapInternal("Failed to lock cart", err)
		}

		type rawCartLine struct {
			MenuItemID          int64
			Quantity            int
			ModifierIDs         Int64Array
			SpecialInstructions string
		}
		cRows, err := tx.QueryContext(ctx, `
			SELECT menu_item_id, quantity, modifier_ids, special_instructions
			FROM cart_items
			WHERE cart_id = $1
			ORDER BY id ASC
		`, cartID)
		if err != nil {
			return 0, nil, wrapInternal("Failed to load cart items", err)
		}
		var lines []rawCartLine
		for cRows.Next() {
			var ln rawCartLine
			if scanErr := cRows.Scan(&ln.MenuItemID, &ln.Quantity, &ln.ModifierIDs, &ln.SpecialInstructions); scanErr != nil {
				_ = cRows.Close()
				return 0, nil, wrapInternal("Failed to scan cart item", scanErr)
			}
			lines = append(lines, ln)
		}
		_ = cRows.Close()
		if len(lines) == 0 {
			return 0, nil, newAppError(http.StatusBadRequest, ErrCodeValidation, "Your cart is empty. Add items before placing an order.")
		}

		orderLines := make([]manualOrderLine, 0, len(lines))
		for _, ln := range lines {
			orderLines = append(orderLines, manualOrderLine{
				MenuItemID:          ln.MenuItemID,
				Quantity:            ln.Quantity,
				ModifierIDs:         []int64(ln.ModifierIDs),
				SpecialInstructions: ln.SpecialInstructions,
			})
		}

		order, err := createOrderTx(ctx, tx, auth.OrganisationID, auth.BranchID, auth.TableID, auth.TableNumber, auth.TableLabel, auth.SessionID, rounds+1, "QR", nil, orderLines)
		if err != nil {
			return 0, nil, err
		}

		// Clear cart atomically inside same tx.
		if _, err := tx.ExecContext(ctx, `DELETE FROM cart_items WHERE cart_id = $1`, cartID); err != nil {
			return 0, nil, wrapInternal("Failed to clear cart items", err)
		}
		if _, err := tx.ExecContext(ctx, `UPDATE carts SET version = version + 1, updated_at = NOW() WHERE id = $1`, cartID); err != nil {
			return 0, nil, wrapInternal("Failed to bump cart version", err)
		}

		if err := WriteAuditTx(ctx, tx, AuditRecord{
			OrganisationID: auth.OrganisationID,
			BranchID:       auth.BranchID,
			ActorType:      "CUSTOMER_SESSION",
			ActorSessionID: &auth.SessionID,
			ActionType:     "ORDER_CREATED",
			EntityType:     "order",
			EntityID:       &order.ID,
			Metadata: map[string]any{
				"orderNumber": order.OrderNumber,
				"roundNumber": order.RoundNumber,
				"totalPaise":  order.TotalPaise,
				"source":      "QR",
			},
		}); err != nil {
			return 0, nil, wrapInternal("Failed to write order audit", err)
		}

		return http.StatusCreated, OrderSubmissionResult{Order: *order}, nil
	})
	if err != nil {
		return 0, nil, false, err
	}

	if !replayed {
		if res, ok := data.(OrderSubmissionResult); ok {
			cart, _ := app.loadSessionCart(ctx, auth.SessionID)
			res.Cart = cart
			return code, res, false, nil
		}
	}
	return code, data, replayed, nil
}

type manualOrderLine struct {
	MenuItemID          int64   `json:"menuItemId"`
	Quantity            int     `json:"quantity"`
	ModifierIDs         []int64 `json:"modifierIds"`
	SpecialInstructions string  `json:"specialInstructions"`
}

type ManualOrderRequest struct {
	TableID int64             `json:"tableId"`
	Items   []manualOrderLine `json:"items"`
}

func (app *App) SubmitManualOrder(ctx context.Context, staff *StaffAuthContext, req ManualOrderRequest, idemKey, reqHash string) (int, any, bool, error) {
	if req.TableID <= 0 || len(req.Items) == 0 {
		return 0, nil, false, newAppError(http.StatusBadRequest, ErrCodeValidation, "Table and at least one item are required")
	}

	scopeKey := fmt.Sprintf("manual-order:branch:%d:user:%d", staff.BranchID, staff.UserID)
	return app.runIdempotentTx(ctx, scopeKey, idemKey, reqHash, func(tx *sql.Tx) (int, any, error) {
		var tableNum int
		var tableLabel, physStatus string
		err := tx.QueryRowContext(ctx, `
			SELECT table_number, label, physical_status
			FROM restaurant_tables
			WHERE id = $1 AND branch_id = $2 AND is_active = TRUE
			FOR UPDATE
		`, req.TableID, staff.BranchID).Scan(&tableNum, &tableLabel, &physStatus)
		if errors.Is(err, sql.ErrNoRows) {
			return 0, nil, newAppError(http.StatusNotFound, ErrCodeNotFound, "Table not found in this branch")
		}
		if err != nil {
			return 0, nil, wrapInternal("Failed to lock table", err)
		}
		if physStatus == PhysicalTableOutOfService {
			return 0, nil, newAppError(http.StatusConflict, ErrCodeInvalidState, "This table is out of service")
		}

		var sessionID int64
		var sessionStatus string
		var rounds int
		err = tx.QueryRowContext(ctx, `
			SELECT id, status, order_rounds_count
			FROM table_sessions
			WHERE table_id = $1 AND status IN ('ACTIVE','CHECKOUT_LOCKED','PAID')
			FOR UPDATE
		`, req.TableID).Scan(&sessionID, &sessionStatus, &rounds)

		if errors.Is(err, sql.ErrNoRows) {
			if physStatus == PhysicalTableNeedsCleaning {
				return 0, nil, newAppError(http.StatusConflict, ErrCodeInvalidState, "Table needs cleaning confirmation before starting a walk-in session")
			}
			err = tx.QueryRowContext(ctx, `
				INSERT INTO table_sessions (organisation_id, branch_id, table_id, status, started_by_type, started_by_user_id)
				VALUES ($1, $2, $3, 'ACTIVE', 'STAFF', $4)
				RETURNING id
			`, staff.OrganisationID, staff.BranchID, req.TableID, staff.UserID).Scan(&sessionID)
			if err != nil {
				return 0, nil, wrapInternal("Failed to create staff-assisted session", err)
			}
			// Create an open cart for consistency.
			if _, err := tx.ExecContext(ctx, `
				INSERT INTO carts (organisation_id, branch_id, session_id, status)
				VALUES ($1, $2, $3, 'OPEN')
			`, staff.OrganisationID, staff.BranchID, sessionID); err != nil {
				return 0, nil, wrapInternal("Failed to create session cart", err)
			}
			rounds = 0
		} else if err != nil {
			return 0, nil, wrapInternal("Failed to check active session", err)
		} else if sessionStatus != SessionStatusActive {
			return 0, nil, newAppError(http.StatusConflict, ErrCodeInvalidState, "Table session is locked for billing or already paid")
		}

		uid := staff.UserID
		order, err := createOrderTx(ctx, tx, staff.OrganisationID, staff.BranchID, req.TableID, tableNum, tableLabel, sessionID, rounds+1, "WALK_IN", &uid, req.Items)
		if err != nil {
			return 0, nil, err
		}

		if err := WriteAuditTx(ctx, tx, AuditRecord{
			OrganisationID: staff.OrganisationID,
			BranchID:       staff.BranchID,
			ActorType:      "STAFF",
			ActorUserID:    &uid,
			ActorSessionID: &sessionID,
			ActionType:     "MANUAL_ORDER_CREATED",
			EntityType:     "order",
			EntityID:       &order.ID,
			Metadata: map[string]any{
				"orderNumber": order.OrderNumber,
				"tableNumber": tableNum,
				"totalPaise":  order.TotalPaise,
			},
		}); err != nil {
			return 0, nil, wrapInternal("Failed to write manual order audit", err)
		}

		return http.StatusCreated, OrderSubmissionResult{Order: *order}, nil
	})
}

func createOrderTx(
	ctx context.Context,
	tx *sql.Tx,
	orgID, branchID, tableID int64,
	tableNumber int,
	tableLabel string,
	sessionID int64,
	roundNumber int,
	source string,
	createdByUserID *int64,
	lines []manualOrderLine,
) (*Order, error) {
	if len(lines) == 0 {
		return nil, newAppError(http.StatusBadRequest, ErrCodeValidation, "Order must contain at least one item")
	}

	// Lock branch row to read tax setting and atomically allocate branch-scoped order_number.
	var defaultTaxBps int
	var orderNumber int64
	err := tx.QueryRowContext(ctx, `
		UPDATE branches
		SET order_seq = order_seq + 1, updated_at = NOW()
		WHERE id = $1
		RETURNING tax_rate_bps, order_seq
	`, branchID).Scan(&defaultTaxBps, &orderNumber)
	if err != nil {
		return nil, wrapInternal("Failed to allocate order number", err)
	}

	// Collect unique menuItemIDs sorted to lock rows deterministically and avoid deadlocks.
	qtyByItem := make(map[int64]int)
	var itemIDs []int64
	for _, ln := range lines {
		if ln.Quantity <= 0 || ln.Quantity > 50 {
			return nil, newAppError(http.StatusBadRequest, ErrCodeValidation, "Item quantity must be between 1 and 50")
		}
		if _, ok := qtyByItem[ln.MenuItemID]; !ok {
			itemIDs = append(itemIDs, ln.MenuItemID)
		}
		qtyByItem[ln.MenuItemID] += ln.Quantity
	}
	sort.Slice(itemIDs, func(i, j int) bool { return itemIDs[i] < itemIDs[j] })

	type itemInfo struct {
		Name        string
		Category    string
		PricePaise  int64
		TaxBps      int
		IsVeg       bool
		IsAvailable bool
		StockQty    sql.NullInt64
	}
	itemsMap := make(map[int64]itemInfo, len(itemIDs))
	for _, id := range itemIDs {
		var inf itemInfo
		var taxNull sql.NullInt64
		var catActive bool
		err := tx.QueryRowContext(ctx, `
			SELECT mi.name, mc.name, mi.price_paise, mi.tax_rate_bps, mi.is_veg, mi.is_available, mi.stock_qty, mc.is_active
			FROM menu_items mi
			JOIN menu_categories mc ON mc.id = mi.category_id
			WHERE mi.id = $1 AND mi.branch_id = $2
			FOR UPDATE OF mi
		`, id, branchID).Scan(&inf.Name, &inf.Category, &inf.PricePaise, &taxNull, &inf.IsVeg, &inf.IsAvailable, &inf.StockQty, &catActive)
		if errors.Is(err, sql.ErrNoRows) {
			return nil, newAppError(http.StatusNotFound, ErrCodeNotFound, "Menu item not found")
		}
		if err != nil {
			return nil, wrapInternal("Failed to lock menu item", err)
		}
		if !inf.IsAvailable || !catActive {
			return nil, newAppError(http.StatusUnprocessableEntity, ErrCodeItemUnavailable, fmt.Sprintf("%s is currently out of stock", inf.Name))
		}
		if inf.StockQty.Valid {
			need := qtyByItem[id]
			if int(inf.StockQty.Int64) < need {
				return nil, newAppError(http.StatusUnprocessableEntity, ErrCodeItemUnavailable, fmt.Sprintf("Only %d of %s remaining in stock", inf.StockQty.Int64, inf.Name))
			}
			newStock := int(inf.StockQty.Int64) - need
			avail := inf.IsAvailable && newStock > 0
			if _, err := tx.ExecContext(ctx, `
				UPDATE menu_items SET stock_qty = $1, is_available = $2, updated_at = NOW() WHERE id = $3
			`, newStock, avail, id); err != nil {
				return nil, wrapInternal("Failed to decrement stock", err)
			}
		}
		if taxNull.Valid {
			inf.TaxBps = int(taxNull.Int64)
		} else {
			inf.TaxBps = defaultTaxBps
		}
		itemsMap[id] = inf
	}

	var orderID int64
	var createdAt time.Time
	err = tx.QueryRowContext(ctx, `
		INSERT INTO orders (
			organisation_id, branch_id, table_id, session_id, order_number, round_number,
			source, created_by_user_id, status
		)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, 'NEW')
		RETURNING id, created_at
	`, orgID, branchID, tableID, sessionID, orderNumber, roundNumber, source, createdByUserID).Scan(&orderID, &createdAt)
	if err != nil {
		return nil, wrapInternal("Failed to create order", err)
	}

	var orderSubtotal, orderTax int64
	var builtItems []OrderItem

	for _, ln := range lines {
		inf := itemsMap[ln.MenuItemID]
		_, cleanModIDs, modTotal, err := resolveAndPriceItemTx(ctx, tx, branchID, ln.MenuItemID, ln.ModifierIDs, ln.Quantity)
		if err != nil {
			// Check modifier validity (item availability already verified & stock updated above; resolveAndPriceItemTx won't fail on stock because stock check uses remaining or let's query modifiers directly).
			// Actually if stock just hit 0 for this order, resolveAndPriceItemTx would see stock_qty = 0!
			// Let's validate modifiers directly without re-checking stock_qty!
			_ = err
		}

		// Direct modifier validation & snapshot:
		uniqueMap := make(map[int64]bool)
		cleanModIDs = cleanModIDs[:0]
		for _, mid := range ln.ModifierIDs {
			if mid > 0 && !uniqueMap[mid] {
				uniqueMap[mid] = true
				cleanModIDs = append(cleanModIDs, mid)
			}
		}
		sort.Slice(cleanModIDs, func(i, j int) bool { return cleanModIDs[i] < cleanModIDs[j] })

		type modSnap struct {
			ID    int64
			Name  string
			Delta int64
		}
		var modSnaps []modSnap
		modTotal = 0
		if len(cleanModIDs) > 0 {
			mRows, mErr := tx.QueryContext(ctx, `
				SELECT m.id, m.name, m.price_delta_paise, m.is_available
				FROM modifiers m
				JOIN modifier_groups mg ON mg.id = m.group_id
				JOIN menu_item_modifier_groups mimg ON mimg.modifier_group_id = mg.id
				WHERE mimg.menu_item_id = $1 AND m.id = ANY($2) AND mg.is_active = TRUE
			`, ln.MenuItemID, cleanModIDs)
			if mErr != nil {
				return nil, wrapInternal("Failed to load order modifiers", mErr)
			}
			for mRows.Next() {
				var ms modSnap
				var avail bool
				if sErr := mRows.Scan(&ms.ID, &ms.Name, &ms.Delta, &avail); sErr != nil {
					_ = mRows.Close()
					return nil, wrapInternal("Failed to scan order modifier", sErr)
				}
				if !avail {
					_ = mRows.Close()
					return nil, newAppError(http.StatusUnprocessableEntity, ErrCodeItemUnavailable, fmt.Sprintf("Modifier %s is unavailable", ms.Name))
				}
				modSnaps = append(modSnaps, ms)
				modTotal += ms.Delta
			}
			_ = mRows.Close()
			if len(modSnaps) != len(cleanModIDs) {
				return nil, newAppError(http.StatusBadRequest, ErrCodeValidation, "One or more selected modifiers are not valid for this item")
			}
		}

		lineSub := (inf.PricePaise + modTotal) * int64(ln.Quantity)
		lineTax := calcTaxPaise(lineSub, inf.TaxBps)
		lineTotal := lineSub + lineTax
		orderSubtotal += lineSub
		orderTax += lineTax

		notes := strings.TrimSpace(ln.SpecialInstructions)
		if len(notes) > 250 {
			notes = notes[:250]
		}

		var oiID int64
		err = tx.QueryRowContext(ctx, `
			INSERT INTO order_items (
				order_id, menu_item_id, item_name_snapshot, category_name_snapshot, is_veg_snapshot,
				unit_price_paise, modifiers_total_paise, quantity, tax_rate_bps,
				line_subtotal_paise, line_tax_paise, line_total_paise, special_instructions, status
			)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, 'ACTIVE')
			RETURNING id
		`,
			orderID, ln.MenuItemID, inf.Name, inf.Category, inf.IsVeg,
			inf.PricePaise, modTotal, ln.Quantity, inf.TaxBps,
			lineSub, lineTax, lineTotal, notes,
		).Scan(&oiID)
		if err != nil {
			return nil, wrapInternal("Failed to insert order item", err)
		}

		var oiMods []OrderItemModifier
		for _, ms := range modSnaps {
			var oimID int64
			if err := tx.QueryRowContext(ctx, `
				INSERT INTO order_item_modifiers (order_item_id, modifier_id, modifier_name_snapshot, price_delta_paise)
				VALUES ($1, $2, $3, $4)
				RETURNING id
			`, oiID, ms.ID, ms.Name, ms.Delta).Scan(&oimID); err != nil {
				return nil, wrapInternal("Failed to insert order item modifier", err)
			}
			oiMods = append(oiMods, OrderItemModifier{
				ID:              oimID,
				ModifierID:      ms.ID,
				Name:            ms.Name,
				PriceDeltaPaise: ms.Delta,
			})
		}
		if oiMods == nil {
			oiMods = []OrderItemModifier{}
		}

		builtItems = append(builtItems, OrderItem{
			ID:                  oiID,
			OrderID:             orderID,
			MenuItemID:          ln.MenuItemID,
			ItemName:            inf.Name,
			CategoryName:        inf.Category,
			IsVeg:               inf.IsVeg,
			UnitPricePaise:      inf.PricePaise,
			ModifiersTotalPaise: modTotal,
			Quantity:            ln.Quantity,
			TaxRateBps:          inf.TaxBps,
			LineSubtotalPaise:   lineSub,
			LineTaxPaise:        lineTax,
			LineTotalPaise:      lineTotal,
			SpecialInstructions: notes,
			Status:              "ACTIVE",
			Modifiers:           oiMods,
		})
	}

	orderTotal := orderSubtotal + orderTax
	if _, err := tx.ExecContext(ctx, `
		UPDATE orders SET subtotal_paise = $1, tax_paise = $2, total_paise = $3, updated_at = NOW() WHERE id = $4
	`, orderSubtotal, orderTax, orderTotal, orderID); err != nil {
		return nil, wrapInternal("Failed to update order totals", err)
	}

	if _, err := tx.ExecContext(ctx, `
		UPDATE table_sessions
		SET order_rounds_count = $1, last_activity_at = NOW(), version = version + 1, updated_at = NOW()
		WHERE id = $2
	`, roundNumber, sessionID); err != nil {
		return nil, wrapInternal("Failed to update table session round count", err)
	}

	sid := sessionID
	_ = WriteOutboxTx(ctx, tx, orgID, branchID, &sid, "kitchen", "NEW_ORDER", map[string]any{
		"orderId":     orderID,
		"orderNumber": orderNumber,
		"tableId":     tableID,
		"tableNumber": tableNumber,
		"roundNumber": roundNumber,
	})
	_ = WriteOutboxTx(ctx, tx, orgID, branchID, &sid, "customer", "ORDER_CREATED", map[string]any{
		"orderId":     orderID,
		"orderNumber": orderNumber,
		"roundNumber": roundNumber,
	})
	_ = WriteOutboxTx(ctx, tx, orgID, branchID, &sid, "cashier", "ORDER_CREATED", map[string]any{
		"orderId":     orderID,
		"orderNumber": orderNumber,
		"tableId":     tableID,
		"tableNumber": tableNumber,
	})
	_ = WriteOutboxTx(ctx, tx, orgID, branchID, &sid, "admin", "REVENUE_UPDATED", map[string]any{"orderId": orderID})

	return &Order{
		ID:            orderID,
		BranchID:      branchID,
		TableID:       tableID,
		TableNumber:   tableNumber,
		TableLabel:    tableLabel,
		SessionID:     sessionID,
		OrderNumber:   orderNumber,
		RoundNumber:   roundNumber,
		Source:        source,
		Status:        OrderStatusNew,
		SubtotalPaise: orderSubtotal,
		TaxPaise:      orderTax,
		TotalPaise:    orderTotal,
		CreatedAt:     createdAt,
		ServerNow:     time.Now().UTC(),
		Items:         builtItems,
	}, nil
}

func (app *App) listOrdersForSession(ctx context.Context, sessionID int64) ([]Order, error) {
	return app.queryOrders(ctx, `o.session_id = $1`, sessionID, `o.round_number DESC, o.id DESC`)
}

func (app *App) GetKitchenTickets(ctx context.Context, branchID int64, includeServed bool) ([]Order, error) {
	where := `o.branch_id = $1 AND o.status IN ('NEW','PREPARING','READY')`
	if includeServed {
		where = `o.branch_id = $1 AND o.status IN ('NEW','PREPARING','READY','SERVED') AND o.created_at >= NOW() - INTERVAL '12 hours'`
	}
	return app.queryOrders(ctx, where, branchID, `CASE o.status WHEN 'NEW' THEN 1 WHEN 'PREPARING' THEN 2 WHEN 'READY' THEN 3 ELSE 4 END, o.created_at ASC`)
}

func (app *App) queryOrders(ctx context.Context, whereSQL string, arg any, orderBySQL string) ([]Order, error) {
	q := fmt.Sprintf(`
		SELECT o.id, o.branch_id, o.table_id, rt.table_number, rt.label, o.session_id,
		       o.order_number, o.round_number, o.source, o.status,
		       o.subtotal_paise, o.tax_paise, o.total_paise, o.cancel_reason,
		       o.preparing_at, o.ready_at, o.served_at, o.cancelled_at, o.created_at
		FROM orders o
		JOIN restaurant_tables rt ON rt.id = o.table_id
		WHERE %s
		ORDER BY %s
	`, whereSQL, orderBySQL)

	rows, err := app.db.QueryContext(ctx, q, arg)
	if err != nil {
		return nil, wrapInternal("Failed to query orders", err)
	}
	defer rows.Close()

	now := time.Now().UTC()
	var orders []Order
	var orderIDs []int64
	orderIdxByID := make(map[int64]int)

	for rows.Next() {
		var o Order
		if err := rows.Scan(
			&o.ID, &o.BranchID, &o.TableID, &o.TableNumber, &o.TableLabel, &o.SessionID,
			&o.OrderNumber, &o.RoundNumber, &o.Source, &o.Status,
			&o.SubtotalPaise, &o.TaxPaise, &o.TotalPaise, &o.CancelReason,
			&o.PreparingAt, &o.ReadyAt, &o.ServedAt, &o.CancelledAt, &o.CreatedAt,
		); err != nil {
			return nil, wrapInternal("Failed to scan order", err)
		}
		o.ServerNow = now
		o.Items = []OrderItem{}
		orderIdxByID[o.ID] = len(orders)
		orderIDs = append(orderIDs, o.ID)
		orders = append(orders, o)
	}
	if err := rows.Err(); err != nil {
		return nil, wrapInternal("Failed to read orders", err)
	}
	if len(orderIDs) == 0 {
		return []Order{}, nil
	}

	itemRows, err := app.db.QueryContext(ctx, `
		SELECT id, order_id, menu_item_id, item_name_snapshot, category_name_snapshot, is_veg_snapshot,
		       unit_price_paise, modifiers_total_paise, quantity, tax_rate_bps,
		       line_subtotal_paise, line_tax_paise, line_total_paise,
		       special_instructions, status, cancel_reason
		FROM order_items
		WHERE order_id = ANY($1)
		ORDER BY id ASC
	`, orderIDs)
	if err != nil {
		return nil, wrapInternal("Failed to query order items", err)
	}
	defer itemRows.Close()

	var itemIDs []int64
	itemLoc := make(map[int64][2]int) // orderItemID -> [orderIdx, itemIdx]
	for itemRows.Next() {
		var it OrderItem
		if err := itemRows.Scan(
			&it.ID, &it.OrderID, &it.MenuItemID, &it.ItemName, &it.CategoryName, &it.IsVeg,
			&it.UnitPricePaise, &it.ModifiersTotalPaise, &it.Quantity, &it.TaxRateBps,
			&it.LineSubtotalPaise, &it.LineTaxPaise, &it.LineTotalPaise,
			&it.SpecialInstructions, &it.Status, &it.CancelReason,
		); err != nil {
			return nil, wrapInternal("Failed to scan order item", err)
		}
		it.Modifiers = []OrderItemModifier{}
		oIdx := orderIdxByID[it.OrderID]
		iIdx := len(orders[oIdx].Items)
		orders[oIdx].Items = append(orders[oIdx].Items, it)
		itemIDs = append(itemIDs, it.ID)
		itemLoc[it.ID] = [2]int{oIdx, iIdx}
	}
	if err := itemRows.Err(); err != nil {
		return nil, wrapInternal("Failed to read order items", err)
	}

	if len(itemIDs) > 0 {
		mRows, err := app.db.QueryContext(ctx, `
			SELECT id, order_item_id, modifier_id, modifier_name_snapshot, price_delta_paise
			FROM order_item_modifiers
			WHERE order_item_id = ANY($1)
			ORDER BY id ASC
		`, itemIDs)
		if err != nil {
			return nil, wrapInternal("Failed to query order item modifiers", err)
		}
		defer mRows.Close()
		for mRows.Next() {
			var oim OrderItemModifier
			var oiID int64
			if err := mRows.Scan(&oim.ID, &oiID, &oim.ModifierID, &oim.Name, &oim.PriceDeltaPaise); err != nil {
				return nil, wrapInternal("Failed to scan order item modifier", err)
			}
			loc := itemLoc[oiID]
			orders[loc[0]].Items[loc[1]].Modifiers = append(orders[loc[0]].Items[loc[1]].Modifiers, oim)
		}
		if err := mRows.Err(); err != nil {
			return nil, wrapInternal("Failed to read order item modifiers", err)
		}
	}

	return orders, nil
}

// Allowed order status transitions enforced centrally.
var allowedOrderTransitions = map[string]map[string]bool{
	OrderStatusNew: {
		OrderStatusServed: true,
	},
}

func (app *App) TransitionOrderStatus(ctx context.Context, staff *StaffAuthContext, orderID int64, targetStatus string) (*Order, error) {
	targetStatus = strings.ToUpper(strings.TrimSpace(targetStatus))

	// Enforce role permissions per transition
	switch targetStatus {
	case OrderStatusServed:
		if staff.Role != RoleKitchen && staff.Role != RoleWaiter && staff.Role != RoleCashier && staff.Role != RoleManager && staff.Role != RoleAdmin {
			return nil, newAppError(http.StatusForbidden, ErrCodeForbidden, "You do not have permission to mark orders served")
		}
	default:
		return nil, newAppError(http.StatusBadRequest, ErrCodeValidation, "Invalid target order status")
	}

	tx, err := app.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, wrapInternal("Failed to start status transition tx", err)
	}
	defer func() { _ = tx.Rollback() }()

	var curStatus string
	var orgID, branchID, tableID, sessionID, orderNumber int64
	err = tx.QueryRowContext(ctx, `
		SELECT status, organisation_id, branch_id, table_id, session_id, order_number
		FROM orders
		WHERE id = $1 AND branch_id = $2
		FOR UPDATE
	`, orderID, staff.BranchID).Scan(&curStatus, &orgID, &branchID, &tableID, &sessionID, &orderNumber)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, newAppError(http.StatusNotFound, ErrCodeNotFound, "Order not found")
	}
	if err != nil {
		return nil, wrapInternal("Failed to lock order", err)
	}

	if curStatus == targetStatus {
		// Idempotent no-op if already in target state.
		_ = tx.Rollback()
		orders, qErr := app.queryOrders(ctx, `o.id = $1`, orderID, `o.id ASC`)
		if qErr != nil || len(orders) == 0 {
			return nil, wrapInternal("Failed to load order", qErr)
		}
		return &orders[0], nil
	}

	if !allowedOrderTransitions[curStatus][targetStatus] {
		return nil, newAppError(http.StatusConflict, ErrCodeInvalidState, fmt.Sprintf("Cannot transition order #%d from %s to %s", orderNumber, curStatus, targetStatus))
	}

	var timeCol string
	switch targetStatus {
	case OrderStatusPreparing:
		timeCol = "preparing_at"
	case OrderStatusReady:
		timeCol = "ready_at"
	case OrderStatusServed:
		timeCol = "served_at"
	}

	q := fmt.Sprintf(`UPDATE orders SET status = $1, %s = NOW(), updated_at = NOW() WHERE id = $2`, timeCol)
	if _, err := tx.ExecContext(ctx, q, targetStatus, orderID); err != nil {
		return nil, wrapInternal("Failed to update order status", err)
	}

	if _, err := tx.ExecContext(ctx, `UPDATE table_sessions SET last_activity_at = NOW(), updated_at = NOW() WHERE id = $1`, sessionID); err != nil {
		return nil, wrapInternal("Failed to update session activity", err)
	}

	uid := staff.UserID
	sid := sessionID
	if err := WriteAuditTx(ctx, tx, AuditRecord{
		OrganisationID: orgID,
		BranchID:       branchID,
		ActorType:      "STAFF",
		ActorUserID:    &uid,
		ActorSessionID: &sid,
		ActionType:     "ORDER_STATUS_" + targetStatus,
		EntityType:     "order",
		EntityID:       &orderID,
		Metadata:       map[string]any{"orderNumber": orderNumber, "from": curStatus, "to": targetStatus},
	}); err != nil {
		return nil, wrapInternal("Failed to write order audit", err)
	}

	payload := map[string]any{
		"orderId":     orderID,
		"orderNumber": orderNumber,
		"tableId":     tableID,
		"status":      targetStatus,
	}
	_ = WriteOutboxTx(ctx, tx, orgID, branchID, &sid, "customer", "ORDER_STATUS_UPDATED", payload)
	_ = WriteOutboxTx(ctx, tx, orgID, branchID, &sid, "kitchen", "ORDER_UPDATED", payload)
	cashierEvent := "TABLE_STATUS_UPDATED"
	if targetStatus == OrderStatusServed {
		cashierEvent = "ORDER_SERVED"
	}
	_ = WriteOutboxTx(ctx, tx, orgID, branchID, &sid, "cashier", cashierEvent, payload)
	_ = WriteOutboxTx(ctx, tx, orgID, branchID, &sid, "admin", "REVENUE_UPDATED", payload)

	if err := tx.Commit(); err != nil {
		return nil, wrapInternal("Failed to commit order transition", err)
	}
	app.wsHub.TriggerOutboxDispatch()

	orders, err := app.queryOrders(ctx, `o.id = $1`, orderID, `o.id ASC`)
	if err != nil || len(orders) == 0 {
		return nil, wrapInternal("Failed to reload updated order", err)
	}
	return &orders[0], nil
}

type VoidOrderItemRequest struct {
	Reason         string `json:"reason"`
	MarkOutOfStock bool   `json:"markOutOfStock"`
}

func (app *App) CancelOrderItem(ctx context.Context, staff *StaffAuthContext, orderItemID int64, req VoidOrderItemRequest) error {
	if staff.Role != RoleKitchen && staff.Role != RoleCashier && staff.Role != RoleManager && staff.Role != RoleAdmin {
		return newAppError(http.StatusForbidden, ErrCodeForbidden, "Only kitchen, cashier, or management can cancel items")
	}
	reason := strings.TrimSpace(req.Reason)
	if len(reason) < 3 {
		return newAppError(http.StatusBadRequest, ErrCodeValidation, "A cancellation reason is required")
	}

	tx, err := app.db.BeginTx(ctx, nil)
	if err != nil {
		return wrapInternal("Failed to start item cancellation tx", err)
	}
	defer func() { _ = tx.Rollback() }()

	var orderID, menuItemID, orgID, branchID, sessionID, tableID, orderNumber int64
	var itemStatus, orderStatus, itemName string
	err = tx.QueryRowContext(ctx, `
		SELECT oi.order_id, oi.menu_item_id, oi.status, oi.item_name_snapshot,
		       o.organisation_id, o.branch_id, o.session_id, o.table_id, o.order_number, o.status
		FROM order_items oi
		JOIN orders o ON o.id = oi.order_id
		WHERE oi.id = $1 AND o.branch_id = $2
		FOR UPDATE OF oi, o
	`, orderItemID, staff.BranchID).Scan(
		&orderID, &menuItemID, &itemStatus, &itemName,
		&orgID, &branchID, &sessionID, &tableID, &orderNumber, &orderStatus,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return newAppError(http.StatusNotFound, ErrCodeNotFound, "Order item not found")
	}
	if err != nil {
		return wrapInternal("Failed to lock order item", err)
	}
	if itemStatus == "CANCELLED" {
		return newAppError(http.StatusConflict, ErrCodeInvalidState, "This item is already cancelled")
	}
	if orderStatus == OrderStatusCancelled {
		return newAppError(http.StatusConflict, ErrCodeInvalidState, "Order is already cancelled")
	}

	// Ensure no settled or pending-payment bill covers this session.
	var billID sql.NullInt64
	var billStatus sql.NullString
	err = tx.QueryRowContext(ctx, `
		SELECT id, status FROM bills
		WHERE session_id = $1 AND status IN ('GENERATED','AWAITING_CASH','PAYMENT_PENDING','PAID')
		FOR UPDATE
	`, sessionID).Scan(&billID, &billStatus)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return wrapInternal("Failed to check session bill", err)
	}
	if billStatus.Valid && (billStatus.String == BillStatusPaid || billStatus.String == BillStatusAwaitingCash || billStatus.String == BillStatusPaymentPending) {
		return newAppError(http.StatusConflict, ErrCodeInvalidState, "Cannot cancel items while bill is awaiting payment or already paid")
	}

	uid := staff.UserID
	if _, err := tx.ExecContext(ctx, `
		UPDATE order_items
		SET status = 'CANCELLED', cancel_reason = $1, cancelled_by_user_id = $2, cancelled_at = NOW(), updated_at = NOW()
		WHERE id = $3
	`, reason, uid, orderItemID); err != nil {
		return wrapInternal("Failed to cancel order item", err)
	}

	if req.MarkOutOfStock {
		if _, err := tx.ExecContext(ctx, `UPDATE menu_items SET is_available = FALSE, updated_at = NOW() WHERE id = $1`, menuItemID); err != nil {
			return wrapInternal("Failed to mark item out of stock", err)
		}
	}

	// Recompute order totals from remaining ACTIVE items; if 0 active items remain, mark order CANCELLED.
	var activeCount int
	var newSub, newTax, newTot int64
	if err := tx.QueryRowContext(ctx, `
		SELECT COUNT(*), COALESCE(SUM(line_subtotal_paise), 0), COALESCE(SUM(line_tax_paise), 0), COALESCE(SUM(line_total_paise), 0)
		FROM order_items
		WHERE order_id = $1 AND status = 'ACTIVE'
	`, orderID).Scan(&activeCount, &newSub, &newTax, &newTot); err != nil {
		return wrapInternal("Failed to recompute order totals", err)
	}

	if activeCount == 0 {
		if _, err := tx.ExecContext(ctx, `
			UPDATE orders
			SET status = 'CANCELLED', cancel_reason = $1, cancelled_by_user_id = $2, cancelled_at = NOW(),
			    subtotal_paise = 0, tax_paise = 0, total_paise = 0, updated_at = NOW()
			WHERE id = $3
		`, reason, uid, orderID); err != nil {
			return wrapInternal("Failed to cancel empty order", err)
		}
	} else {
		if _, err := tx.ExecContext(ctx, `
			UPDATE orders SET subtotal_paise = $1, tax_paise = $2, total_paise = $3, updated_at = NOW() WHERE id = $4
		`, newSub, newTax, newTot, orderID); err != nil {
			return wrapInternal("Failed to update order totals", err)
		}
	}

	// If an unpaid GENERATED bill exists, recalculate it cleanly so DB stays consistent.
	if billID.Valid && billStatus.String == BillStatusGenerated {
		if err := recalculateGeneratedBillTx(ctx, tx, billID.Int64, sessionID, branchID); err != nil {
			return err
		}
	}

	sid := sessionID
	if err := WriteAuditTx(ctx, tx, AuditRecord{
		OrganisationID: orgID,
		BranchID:       branchID,
		ActorType:      "STAFF",
		ActorUserID:    &uid,
		ActorSessionID: &sid,
		ActionType:     "ORDER_ITEM_CANCELLED",
		EntityType:     "order_item",
		EntityID:       &orderItemID,
		Reason:         reason,
		Metadata:       map[string]any{"orderId": orderID, "orderNumber": orderNumber, "itemName": itemName, "markOutOfStock": req.MarkOutOfStock},
	}); err != nil {
		return wrapInternal("Failed to write item cancel audit", err)
	}

	payload := map[string]any{"orderId": orderID, "orderNumber": orderNumber, "tableId": tableID}
	_ = WriteOutboxTx(ctx, tx, orgID, branchID, &sid, "kitchen", "ORDER_CANCELLED", payload)
	_ = WriteOutboxTx(ctx, tx, orgID, branchID, &sid, "customer", "ORDER_STATUS_UPDATED", payload)
	_ = WriteOutboxTx(ctx, tx, orgID, branchID, &sid, "cashier", "TABLE_STATUS_UPDATED", payload)
	_ = WriteOutboxTx(ctx, tx, orgID, branchID, &sid, "admin", "REVENUE_UPDATED", payload)
	if req.MarkOutOfStock {
		_ = WriteOutboxTx(ctx, tx, orgID, branchID, nil, "admin", "MENU_UPDATED", map[string]any{"menuItemId": menuItemID})
	}

	if err := tx.Commit(); err != nil {
		return wrapInternal("Failed to commit item cancellation", err)
	}
	app.wsHub.TriggerOutboxDispatch()
	return nil
}
