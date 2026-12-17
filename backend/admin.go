package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"strings"
	"time"
)

var slugRegex = regexp.MustCompile(`[^a-z0-9]+`)

func makeSlug(s string) string {
	low := strings.ToLower(strings.TrimSpace(s))
	slug := strings.Trim(slugRegex.ReplaceAllString(low, "-"), "-")
	if slug == "" {
		return "item"
	}
	return slug
}

type TableDetailPayload struct {
	Summary FloorTableSummary `json:"summary"`
	Orders  []Order           `json:"orders"`
	Bill    *Bill             `json:"bill,omitempty"`
}

func (app *App) GetTableDetailsForStaff(ctx context.Context, staff *StaffAuthContext, tableID int64) (*TableDetailPayload, error) {
	floor, err := app.GetFloorStatus(ctx, staff.BranchID)
	if err != nil {
		return nil, err
	}
	var target *FloorTableSummary
	for i := range floor {
		if floor[i].Table.ID == tableID {
			target = &floor[i]
			break
		}
	}
	if target == nil {
		return nil, newAppError(http.StatusNotFound, ErrCodeNotFound, "Table not found in this branch")
	}

	out := &TableDetailPayload{
		Summary: *target,
		Orders:  []Order{},
	}
	if target.Session != nil {
		orders, err := app.listOrdersForSession(ctx, target.Session.ID)
		if err != nil {
			return nil, err
		}
		out.Orders = orders
		bill, err := app.getActiveOrPaidBillForSession(ctx, target.Session.ID)
		if err != nil {
			return nil, err
		}
		out.Bill = bill
	}
	return out, nil
}

type CategoryRequest struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	SortOrder   int    `json:"sortOrder"`
	IsActive    *bool  `json:"isActive"`
}

func (app *App) CreateCategory(ctx context.Context, staff *StaffAuthContext, req CategoryRequest) (*MenuCategory, error) {
	if staff.Role != RoleAdmin && staff.Role != RoleManager {
		return nil, newAppError(http.StatusForbidden, ErrCodeForbidden, "Only Admin or Manager can manage categories")
	}
	name := strings.TrimSpace(req.Name)
	if name == "" {
		return nil, newAppError(http.StatusBadRequest, ErrCodeValidation, "Category name is required")
	}
	slug := makeSlug(name)
	active := true
	if req.IsActive != nil {
		active = *req.IsActive
	}

	tx, err := app.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, wrapInternal("Failed to start category tx", err)
	}
	defer func() { _ = tx.Rollback() }()

	var cat MenuCategory
	err = tx.QueryRowContext(ctx, `
		INSERT INTO menu_categories (organisation_id, branch_id, name, slug, description, sort_order, is_active)
		VALUES ($1, $2, $3, $4, $5, $6, $7)
		RETURNING id, branch_id, name, slug, description, sort_order, is_active
	`, staff.OrganisationID, staff.BranchID, name, slug, strings.TrimSpace(req.Description), req.SortOrder, active).Scan(
		&cat.ID, &cat.BranchID, &cat.Name, &cat.Slug, &cat.Description, &cat.SortOrder, &cat.IsActive,
	)
	if err != nil {
		return nil, newAppError(http.StatusConflict, ErrCodeConflict, "Category with this name already exists")
	}

	uid := staff.UserID
	_ = WriteAuditTx(ctx, tx, AuditRecord{
		OrganisationID: staff.OrganisationID,
		BranchID:       staff.BranchID,
		ActorType:      "STAFF",
		ActorUserID:    &uid,
		ActionType:     "CATEGORY_CREATED",
		EntityType:     "menu_category",
		EntityID:       &cat.ID,
		Metadata:       map[string]any{"name": cat.Name},
	})
	_ = WriteOutboxTx(ctx, tx, staff.OrganisationID, staff.BranchID, nil, "admin", "MENU_UPDATED", map[string]any{"categoryId": cat.ID})

	if err := tx.Commit(); err != nil {
		return nil, wrapInternal("Failed to commit category", err)
	}
	app.wsHub.TriggerOutboxDispatch()
	return &cat, nil
}

func (app *App) UpdateCategory(ctx context.Context, staff *StaffAuthContext, catID int64, req CategoryRequest) (*MenuCategory, error) {
	if staff.Role != RoleAdmin && staff.Role != RoleManager {
		return nil, newAppError(http.StatusForbidden, ErrCodeForbidden, "Only Admin or Manager can manage categories")
	}

	tx, err := app.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, wrapInternal("Failed to start update category tx", err)
	}
	defer func() { _ = tx.Rollback() }()

	var cur MenuCategory
	err = tx.QueryRowContext(ctx, `
		SELECT id, branch_id, name, slug, description, sort_order, is_active
		FROM menu_categories
		WHERE id = $1 AND branch_id = $2
		FOR UPDATE
	`, catID, staff.BranchID).Scan(&cur.ID, &cur.BranchID, &cur.Name, &cur.Slug, &cur.Description, &cur.SortOrder, &cur.IsActive)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, newAppError(http.StatusNotFound, ErrCodeNotFound, "Category not found")
	}
	if err != nil {
		return nil, wrapInternal("Failed to lock category", err)
	}

	if strings.TrimSpace(req.Name) != "" {
		cur.Name = strings.TrimSpace(req.Name)
	}
	if req.Description != "" {
		cur.Description = strings.TrimSpace(req.Description)
	}
	if req.SortOrder != 0 {
		cur.SortOrder = req.SortOrder
	}
	if req.IsActive != nil {
		cur.IsActive = *req.IsActive
	}

	if _, err := tx.ExecContext(ctx, `
		UPDATE menu_categories
		SET name = $1, description = $2, sort_order = $3, is_active = $4, updated_at = NOW()
		WHERE id = $5
	`, cur.Name, cur.Description, cur.SortOrder, cur.IsActive, cur.ID); err != nil {
		return nil, wrapInternal("Failed to update category", err)
	}

	uid := staff.UserID
	_ = WriteAuditTx(ctx, tx, AuditRecord{
		OrganisationID: staff.OrganisationID,
		BranchID:       staff.BranchID,
		ActorType:      "STAFF",
		ActorUserID:    &uid,
		ActionType:     "CATEGORY_UPDATED",
		EntityType:     "menu_category",
		EntityID:       &cur.ID,
		Metadata:       map[string]any{"name": cur.Name, "isActive": cur.IsActive},
	})
	_ = WriteOutboxTx(ctx, tx, staff.OrganisationID, staff.BranchID, nil, "admin", "MENU_UPDATED", map[string]any{"categoryId": cur.ID})

	if err := tx.Commit(); err != nil {
		return nil, wrapInternal("Failed to commit category update", err)
	}
	app.wsHub.TriggerOutboxDispatch()
	return &cur, nil
}

type MenuItemRequest struct {
	CategoryID       int64   `json:"categoryId"`
	Name             string  `json:"name"`
	Description      string  `json:"description"`
	PricePaise       int64   `json:"pricePaise"`
	TaxRateBps       *int    `json:"taxRateBps"`
	PrepTimeMinutes  int     `json:"prepTimeMinutes"`
	IsVeg            *bool   `json:"isVeg"`
	IsAvailable      *bool   `json:"isAvailable"`
	StockQty         *int    `json:"stockQty"`
	ClearStockLimit  bool    `json:"clearStockLimit"`
	ImageURL         string  `json:"imageUrl"`
	SortOrder        int     `json:"sortOrder"`
	ModifierGroupIDs []int64 `json:"modifierGroupIds"`
}

func (app *App) CreateMenuItem(ctx context.Context, staff *StaffAuthContext, req MenuItemRequest) (*MenuItem, error) {
	if staff.Role != RoleAdmin && staff.Role != RoleManager {
		return nil, newAppError(http.StatusForbidden, ErrCodeForbidden, "Only Admin or Manager can create menu items")
	}
	name := strings.TrimSpace(req.Name)
	if name == "" || req.CategoryID <= 0 || req.PricePaise < 0 {
		return nil, newAppError(http.StatusBadRequest, ErrCodeValidation, "Name, category, and non-negative price are required")
	}
	prep := req.PrepTimeMinutes
	if prep <= 0 {
		prep = 8
	}
	isVeg := true
	if req.IsVeg != nil {
		isVeg = *req.IsVeg
	}
	isAvail := true
	if req.IsAvailable != nil {
		isAvail = *req.IsAvailable
	}

	tx, err := app.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, wrapInternal("Failed to start create item tx", err)
	}
	defer func() { _ = tx.Rollback() }()

	var catExists bool
	if err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM menu_categories WHERE id = $1 AND branch_id = $2)`, req.CategoryID, staff.BranchID).Scan(&catExists); err != nil || !catExists {
		return nil, newAppError(http.StatusBadRequest, ErrCodeValidation, "Selected category does not belong to this branch")
	}

	slug := makeSlug(name)
	var itemID int64
	err = tx.QueryRowContext(ctx, `
		INSERT INTO menu_items (
			organisation_id, branch_id, category_id, name, slug, description,
			price_paise, tax_rate_bps, prep_time_minutes, is_veg, is_available,
			stock_qty, image_url, sort_order
		)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14)
		RETURNING id
	`, staff.OrganisationID, staff.BranchID, req.CategoryID, name, slug, strings.TrimSpace(req.Description),
		req.PricePaise, req.TaxRateBps, prep, isVeg, isAvail, req.StockQty, strings.TrimSpace(req.ImageURL), req.SortOrder).Scan(&itemID)
	if err != nil {
		return nil, newAppError(http.StatusConflict, ErrCodeConflict, "A menu item with a similar name already exists")
	}

	for _, gid := range req.ModifierGroupIDs {
		_, _ = tx.ExecContext(ctx, `
			INSERT INTO menu_item_modifier_groups (menu_item_id, modifier_group_id)
			SELECT $1, id FROM modifier_groups WHERE id = $2 AND branch_id = $3
			ON CONFLICT DO NOTHING
		`, itemID, gid, staff.BranchID)
	}

	uid := staff.UserID
	_ = WriteAuditTx(ctx, tx, AuditRecord{
		OrganisationID: staff.OrganisationID,
		BranchID:       staff.BranchID,
		ActorType:      "STAFF",
		ActorUserID:    &uid,
		ActionType:     "MENU_ITEM_CREATED",
		EntityType:     "menu_item",
		EntityID:       &itemID,
		Metadata:       map[string]any{"name": name, "pricePaise": req.PricePaise},
	})
	_ = WriteOutboxTx(ctx, tx, staff.OrganisationID, staff.BranchID, nil, "admin", "MENU_UPDATED", map[string]any{"menuItemId": itemID})

	if err := tx.Commit(); err != nil {
		return nil, wrapInternal("Failed to commit menu item", err)
	}
	app.wsHub.TriggerOutboxDispatch()

	menu, err := app.GetBranchMenu(ctx, staff.BranchID, true)
	if err != nil {
		return nil, err
	}
	for i := range menu.Items {
		if menu.Items[i].ID == itemID {
			return &menu.Items[i], nil
		}
	}
	return nil, wrapInternal("Created item missing from reload", nil)
}

func (app *App) UpdateMenuItem(ctx context.Context, staff *StaffAuthContext, itemID int64, req MenuItemRequest) (*MenuItem, error) {
	if staff.Role != RoleAdmin && staff.Role != RoleManager && staff.Role != RoleCashier {
		return nil, newAppError(http.StatusForbidden, ErrCodeForbidden, "Insufficient permissions to update menu item")
	}

	tx, err := app.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, wrapInternal("Failed to start update item tx", err)
	}
	defer func() { _ = tx.Rollback() }()

	var curCatID int64
	var curName, curDesc, curImg string
	var curPrice int64
	var curPrep, curSort int
	var curVeg, curAvail bool
	var curStock sql.NullInt64
	err = tx.QueryRowContext(ctx, `
		SELECT category_id, name, description, price_paise, prep_time_minutes,
		       is_veg, is_available, stock_qty, image_url, sort_order
		FROM menu_items
		WHERE id = $1 AND branch_id = $2
		FOR UPDATE
	`, itemID, staff.BranchID).Scan(
		&curCatID, &curName, &curDesc, &curPrice, &curPrep,
		&curVeg, &curAvail, &curStock, &curImg, &curSort,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, newAppError(http.StatusNotFound, ErrCodeNotFound, "Menu item not found")
	}
	if err != nil {
		return nil, wrapInternal("Failed to lock menu item", err)
	}

	oldPrice := curPrice
	oldAvail := curAvail

	// Cashier can toggle availability; Admin/Manager can edit all fields.
	if staff.Role == RoleAdmin || staff.Role == RoleManager {
		if req.CategoryID > 0 {
			curCatID = req.CategoryID
		}
		if strings.TrimSpace(req.Name) != "" {
			curName = strings.TrimSpace(req.Name)
		}
		if req.Description != "" {
			curDesc = strings.TrimSpace(req.Description)
		}
		if req.PricePaise > 0 {
			curPrice = req.PricePaise
		}
		if req.PrepTimeMinutes > 0 {
			curPrep = req.PrepTimeMinutes
		}
		if req.IsVeg != nil {
			curVeg = *req.IsVeg
		}
		if req.ImageURL != "" {
			curImg = strings.TrimSpace(req.ImageURL)
		}
		if req.SortOrder != 0 {
			curSort = req.SortOrder
		}
		if req.ClearStockLimit {
			curStock = sql.NullInt64{Valid: false}
		} else if req.StockQty != nil {
			if *req.StockQty < 0 {
				return nil, newAppError(http.StatusBadRequest, ErrCodeValidation, "Stock quantity cannot be negative")
			}
			curStock = sql.NullInt64{Int64: int64(*req.StockQty), Valid: true}
		}
	}
	if req.IsAvailable != nil {
		curAvail = *req.IsAvailable
	}

	if _, err := tx.ExecContext(ctx, `
		UPDATE menu_items
		SET category_id = $1, name = $2, description = $3, price_paise = $4,
		    prep_time_minutes = $5, is_veg = $6, is_available = $7,
		    stock_qty = $8, image_url = $9, sort_order = $10, updated_at = NOW()
		WHERE id = $11
	`, curCatID, curName, curDesc, curPrice, curPrep, curVeg, curAvail, curStock, curImg, curSort, itemID); err != nil {
		return nil, wrapInternal("Failed to update menu item", err)
	}

	if (staff.Role == RoleAdmin || staff.Role == RoleManager) && req.ModifierGroupIDs != nil {
		if _, err := tx.ExecContext(ctx, `DELETE FROM menu_item_modifier_groups WHERE menu_item_id = $1`, itemID); err != nil {
			return nil, wrapInternal("Failed to clear item modifier links", err)
		}
		for _, gid := range req.ModifierGroupIDs {
			_, _ = tx.ExecContext(ctx, `
				INSERT INTO menu_item_modifier_groups (menu_item_id, modifier_group_id)
				SELECT $1, id FROM modifier_groups WHERE id = $2 AND branch_id = $3
				ON CONFLICT DO NOTHING
			`, itemID, gid, staff.BranchID)
		}
	}

	uid := staff.UserID
	if oldPrice != curPrice {
		_ = WriteAuditTx(ctx, tx, AuditRecord{
			OrganisationID: staff.OrganisationID,
			BranchID:       staff.BranchID,
			ActorType:      "STAFF",
			ActorUserID:    &uid,
			ActionType:     "MENU_PRICE_CHANGED",
			EntityType:     "menu_item",
			EntityID:       &itemID,
			Metadata:       map[string]any{"name": curName, "oldPricePaise": oldPrice, "newPricePaise": curPrice},
		})
	}
	if oldAvail != curAvail {
		_ = WriteAuditTx(ctx, tx, AuditRecord{
			OrganisationID: staff.OrganisationID,
			BranchID:       staff.BranchID,
			ActorType:      "STAFF",
			ActorUserID:    &uid,
			ActionType:     "MENU_AVAILABILITY_CHANGED",
			EntityType:     "menu_item",
			EntityID:       &itemID,
			Metadata:       map[string]any{"name": curName, "isAvailable": curAvail},
		})
	}

	_ = WriteOutboxTx(ctx, tx, staff.OrganisationID, staff.BranchID, nil, "admin", "MENU_UPDATED", map[string]any{"menuItemId": itemID})

	if err := tx.Commit(); err != nil {
		return nil, wrapInternal("Failed to commit item update", err)
	}
	app.wsHub.TriggerOutboxDispatch()

	menu, err := app.GetBranchMenu(ctx, staff.BranchID, true)
	if err != nil {
		return nil, err
	}
	for i := range menu.Items {
		if menu.Items[i].ID == itemID {
			return &menu.Items[i], nil
		}
	}
	return nil, wrapInternal("Updated item missing", nil)
}

type TableAdminRequest struct {
	TableNumber int    `json:"tableNumber"`
	Label       string `json:"label"`
	Capacity    int    `json:"capacity"`
	PinCode     string `json:"pinCode"`
	IsDemoPin   *bool  `json:"isDemoPin"`
	IsActive    *bool  `json:"isActive"`
}

func (app *App) CreateTable(ctx context.Context, staff *StaffAuthContext, req TableAdminRequest) (*RestaurantTable, error) {
	if staff.Role != RoleAdmin && staff.Role != RoleManager {
		return nil, newAppError(http.StatusForbidden, ErrCodeForbidden, "Only Admin or Manager can create tables")
	}
	if req.TableNumber <= 0 {
		return nil, newAppError(http.StatusBadRequest, ErrCodeValidation, "Valid table number is required")
	}
	label := strings.TrimSpace(req.Label)
	if label == "" {
		label = fmt.Sprintf("Table %d", req.TableNumber)
	}
	capVal := req.Capacity
	if capVal <= 0 {
		capVal = 4
	}
	pin := strings.TrimSpace(req.PinCode)
	if len(pin) != 4 {
		return nil, newAppError(http.StatusBadRequest, ErrCodeValidation, "Table PIN must be 4 digits")
	}
	qrToken, err := generateRandomHex(16)
	if err != nil {
		return nil, wrapInternal("Failed to generate QR token", err)
	}
	isDemo := app.cfg.DemoMode
	if req.IsDemoPin != nil {
		isDemo = *req.IsDemoPin
	}

	tx, err := app.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, wrapInternal("Failed to start create table tx", err)
	}
	defer func() { _ = tx.Rollback() }()

	var tbl RestaurantTable
	err = tx.QueryRowContext(ctx, `
		INSERT INTO restaurant_tables (organisation_id, branch_id, table_number, label, capacity, qr_token, pin_code, is_demo_pin)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
		RETURNING id, organisation_id, branch_id, table_number, label, capacity, qr_token, pin_code, is_demo_pin, physical_status, is_active
	`, staff.OrganisationID, staff.BranchID, req.TableNumber, label, capVal, qrToken, pin, isDemo).Scan(
		&tbl.ID, &tbl.OrganisationID, &tbl.BranchID, &tbl.TableNumber, &tbl.Label,
		&tbl.Capacity, &tbl.QRToken, &tbl.PinCode, &tbl.IsDemoPin, &tbl.PhysicalStatus, &tbl.IsActive,
	)
	if err != nil {
		return nil, newAppError(http.StatusConflict, ErrCodeConflict, fmt.Sprintf("Table %d already exists", req.TableNumber))
	}
	tbl.CustomerURL = fmt.Sprintf("%s/t/%s", app.cfg.FrontendBaseURL, tbl.QRToken)

	uid := staff.UserID
	_ = WriteAuditTx(ctx, tx, AuditRecord{
		OrganisationID: staff.OrganisationID,
		BranchID:       staff.BranchID,
		ActorType:      "STAFF",
		ActorUserID:    &uid,
		ActionType:     "TABLE_CREATED",
		EntityType:     "restaurant_table",
		EntityID:       &tbl.ID,
		Metadata:       map[string]any{"tableNumber": tbl.TableNumber, "label": tbl.Label},
	})
	_ = WriteOutboxTx(ctx, tx, staff.OrganisationID, staff.BranchID, nil, "cashier", "TABLE_STATUS_UPDATED", map[string]any{"tableId": tbl.ID})
	_ = WriteOutboxTx(ctx, tx, staff.OrganisationID, staff.BranchID, nil, "admin", "TABLE_UPDATED", map[string]any{"tableId": tbl.ID})

	if err := tx.Commit(); err != nil {
		return nil, wrapInternal("Failed to commit create table", err)
	}
	app.wsHub.TriggerOutboxDispatch()
	return &tbl, nil
}

func (app *App) UpdateTable(ctx context.Context, staff *StaffAuthContext, tableID int64, req TableAdminRequest) (*RestaurantTable, error) {
	if staff.Role != RoleAdmin && staff.Role != RoleManager {
		return nil, newAppError(http.StatusForbidden, ErrCodeForbidden, "Only Admin or Manager can edit tables")
	}

	tx, err := app.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, wrapInternal("Failed to start update table tx", err)
	}
	defer func() { _ = tx.Rollback() }()

	var tbl RestaurantTable
	err = tx.QueryRowContext(ctx, `
		SELECT id, organisation_id, branch_id, table_number, label, capacity, qr_token, pin_code, is_demo_pin, physical_status, is_active
		FROM restaurant_tables
		WHERE id = $1 AND branch_id = $2
		FOR UPDATE
	`, tableID, staff.BranchID).Scan(
		&tbl.ID, &tbl.OrganisationID, &tbl.BranchID, &tbl.TableNumber, &tbl.Label,
		&tbl.Capacity, &tbl.QRToken, &tbl.PinCode, &tbl.IsDemoPin, &tbl.PhysicalStatus, &tbl.IsActive,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, newAppError(http.StatusNotFound, ErrCodeNotFound, "Table not found")
	}
	if err != nil {
		return nil, wrapInternal("Failed to lock table", err)
	}

	if strings.TrimSpace(req.Label) != "" {
		tbl.Label = strings.TrimSpace(req.Label)
	}
	if req.Capacity > 0 {
		tbl.Capacity = req.Capacity
	}
	if strings.TrimSpace(req.PinCode) != "" {
		if len(strings.TrimSpace(req.PinCode)) != 4 {
			return nil, newAppError(http.StatusBadRequest, ErrCodeValidation, "PIN must be 4 digits")
		}
		tbl.PinCode = strings.TrimSpace(req.PinCode)
	}
	if req.IsDemoPin != nil {
		tbl.IsDemoPin = *req.IsDemoPin
	}
	if req.IsActive != nil {
		tbl.IsActive = *req.IsActive
	}

	if _, err := tx.ExecContext(ctx, `
		UPDATE restaurant_tables
		SET label = $1, capacity = $2, pin_code = $3, is_demo_pin = $4, is_active = $5, updated_at = NOW()
		WHERE id = $6
	`, tbl.Label, tbl.Capacity, tbl.PinCode, tbl.IsDemoPin, tbl.IsActive, tbl.ID); err != nil {
		return nil, wrapInternal("Failed to update table", err)
	}
	tbl.CustomerURL = fmt.Sprintf("%s/t/%s", app.cfg.FrontendBaseURL, tbl.QRToken)

	uid := staff.UserID
	_ = WriteAuditTx(ctx, tx, AuditRecord{
		OrganisationID: staff.OrganisationID,
		BranchID:       staff.BranchID,
		ActorType:      "STAFF",
		ActorUserID:    &uid,
		ActionType:     "TABLE_UPDATED",
		EntityType:     "restaurant_table",
		EntityID:       &tbl.ID,
		Metadata:       map[string]any{"tableNumber": tbl.TableNumber, "label": tbl.Label},
	})
	_ = WriteOutboxTx(ctx, tx, staff.OrganisationID, staff.BranchID, nil, "admin", "TABLE_UPDATED", map[string]any{"tableId": tbl.ID})
	_ = WriteOutboxTx(ctx, tx, staff.OrganisationID, staff.BranchID, nil, "cashier", "TABLE_STATUS_UPDATED", map[string]any{"tableId": tbl.ID})

	if err := tx.Commit(); err != nil {
		return nil, wrapInternal("Failed to commit update table", err)
	}
	app.wsHub.TriggerOutboxDispatch()
	return &tbl, nil
}

// RotateTableQRToken rotates the table's QR token safely without breaking an active session.
func (app *App) RotateTableQRToken(ctx context.Context, staff *StaffAuthContext, tableID int64) (*RestaurantTable, error) {
	if staff.Role != RoleAdmin && staff.Role != RoleManager {
		return nil, newAppError(http.StatusForbidden, ErrCodeForbidden, "Only Admin or Manager can rotate QR tokens")
	}

	newToken, err := generateRandomHex(16)
	if err != nil {
		return nil, wrapInternal("Failed to generate QR token", err)
	}

	tx, err := app.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, wrapInternal("Failed to start QR rotate tx", err)
	}
	defer func() { _ = tx.Rollback() }()

	var tbl RestaurantTable
	err = tx.QueryRowContext(ctx, `
		UPDATE restaurant_tables
		SET qr_token = $1, updated_at = NOW()
		WHERE id = $2 AND branch_id = $3
		RETURNING id, organisation_id, branch_id, table_number, label, capacity, qr_token, pin_code, is_demo_pin, physical_status, is_active
	`, newToken, tableID, staff.BranchID).Scan(
		&tbl.ID, &tbl.OrganisationID, &tbl.BranchID, &tbl.TableNumber, &tbl.Label,
		&tbl.Capacity, &tbl.QRToken, &tbl.PinCode, &tbl.IsDemoPin, &tbl.PhysicalStatus, &tbl.IsActive,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, newAppError(http.StatusNotFound, ErrCodeNotFound, "Table not found")
	}
	if err != nil {
		return nil, wrapInternal("Failed to rotate QR token", err)
	}
	tbl.CustomerURL = fmt.Sprintf("%s/t/%s", app.cfg.FrontendBaseURL, tbl.QRToken)

	uid := staff.UserID
	_ = WriteAuditTx(ctx, tx, AuditRecord{
		OrganisationID: staff.OrganisationID,
		BranchID:       staff.BranchID,
		ActorType:      "STAFF",
		ActorUserID:    &uid,
		ActionType:     "QR_TOKEN_ROTATED",
		EntityType:     "restaurant_table",
		EntityID:       &tbl.ID,
		Reason:         "QR token rotated by staff (existing session cookie unaffected)",
		Metadata:       map[string]any{"tableNumber": tbl.TableNumber},
	})
	_ = WriteOutboxTx(ctx, tx, staff.OrganisationID, staff.BranchID, nil, "admin", "TABLE_UPDATED", map[string]any{"tableId": tbl.ID})

	if err := tx.Commit(); err != nil {
		return nil, wrapInternal("Failed to commit QR rotation", err)
	}
	app.wsHub.TriggerOutboxDispatch()
	return &tbl, nil
}

type BranchSettingsRequest struct {
	RestaurantName           string `json:"restaurantName"`
	BranchName               string `json:"branchName"`
	Address                  string `json:"address"`
	Phone                    string `json:"phone"`
	Email                    string `json:"email"`
	OpeningHours             string `json:"openingHours"`
	Timezone                 string `json:"timezone"`
	TaxRateBps               *int   `json:"taxRateBps"`
	ServiceChargeBps         *int   `json:"serviceChargeBps"`
	SessionInactivityMinutes *int   `json:"sessionInactivityMinutes"`
}

func (app *App) UpdateBranchSettings(ctx context.Context, staff *StaffAuthContext, req BranchSettingsRequest) (*Branch, error) {
	if staff.Role != RoleAdmin && staff.Role != RoleManager {
		return nil, newAppError(http.StatusForbidden, ErrCodeForbidden, "Only Admin or Manager can update branch configuration")
	}

	tx, err := app.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, wrapInternal("Failed to start settings tx", err)
	}
	defer func() { _ = tx.Rollback() }()

	if strings.TrimSpace(req.RestaurantName) != "" {
		if _, err := tx.ExecContext(ctx, `UPDATE organisations SET name = $1, updated_at = NOW() WHERE id = $2`, strings.TrimSpace(req.RestaurantName), staff.OrganisationID); err != nil {
			return nil, wrapInternal("Failed to update organisation name", err)
		}
	}

	b, err := app.getBranchByID(ctx, staff.BranchID)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(req.BranchName) != "" {
		b.Name = strings.TrimSpace(req.BranchName)
	}
	if req.Address != "" {
		b.Address = strings.TrimSpace(req.Address)
	}
	if req.Phone != "" {
		b.Phone = strings.TrimSpace(req.Phone)
	}
	if req.Email != "" {
		b.Email = strings.TrimSpace(req.Email)
	}
	if req.OpeningHours != "" {
		b.OpeningHours = strings.TrimSpace(req.OpeningHours)
	}
	if strings.TrimSpace(req.Timezone) != "" {
		if _, lErr := time.LoadLocation(strings.TrimSpace(req.Timezone)); lErr != nil {
			return nil, newAppError(http.StatusBadRequest, ErrCodeValidation, "Invalid IANA timezone")
		}
		b.Timezone = strings.TrimSpace(req.Timezone)
	}
	if req.TaxRateBps != nil {
		if *req.TaxRateBps < 0 || *req.TaxRateBps > 5000 {
			return nil, newAppError(http.StatusBadRequest, ErrCodeValidation, "Tax rate must be between 0% and 50%")
		}
		b.TaxRateBps = *req.TaxRateBps
	}
	if req.ServiceChargeBps != nil {
		if *req.ServiceChargeBps < 0 || *req.ServiceChargeBps > 3000 {
			return nil, newAppError(http.StatusBadRequest, ErrCodeValidation, "Service charge must be between 0% and 30%")
		}
		b.ServiceChargeBps = *req.ServiceChargeBps
	}
	if req.SessionInactivityMinutes != nil {
		if *req.SessionInactivityMinutes < 5 {
			return nil, newAppError(http.StatusBadRequest, ErrCodeValidation, "Inactivity timeout must be at least 5 minutes")
		}
		b.SessionInactivityMinutes = *req.SessionInactivityMinutes
	}

	if _, err := tx.ExecContext(ctx, `
		UPDATE branches
		SET name = $1, address = $2, phone = $3, email = $4, opening_hours = $5,
		    timezone = $6, tax_rate_bps = $7, service_charge_bps = $8, session_inactivity_minutes = $9, updated_at = NOW()
		WHERE id = $10
	`, b.Name, b.Address, b.Phone, b.Email, b.OpeningHours, b.Timezone, b.TaxRateBps, b.ServiceChargeBps, b.SessionInactivityMinutes, b.ID); err != nil {
		return nil, wrapInternal("Failed to update branch settings", err)
	}

	uid := staff.UserID
	_ = WriteAuditTx(ctx, tx, AuditRecord{
		OrganisationID: staff.OrganisationID,
		BranchID:       staff.BranchID,
		ActorType:      "STAFF",
		ActorUserID:    &uid,
		ActionType:     "BRANCH_SETTINGS_UPDATED",
		EntityType:     "branch",
		EntityID:       &b.ID,
		Metadata:       map[string]any{"taxRateBps": b.TaxRateBps, "serviceChargeBps": b.ServiceChargeBps},
	})

	if err := tx.Commit(); err != nil {
		return nil, wrapInternal("Failed to commit branch settings", err)
	}
	return b, nil
}

func (app *App) ListStaffUsers(ctx context.Context, staff *StaffAuthContext) ([]StaffUser, error) {
	if staff.Role != RoleAdmin && staff.Role != RoleManager {
		return nil, newAppError(http.StatusForbidden, ErrCodeForbidden, "Only Admin or Manager can view staff accounts")
	}
	rows, err := app.db.QueryContext(ctx, `
		SELECT id, organisation_id, branch_id, username, full_name, role, is_demo_account, is_active
		FROM users
		WHERE branch_id = $1
		ORDER BY id ASC
	`, staff.BranchID)
	if err != nil {
		return nil, wrapInternal("Failed to query staff users", err)
	}
	defer rows.Close()

	var users []StaffUser
	for rows.Next() {
		var u StaffUser
		if err := rows.Scan(&u.ID, &u.OrganisationID, &u.BranchID, &u.Username, &u.FullName, &u.Role, &u.IsDemoAccount, &u.IsActive); err != nil {
			return nil, wrapInternal("Failed to scan staff user", err)
		}
		users = append(users, u)
	}
	if err := rows.Err(); err != nil {
		return nil, wrapInternal("Failed to read staff users", err)
	}
	return users, nil
}

type UpdateStaffRequest struct {
	Username string `json:"username"`
	FullName string `json:"fullName"`
	Role     string `json:"role"`
	IsActive *bool  `json:"isActive"`
}

func (app *App) CreateStaffUser(ctx context.Context, staff *StaffAuthContext, req UpdateStaffRequest) (*StaffUser, error) {
	if staff.Role != RoleAdmin {
		return nil, newAppError(http.StatusForbidden, ErrCodeForbidden, "Only Admin can create staff users")
	}
	uname := strings.ToLower(strings.TrimSpace(req.Username))
	fname := strings.TrimSpace(req.FullName)
	role := strings.ToUpper(strings.TrimSpace(req.Role))
	if uname == "" || fname == "" {
		return nil, newAppError(http.StatusBadRequest, ErrCodeValidation, "Username and full name are required")
	}
	if role != RoleAdmin && role != RoleManager && role != RoleCashier && role != RoleKitchen && role != RoleWaiter {
		return nil, newAppError(http.StatusBadRequest, ErrCodeValidation, "Invalid role")
	}

	var u StaffUser
	err := app.db.QueryRowContext(ctx, `
		INSERT INTO users (organisation_id, branch_id, username, full_name, role, is_demo_account, is_active)
		VALUES ($1, $2, $3, $4, $5, $6, TRUE)
		RETURNING id, organisation_id, branch_id, username, full_name, role, is_demo_account, is_active
	`, staff.OrganisationID, staff.BranchID, uname, fname, role, app.cfg.DemoMode).Scan(
		&u.ID, &u.OrganisationID, &u.BranchID, &u.Username, &u.FullName, &u.Role, &u.IsDemoAccount, &u.IsActive,
	)
	if err != nil {
		return nil, newAppError(http.StatusConflict, ErrCodeConflict, "Username already exists in this branch")
	}
	return &u, nil
}

func (app *App) UpdateStaffUser(ctx context.Context, staff *StaffAuthContext, targetUserID int64, req UpdateStaffRequest) (*StaffUser, error) {
	if staff.Role != RoleAdmin {
		return nil, newAppError(http.StatusForbidden, ErrCodeForbidden, "Only Admin can modify staff roles and access")
	}

	tx, err := app.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, wrapInternal("Failed to start staff update tx", err)
	}
	defer func() { _ = tx.Rollback() }()

	var u StaffUser
	err = tx.QueryRowContext(ctx, `
		SELECT id, organisation_id, branch_id, username, full_name, role, is_demo_account, is_active
		FROM users WHERE id = $1 AND branch_id = $2 FOR UPDATE
	`, targetUserID, staff.BranchID).Scan(
		&u.ID, &u.OrganisationID, &u.BranchID, &u.Username, &u.FullName, &u.Role, &u.IsDemoAccount, &u.IsActive,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, newAppError(http.StatusNotFound, ErrCodeNotFound, "Staff member not found")
	}
	if err != nil {
		return nil, wrapInternal("Failed to lock staff member", err)
	}

	oldRole := u.Role
	if strings.TrimSpace(req.FullName) != "" {
		u.FullName = strings.TrimSpace(req.FullName)
	}
	if strings.TrimSpace(req.Role) != "" {
		r := strings.ToUpper(strings.TrimSpace(req.Role))
		if r != RoleAdmin && r != RoleManager && r != RoleCashier && r != RoleKitchen && r != RoleWaiter {
			return nil, newAppError(http.StatusBadRequest, ErrCodeValidation, "Invalid role")
		}
		u.Role = r
	}
	if req.IsActive != nil {
		u.IsActive = *req.IsActive
	}

	if _, err := tx.ExecContext(ctx, `
		UPDATE users SET full_name = $1, role = $2, is_active = $3, updated_at = NOW() WHERE id = $4
	`, u.FullName, u.Role, u.IsActive, u.ID); err != nil {
		return nil, wrapInternal("Failed to update staff user", err)
	}

	uid := staff.UserID
	_ = WriteAuditTx(ctx, tx, AuditRecord{
		OrganisationID: staff.OrganisationID,
		BranchID:       staff.BranchID,
		ActorType:      "STAFF",
		ActorUserID:    &uid,
		ActionType:     "STAFF_PERMISSION_CHANGED",
		EntityType:     "user",
		EntityID:       &u.ID,
		Metadata:       map[string]any{"username": u.Username, "oldRole": oldRole, "newRole": u.Role, "isActive": u.IsActive},
	})
	_ = WriteOutboxTx(ctx, tx, staff.OrganisationID, staff.BranchID, nil, "admin", "STAFF_ACTIVITY_UPDATED", map[string]any{"userId": u.ID})

	if err := tx.Commit(); err != nil {
		return nil, wrapInternal("Failed to commit staff update", err)
	}
	app.wsHub.TriggerOutboxDispatch()
	return &u, nil
}

type TopProductStat struct {
	Name       string `json:"name"`
	Quantity   int    `json:"quantity"`
	TotalPaise int64  `json:"totalPaise"`
}

type CategorySalesStat struct {
	CategoryName string `json:"categoryName"`
	OrderCount   int    `json:"orderCount"`
	Quantity     int    `json:"quantity"`
	TotalPaise   int64  `json:"totalPaise"`
}

type AdminOverview struct {
	Revenue        RevenueSummary      `json:"revenue"`
	OccupiedTables int                 `json:"occupiedTables"`
	TotalTables    int                 `json:"totalTables"`
	TopProducts    []TopProductStat    `json:"topProducts"`
	CategorySales  []CategorySalesStat `json:"categorySales"`
	RecentOrders   []Order             `json:"recentOrders"`
}

func (app *App) GetAdminOverview(ctx context.Context, staff *StaffAuthContext, dateStr string) (*AdminOverview, error) {
	if staff.Role != RoleAdmin && staff.Role != RoleManager {
		return nil, newAppError(http.StatusForbidden, ErrCodeForbidden, "Only Admin or Manager can access analytics")
	}

	rev, err := app.GetDailyRevenueSummary(ctx, staff.BranchID, dateStr)
	if err != nil {
		return nil, err
	}

	floor, err := app.GetFloorStatus(ctx, staff.BranchID)
	if err != nil {
		return nil, err
	}
	occupied := 0
	for _, ft := range floor {
		if ft.FloorStatus != FloorStatusAvailable && ft.FloorStatus != FloorStatusNeedsCleaning {
			occupied++
		}
	}

	branch, err := app.getBranchByID(ctx, staff.BranchID)
	if err != nil {
		return nil, err
	}
	loc, lErr := time.LoadLocation(branch.Timezone)
	if lErr != nil {
		loc = time.FixedZone("IST", 5*3600+30*60)
	}
	dayStart, _ := time.ParseInLocation("2006-01-02", rev.Date, loc)
	startUTC := dayStart.UTC()
	endUTC := dayStart.Add(24 * time.Hour).UTC()

	// Top products from active order items in settled/active orders today.
	pRows, err := app.db.QueryContext(ctx, `
		SELECT oi.item_name_snapshot, SUM(oi.quantity), SUM(oi.line_total_paise)
		FROM order_items oi
		JOIN orders o ON o.id = oi.order_id
		WHERE o.branch_id = $1 AND o.status != 'CANCELLED' AND oi.status = 'ACTIVE'
		  AND o.created_at >= $2 AND o.created_at < $3
		GROUP BY oi.item_name_snapshot
		ORDER BY SUM(oi.quantity) DESC, SUM(oi.line_total_paise) DESC
		LIMIT 6
	`, staff.BranchID, startUTC, endUTC)
	if err != nil {
		return nil, wrapInternal("Failed to query top products", err)
	}
	defer pRows.Close()
	topProds := []TopProductStat{}
	for pRows.Next() {
		var tp TopProductStat
		if err := pRows.Scan(&tp.Name, &tp.Quantity, &tp.TotalPaise); err != nil {
			return nil, wrapInternal("Failed to scan top product", err)
		}
		topProds = append(topProds, tp)
	}

	cRows, err := app.db.QueryContext(ctx, `
		SELECT oi.category_name_snapshot, COUNT(DISTINCT o.id), SUM(oi.quantity), SUM(oi.line_total_paise)
		FROM order_items oi
		JOIN orders o ON o.id = oi.order_id
		WHERE o.branch_id = $1 AND o.status != 'CANCELLED' AND oi.status = 'ACTIVE'
		  AND o.created_at >= $2 AND o.created_at < $3
		GROUP BY oi.category_name_snapshot
		ORDER BY SUM(oi.line_total_paise) DESC
	`, staff.BranchID, startUTC, endUTC)
	if err != nil {
		return nil, wrapInternal("Failed to query category sales", err)
	}
	defer cRows.Close()
	catSales := []CategorySalesStat{}
	for cRows.Next() {
		var cs CategorySalesStat
		if err := cRows.Scan(&cs.CategoryName, &cs.OrderCount, &cs.Quantity, &cs.TotalPaise); err != nil {
			return nil, wrapInternal("Failed to scan category sales", err)
		}
		catSales = append(catSales, cs)
	}

	recentOrders, err := app.queryOrders(ctx, `o.branch_id = $1`, staff.BranchID, `o.created_at DESC LIMIT 25`)
	if err != nil {
		return nil, err
	}

	return &AdminOverview{
		Revenue:        *rev,
		OccupiedTables: occupied,
		TotalTables:    len(floor),
		TopProducts:    topProds,
		CategorySales:  catSales,
		RecentOrders:   recentOrders,
	}, nil
}

func (app *App) GetAuditLogs(ctx context.Context, staff *StaffAuthContext, limit int) ([]AuditLogEntry, error) {
	if staff.Role != RoleAdmin && staff.Role != RoleManager {
		return nil, newAppError(http.StatusForbidden, ErrCodeForbidden, "Only Admin or Manager can view audit logs")
	}
	if limit <= 0 || limit > 100 {
		limit = 50
	}

	rows, err := app.db.QueryContext(ctx, `
		SELECT al.id, al.organisation_id, al.branch_id, al.actor_type, al.actor_user_id,
		       COALESCE(u.full_name, ''), al.actor_session_id, al.action_type,
		       al.entity_type, al.entity_id, al.reason, al.metadata, al.created_at
		FROM audit_logs al
		LEFT JOIN users u ON u.id = al.actor_user_id
		WHERE al.branch_id = $1
		ORDER BY al.created_at DESC, al.id DESC
		LIMIT $2
	`, staff.BranchID, limit)
	if err != nil {
		return nil, wrapInternal("Failed to query audit logs", err)
	}
	defer rows.Close()

	entries := []AuditLogEntry{}
	for rows.Next() {
		var e AuditLogEntry
		var uid, sid, eid sql.NullInt64
		var metaRaw []byte
		if err := rows.Scan(
			&e.ID, &e.OrganisationID, &e.BranchID, &e.ActorType, &uid,
			&e.ActorName, &sid, &e.ActionType, &e.EntityType, &eid, &e.Reason, &metaRaw, &e.CreatedAt,
		); err != nil {
			return nil, wrapInternal("Failed to scan audit log", err)
		}
		if uid.Valid {
			v := uid.Int64
			e.ActorUserID = &v
		}
		if sid.Valid {
			v := sid.Int64
			e.ActorSessionID = &v
		}
		if eid.Valid {
			v := eid.Int64
			e.EntityID = &v
		}
		var m any
		_ = json.Unmarshal(metaRaw, &m)
		e.Metadata = m
		entries = append(entries, e)
	}
	if err := rows.Err(); err != nil {
		return nil, wrapInternal("Failed to read audit logs", err)
	}
	return entries, nil
}
