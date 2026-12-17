package main

import (
	"context"
	"database/sql"
	"errors"
	"net"
	"net/http"
	"strconv"
	"strings"
	"time"
)

type App struct {
	cfg       Config
	db        *sql.DB
	wsHub     *WSHub
	paymentGW PaymentGateway
	idp       IdentityProvider
}

func NewApp(cfg Config, db *sql.DB, wsHub *WSHub) *App {
	return &App{
		cfg:   cfg,
		db:    db,
		wsHub: wsHub,
		paymentGW: &DemoSimulatorGateway{
			DemoPIN: cfg.DemoPaymentPIN,
			Enabled: cfg.DemoMode && cfg.AppEnv != "production",
		},
		idp: NoopProdIdentityProvider{},
	}
}

func (app *App) Routes() http.Handler {
	mux := http.NewServeMux()

	// Health & Demo
	mux.HandleFunc("GET /api/health", app.handleHealth)
	mux.HandleFunc("GET /api/ready", app.handleReady)
	mux.HandleFunc("GET /api/demo/config", app.handleDemoConfig)

	// WebSocket
	mux.HandleFunc("GET /ws", app.handleWebSocket)

	// Customer QR & Session
	mux.HandleFunc("GET /api/customer/tables/{token}", app.handleResolveTableQR)
	mux.HandleFunc("POST /api/customer/sessions/start", app.handleStartSession)
	mux.HandleFunc("POST /api/customer/sessions/recover", app.handleRecoverSession)
	mux.HandleFunc("GET /api/customer/session", app.handleGetCustomerSession)
	mux.HandleFunc("GET /api/customer/menu", app.handleGetCustomerMenu)
	mux.HandleFunc("POST /api/customer/cart/items", app.handleMutateCartItem)
	mux.HandleFunc("POST /api/customer/cart/discard", app.handleDiscardCart)
	mux.HandleFunc("POST /api/customer/orders", app.handleSubmitCustomerOrder)
	mux.HandleFunc("POST /api/customer/bills/generate", app.handleGenerateBill)
	mux.HandleFunc("POST /api/customer/bills/reopen", app.handleReopenMenu)
	mux.HandleFunc("POST /api/customer/payments/online", app.handleOnlinePayment)
	mux.HandleFunc("POST /api/customer/payments/cash", app.handleSelectCash)
	mux.HandleFunc("POST /api/customer/payments/switch-online", app.handleSwitchToOnline)

	// Staff Authentication
	mux.HandleFunc("POST /api/staff/demo-login", app.handleStaffDemoLogin)
	mux.HandleFunc("POST /api/staff/logout", app.handleStaffLogout)
	mux.HandleFunc("GET /api/staff/me", app.handleStaffMe)

	// Kitchen Display System
	mux.HandleFunc("GET /api/kitchen/tickets", app.handleGetKitchenTickets)
	mux.HandleFunc("POST /api/kitchen/orders/{orderID}/status", app.handleKitchenOrderStatus)

	// Cashier & Floor POS
	mux.HandleFunc("GET /api/counter/floor", app.handleGetFloor)
	mux.HandleFunc("GET /api/counter/tables/{tableID}", app.handleGetTableDetail)
	mux.HandleFunc("GET /api/counter/menu", app.handleGetCounterMenu)
	mux.HandleFunc("POST /api/counter/orders", app.handleManualOrder)
	mux.HandleFunc("POST /api/counter/orders/{orderID}/serve", app.handleServeOrder)
	mux.HandleFunc("POST /api/counter/order-items/{itemID}/cancel", app.handleCancelOrderItem)
	mux.HandleFunc("POST /api/counter/tables/{tableID}/bill", app.handleStaffGenerateBill)
	mux.HandleFunc("POST /api/counter/bills/{billID}/confirm-cash", app.handleConfirmCash)
	mux.HandleFunc("POST /api/counter/tables/{tableID}/close-paid", app.handleClosePaidSession)
	mux.HandleFunc("POST /api/counter/tables/{tableID}/mark-ready", app.handleMarkTableReady)
	mux.HandleFunc("POST /api/counter/tables/{tableID}/force-close", app.handleForceCloseTable)
	mux.HandleFunc("GET /api/counter/revenue", app.handleGetCounterRevenue)

	// Restaurant Administration
	mux.HandleFunc("GET /api/admin/overview", app.handleAdminOverview)
	mux.HandleFunc("GET /api/admin/menu", app.handleAdminGetMenu)
	mux.HandleFunc("POST /api/admin/categories", app.handleAdminCreateCategory)
	mux.HandleFunc("PATCH /api/admin/categories/{categoryID}", app.handleAdminUpdateCategory)
	mux.HandleFunc("POST /api/admin/items", app.handleAdminCreateItem)
	mux.HandleFunc("PATCH /api/admin/items/{itemID}", app.handleAdminUpdateItem)
	mux.HandleFunc("GET /api/admin/tables", app.handleAdminGetTables)
	mux.HandleFunc("POST /api/admin/tables", app.handleAdminCreateTable)
	mux.HandleFunc("PATCH /api/admin/tables/{tableID}", app.handleAdminUpdateTable)
	mux.HandleFunc("POST /api/admin/tables/{tableID}/rotate-qr", app.handleAdminRotateQR)
	mux.HandleFunc("PATCH /api/admin/settings", app.handleAdminUpdateSettings)
	mux.HandleFunc("GET /api/admin/staff", app.handleAdminListStaff)
	mux.HandleFunc("POST /api/admin/staff", app.handleAdminCreateStaff)
	mux.HandleFunc("PATCH /api/admin/staff/{userID}", app.handleAdminUpdateStaff)
	mux.HandleFunc("GET /api/admin/audit-logs", app.handleAdminAuditLogs)

	return app.RequestContextMiddleware(mux)
}

func clientIP(r *http.Request) string {
	host, _, err := net.SplitHostPort(strings.TrimSpace(r.RemoteAddr))
	if err == nil && host != "" {
		return host
	}
	return strings.TrimSpace(r.RemoteAddr)
}

func parsePathID(r *http.Request, name string) (int64, error) {
	raw := strings.TrimSpace(r.PathValue(name))
	id, err := strconv.ParseInt(raw, 10, 64)
	if err != nil || id <= 0 {
		return 0, newAppError(http.StatusBadRequest, ErrCodeValidation, "Invalid "+name)
	}
	return id, nil
}

func (app *App) handleHealth(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, r, http.StatusOK, map[string]any{
		"ok":       true,
		"service":  "fruitshop-saas-backend",
		"demoMode": app.cfg.DemoMode,
	})
}

func (app *App) handleReady(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
	defer cancel()
	if err := app.db.PingContext(ctx); err != nil {
		writeErrorJSON(w, r, newAppError(http.StatusServiceUnavailable, ErrCodeInternal, "Database is unavailable"))
		return
	}
	writeJSON(w, r, http.StatusOK, map[string]any{
		"ready":    true,
		"database": "connected",
	})
}

func (app *App) handleDemoConfig(w http.ResponseWriter, r *http.Request) {
	cfgPayload, err := app.GetDemoConfig(r.Context())
	if err != nil {
		writeErrorJSON(w, r, err)
		return
	}
	writeJSON(w, r, http.StatusOK, cfgPayload)
}

func (app *App) handleResolveTableQR(w http.ResponseWriter, r *http.Request) {
	res, err := app.ResolveQRToken(r.Context(), r.PathValue("token"), r)
	if err != nil {
		writeErrorJSON(w, r, err)
		return
	}
	writeJSON(w, r, http.StatusOK, res)
}

type pinSessionRequest struct {
	QRToken string `json:"qrToken"`
	PIN     string `json:"pin"`
}

func (app *App) handleStartSession(w http.ResponseWriter, r *http.Request) {
	var req pinSessionRequest
	if err := decodeJSONBody(r, &req); err != nil {
		writeErrorJSON(w, r, err)
		return
	}
	auth, rawToken, err := app.StartTableSession(r.Context(), req.QRToken, req.PIN, clientIP(r))
	if err != nil {
		writeErrorJSON(w, r, err)
		return
	}
	setSessionCookie(w, CustomerCookieName, rawToken, app.cfg.SessionTTL, true, app.cfg.CookieSecure)
	state, err := app.GetCustomerSessionState(r.Context(), auth)
	if err != nil {
		writeErrorJSON(w, r, err)
		return
	}
	writeJSON(w, r, http.StatusCreated, state)
}

func (app *App) handleRecoverSession(w http.ResponseWriter, r *http.Request) {
	var req pinSessionRequest
	if err := decodeJSONBody(r, &req); err != nil {
		writeErrorJSON(w, r, err)
		return
	}
	auth, rawToken, err := app.RecoverTableSession(r.Context(), req.QRToken, req.PIN, clientIP(r))
	if err != nil {
		writeErrorJSON(w, r, err)
		return
	}
	setSessionCookie(w, CustomerCookieName, rawToken, app.cfg.SessionTTL, true, app.cfg.CookieSecure)
	state, err := app.GetCustomerSessionState(r.Context(), auth)
	if err != nil {
		writeErrorJSON(w, r, err)
		return
	}
	writeJSON(w, r, http.StatusOK, state)
}

func (app *App) handleGetCustomerSession(w http.ResponseWriter, r *http.Request) {
	auth, err := AuthenticateCustomerReceiptRead(r.Context(), app.db, r)
	if err != nil {
		writeErrorJSON(w, r, err)
		return
	}
	state, err := app.GetCustomerSessionState(r.Context(), auth)
	if err != nil {
		writeErrorJSON(w, r, err)
		return
	}
	writeJSON(w, r, http.StatusOK, state)
}

func (app *App) handleGetCustomerMenu(w http.ResponseWriter, r *http.Request) {
	auth, err := AuthenticateCustomerRequest(r.Context(), app.db, r)
	if err != nil {
		writeErrorJSON(w, r, err)
		return
	}
	menu, err := app.GetBranchMenu(r.Context(), auth.BranchID, false)
	if err != nil {
		writeErrorJSON(w, r, err)
		return
	}
	writeJSON(w, r, http.StatusOK, menu)
}

func (app *App) handleMutateCartItem(w http.ResponseWriter, r *http.Request) {
	auth, err := AuthenticateCustomerRequest(r.Context(), app.db, r)
	if err != nil {
		writeErrorJSON(w, r, err)
		return
	}
	var req CartItemMutation
	if err := decodeJSONBody(r, &req); err != nil {
		writeErrorJSON(w, r, err)
		return
	}
	cart, err := app.AddOrUpdateCartItem(r.Context(), auth, req)
	if err != nil {
		writeErrorJSON(w, r, err)
		return
	}
	writeJSON(w, r, http.StatusOK, cart)
}

func (app *App) handleDiscardCart(w http.ResponseWriter, r *http.Request) {
	auth, err := AuthenticateCustomerRequest(r.Context(), app.db, r)
	if err != nil {
		writeErrorJSON(w, r, err)
		return
	}
	cart, err := app.DiscardCart(r.Context(), auth)
	if err != nil {
		writeErrorJSON(w, r, err)
		return
	}
	writeJSON(w, r, http.StatusOK, cart)
}

func (app *App) handleSubmitCustomerOrder(w http.ResponseWriter, r *http.Request) {
	auth, err := AuthenticateCustomerRequest(r.Context(), app.db, r)
	if err != nil {
		writeErrorJSON(w, r, err)
		return
	}
	idemKey := strings.TrimSpace(r.Header.Get("Idempotency-Key"))
	code, data, replayed, err := app.SubmitCustomerOrder(r.Context(), auth, idemKey, "submit-cart")
	if err != nil {
		writeErrorJSON(w, r, err)
		return
	}
	if replayed {
		w.Header().Set("Idempotent-Replayed", "true")
	}
	writeJSON(w, r, code, data)
}

func (app *App) handleGenerateBill(w http.ResponseWriter, r *http.Request) {
	auth, err := AuthenticateCustomerRequest(r.Context(), app.db, r)
	if err != nil {
		writeErrorJSON(w, r, err)
		return
	}
	idemKey := strings.TrimSpace(r.Header.Get("Idempotency-Key"))
	code, data, replayed, err := app.GenerateBillForSession(r.Context(), auth, idemKey, "generate-bill")
	if err != nil {
		writeErrorJSON(w, r, err)
		return
	}
	if replayed {
		w.Header().Set("Idempotent-Replayed", "true")
	}
	writeJSON(w, r, code, data)
}

func (app *App) handleReopenMenu(w http.ResponseWriter, r *http.Request) {
	auth, err := AuthenticateCustomerRequest(r.Context(), app.db, r)
	if err != nil {
		writeErrorJSON(w, r, err)
		return
	}
	state, err := app.ReopenMenuFromBill(r.Context(), auth)
	if err != nil {
		writeErrorJSON(w, r, err)
		return
	}
	writeJSON(w, r, http.StatusOK, state)
}

func (app *App) handleOnlinePayment(w http.ResponseWriter, r *http.Request) {
	auth, err := AuthenticateCustomerRequest(r.Context(), app.db, r)
	if err != nil {
		writeErrorJSON(w, r, err)
		return
	}
	var req OnlinePaymentRequest
	reqHash, err := readRawBodyAndHash(r, &req)
	if err != nil {
		writeErrorJSON(w, r, err)
		return
	}
	idemKey := strings.TrimSpace(r.Header.Get("Idempotency-Key"))
	code, data, replayed, err := app.ProcessOnlineDemoPayment(r.Context(), auth, req, idemKey, reqHash)
	if err != nil {
		writeErrorJSON(w, r, err)
		return
	}
	if replayed {
		w.Header().Set("Idempotent-Replayed", "true")
	}
	writeJSON(w, r, code, data)
}

func (app *App) handleSelectCash(w http.ResponseWriter, r *http.Request) {
	auth, err := AuthenticateCustomerRequest(r.Context(), app.db, r)
	if err != nil {
		writeErrorJSON(w, r, err)
		return
	}
	bill, err := app.SelectCashAtCounter(r.Context(), auth)
	if err != nil {
		writeErrorJSON(w, r, err)
		return
	}
	writeJSON(w, r, http.StatusOK, bill)
}

func (app *App) handleSwitchToOnline(w http.ResponseWriter, r *http.Request) {
	auth, err := AuthenticateCustomerRequest(r.Context(), app.db, r)
	if err != nil {
		writeErrorJSON(w, r, err)
		return
	}
	bill, err := app.SwitchCashToOnline(r.Context(), auth)
	if err != nil {
		writeErrorJSON(w, r, err)
		return
	}
	writeJSON(w, r, http.StatusOK, bill)
}

// Staff Auth Handlers
type demoLoginRequest struct {
	Username string `json:"username"`
	Scope    string `json:"scope"`
}

func (app *App) handleStaffDemoLogin(w http.ResponseWriter, r *http.Request) {
	if !app.cfg.DemoMode {
		writeErrorJSON(w, r, newAppError(http.StatusForbidden, ErrCodeForbidden, "Demo staff login is disabled outside demo mode"))
		return
	}
	var req demoLoginRequest
	if err := decodeJSONBody(r, &req); err != nil {
		writeErrorJSON(w, r, err)
		return
	}
	uname := strings.ToLower(strings.TrimSpace(req.Username))
	if uname == "" {
		writeErrorJSON(w, r, newAppError(http.StatusBadRequest, ErrCodeValidation, "Username is required"))
		return
	}

	var u StaffUser
	err := app.db.QueryRowContext(r.Context(), `
		SELECT id, organisation_id, branch_id, username, full_name, role, is_demo_account, is_active
		FROM users
		WHERE username = $1 AND is_demo_account = TRUE AND is_active = TRUE
		ORDER BY id ASC LIMIT 1
	`, uname).Scan(&u.ID, &u.OrganisationID, &u.BranchID, &u.Username, &u.FullName, &u.Role, &u.IsDemoAccount, &u.IsActive)
	if errors.Is(err, sql.ErrNoRows) {
		writeErrorJSON(w, r, newAppError(http.StatusUnauthorized, ErrCodeUnauthorized, "Demo staff account not found or inactive"))
		return
	}
	if err != nil {
		writeErrorJSON(w, r, wrapInternal("Failed to lookup staff account", err))
		return
	}

	rawToken, err := generateRandomHex(32)
	if err != nil {
		writeErrorJSON(w, r, wrapInternal("Failed to generate staff session token", err))
		return
	}
	csrfToken, err := generateRandomHex(24)
	if err != nil {
		writeErrorJSON(w, r, wrapInternal("Failed to generate CSRF token", err))
		return
	}

	tx, err := app.db.BeginTx(r.Context(), nil)
	if err != nil {
		writeErrorJSON(w, r, wrapInternal("Failed to start staff login tx", err))
		return
	}
	defer func() { _ = tx.Rollback() }()

	if _, err := tx.ExecContext(r.Context(), `
		INSERT INTO staff_sessions (user_id, organisation_id, branch_id, token_hash, csrf_token, expires_at)
		VALUES ($1, $2, $3, $4, $5, NOW() + ($6 * INTERVAL '1 second'))
	`, u.ID, u.OrganisationID, u.BranchID, hashToken(rawToken), csrfToken, int(app.cfg.StaffSessionTTL.Seconds())); err != nil {
		writeErrorJSON(w, r, wrapInternal("Failed to create staff session", err))
		return
	}

	uid := u.ID
	_ = WriteAuditTx(r.Context(), tx, AuditRecord{
		OrganisationID: u.OrganisationID,
		BranchID:       u.BranchID,
		ActorType:      "STAFF",
		ActorUserID:    &uid,
		ActionType:     "STAFF_DEMO_LOGIN",
		EntityType:     "user",
		EntityID:       &uid,
		Metadata:       map[string]any{"username": u.Username, "role": u.Role},
	})

	if err := tx.Commit(); err != nil {
		writeErrorJSON(w, r, wrapInternal("Failed to commit staff login", err))
		return
	}

	staffCookieName, csrfCookieName := staffScopeCookieNames(r, req.Scope)
	setSessionCookie(w, staffCookieName, rawToken, app.cfg.StaffSessionTTL, true, app.cfg.CookieSecure)
	setSessionCookie(w, csrfCookieName, csrfToken, app.cfg.StaffSessionTTL, false, app.cfg.CookieSecure)
	writeJSON(w, r, http.StatusOK, map[string]any{
		"user":      u,
		"csrfToken": csrfToken,
	})
}

func (app *App) handleStaffLogout(w http.ResponseWriter, r *http.Request) {
	staff, err := AuthenticateStaffRequest(r.Context(), app.db, r, true)
	if err != nil {
		writeErrorJSON(w, r, err)
		return
	}
	staffCookieName, csrfCookieName := staffScopeCookieNames(r, "")
	if cookie, cErr := r.Cookie(staffCookieName); cErr == nil {
		_, _ = app.db.ExecContext(r.Context(), `UPDATE staff_sessions SET revoked_at = NOW() WHERE token_hash = $1`, hashToken(cookie.Value))
	} else if cookie, cErr := r.Cookie(StaffCookieName); cErr == nil {
		_, _ = app.db.ExecContext(r.Context(), `UPDATE staff_sessions SET revoked_at = NOW() WHERE token_hash = $1`, hashToken(cookie.Value))
	}
	uid := staff.UserID
	_ = app.recordStandaloneAudit(r.Context(), AuditRecord{
		OrganisationID: staff.OrganisationID,
		BranchID:       staff.BranchID,
		ActorType:      "STAFF",
		ActorUserID:    &uid,
		ActionType:     "STAFF_LOGOUT",
		EntityType:     "user",
		EntityID:       &uid,
	})
	clearCookie(w, staffCookieName, true, app.cfg.CookieSecure)
	clearCookie(w, csrfCookieName, false, app.cfg.CookieSecure)
	writeJSON(w, r, http.StatusOK, map[string]any{"loggedOut": true})
}

func (app *App) handleStaffMe(w http.ResponseWriter, r *http.Request) {
	staff, err := AuthenticateStaffRequest(r.Context(), app.db, r, false)
	if err != nil {
		writeErrorJSON(w, r, err)
		return
	}
	writeJSON(w, r, http.StatusOK, map[string]any{
		"user": StaffUser{
			ID:             staff.UserID,
			OrganisationID: staff.OrganisationID,
			BranchID:       staff.BranchID,
			Username:       staff.Username,
			FullName:       staff.FullName,
			Role:           staff.Role,
			IsActive:       true,
		},
		"csrfToken": staff.CSRFToken,
	})
}

// Kitchen Handlers
func (app *App) handleGetKitchenTickets(w http.ResponseWriter, r *http.Request) {
	staff, err := AuthenticateStaffRequest(r.Context(), app.db, r, false, RoleKitchen, RoleManager, RoleAdmin)
	if err != nil {
		writeErrorJSON(w, r, err)
		return
	}
	includeServed := r.URL.Query().Get("includeServed") == "true"
	tickets, err := app.GetKitchenTickets(r.Context(), staff.BranchID, includeServed)
	if err != nil {
		writeErrorJSON(w, r, err)
		return
	}
	writeJSON(w, r, http.StatusOK, map[string]any{
		"tickets":   tickets,
		"serverNow": time.Now().UTC(),
	})
}

type orderStatusReq struct {
	Status string `json:"status"`
}

func (app *App) handleKitchenOrderStatus(w http.ResponseWriter, r *http.Request) {
	staff, err := AuthenticateStaffRequest(r.Context(), app.db, r, true, RoleKitchen, RoleManager, RoleAdmin)
	if err != nil {
		writeErrorJSON(w, r, err)
		return
	}
	orderID, err := parsePathID(r, "orderID")
	if err != nil {
		writeErrorJSON(w, r, err)
		return
	}
	var req orderStatusReq
	if err := decodeJSONBody(r, &req); err != nil {
		writeErrorJSON(w, r, err)
		return
	}
	order, err := app.TransitionOrderStatus(r.Context(), staff, orderID, req.Status)
	if err != nil {
		writeErrorJSON(w, r, err)
		return
	}
	writeJSON(w, r, http.StatusOK, order)
}

// Cashier & Floor Handlers
func (app *App) handleGetFloor(w http.ResponseWriter, r *http.Request) {
	staff, err := AuthenticateStaffRequest(r.Context(), app.db, r, false, RoleCashier, RoleWaiter, RoleManager, RoleAdmin)
	if err != nil {
		writeErrorJSON(w, r, err)
		return
	}
	tables, err := app.GetFloorStatus(r.Context(), staff.BranchID)
	if err != nil {
		writeErrorJSON(w, r, err)
		return
	}
	orders, err := app.GetKitchenTickets(r.Context(), staff.BranchID, true)
	if err != nil {
		writeErrorJSON(w, r, err)
		return
	}
	rev, err := app.GetDailyRevenueSummary(r.Context(), staff.BranchID, "")
	if err != nil {
		writeErrorJSON(w, r, err)
		return
	}
	writeJSON(w, r, http.StatusOK, map[string]any{
		"tables":  tables,
		"orders":  orders,
		"revenue": rev,
	})
}

func (app *App) handleGetTableDetail(w http.ResponseWriter, r *http.Request) {
	staff, err := AuthenticateStaffRequest(r.Context(), app.db, r, false, RoleCashier, RoleWaiter, RoleManager, RoleAdmin)
	if err != nil {
		writeErrorJSON(w, r, err)
		return
	}
	tableID, err := parsePathID(r, "tableID")
	if err != nil {
		writeErrorJSON(w, r, err)
		return
	}
	detail, err := app.GetTableDetailsForStaff(r.Context(), staff, tableID)
	if err != nil {
		writeErrorJSON(w, r, err)
		return
	}
	writeJSON(w, r, http.StatusOK, detail)
}

func (app *App) handleGetCounterMenu(w http.ResponseWriter, r *http.Request) {
	staff, err := AuthenticateStaffRequest(r.Context(), app.db, r, false, RoleCashier, RoleWaiter, RoleManager, RoleAdmin)
	if err != nil {
		writeErrorJSON(w, r, err)
		return
	}
	menu, err := app.GetBranchMenu(r.Context(), staff.BranchID, false)
	if err != nil {
		writeErrorJSON(w, r, err)
		return
	}
	writeJSON(w, r, http.StatusOK, menu)
}

func (app *App) handleManualOrder(w http.ResponseWriter, r *http.Request) {
	staff, err := AuthenticateStaffRequest(r.Context(), app.db, r, true, RoleCashier, RoleWaiter, RoleManager, RoleAdmin)
	if err != nil {
		writeErrorJSON(w, r, err)
		return
	}
	var req ManualOrderRequest
	reqHash, err := readRawBodyAndHash(r, &req)
	if err != nil {
		writeErrorJSON(w, r, err)
		return
	}
	idemKey := strings.TrimSpace(r.Header.Get("Idempotency-Key"))
	code, data, replayed, err := app.SubmitManualOrder(r.Context(), staff, req, idemKey, reqHash)
	if err != nil {
		writeErrorJSON(w, r, err)
		return
	}
	if replayed {
		w.Header().Set("Idempotent-Replayed", "true")
	}
	writeJSON(w, r, code, data)
}

func (app *App) handleServeOrder(w http.ResponseWriter, r *http.Request) {
	staff, err := AuthenticateStaffRequest(r.Context(), app.db, r, true, RoleWaiter, RoleCashier, RoleManager, RoleAdmin)
	if err != nil {
		writeErrorJSON(w, r, err)
		return
	}
	orderID, err := parsePathID(r, "orderID")
	if err != nil {
		writeErrorJSON(w, r, err)
		return
	}
	order, err := app.TransitionOrderStatus(r.Context(), staff, orderID, OrderStatusServed)
	if err != nil {
		writeErrorJSON(w, r, err)
		return
	}
	writeJSON(w, r, http.StatusOK, order)
}

func (app *App) handleCancelOrderItem(w http.ResponseWriter, r *http.Request) {
	staff, err := AuthenticateStaffRequest(r.Context(), app.db, r, true, RoleKitchen, RoleCashier, RoleManager, RoleAdmin)
	if err != nil {
		writeErrorJSON(w, r, err)
		return
	}
	itemID, err := parsePathID(r, "itemID")
	if err != nil {
		writeErrorJSON(w, r, err)
		return
	}
	var req VoidOrderItemRequest
	if err := decodeJSONBody(r, &req); err != nil {
		writeErrorJSON(w, r, err)
		return
	}
	if err := app.CancelOrderItem(r.Context(), staff, itemID, req); err != nil {
		writeErrorJSON(w, r, err)
		return
	}
	writeJSON(w, r, http.StatusOK, map[string]any{"cancelled": true})
}

type staffBillReq struct {
	RequestCash bool `json:"requestCash"`
}

func (app *App) handleStaffGenerateBill(w http.ResponseWriter, r *http.Request) {
	staff, err := AuthenticateStaffRequest(r.Context(), app.db, r, true, RoleCashier, RoleManager, RoleAdmin)
	if err != nil {
		writeErrorJSON(w, r, err)
		return
	}
	tableID, err := parsePathID(r, "tableID")
	if err != nil {
		writeErrorJSON(w, r, err)
		return
	}
	var req staffBillReq
	_ = decodeJSONBody(r, &req)
	bill, err := app.StaffGenerateBillForTable(r.Context(), staff, tableID, req.RequestCash)
	if err != nil {
		writeErrorJSON(w, r, err)
		return
	}
	writeJSON(w, r, http.StatusOK, bill)
}

func (app *App) handleConfirmCash(w http.ResponseWriter, r *http.Request) {
	staff, err := AuthenticateStaffRequest(r.Context(), app.db, r, true, RoleCashier, RoleManager, RoleAdmin)
	if err != nil {
		writeErrorJSON(w, r, err)
		return
	}
	billID, err := parsePathID(r, "billID")
	if err != nil {
		writeErrorJSON(w, r, err)
		return
	}
	idemKey := strings.TrimSpace(r.Header.Get("Idempotency-Key"))
	code, data, replayed, err := app.ConfirmCashReceived(r.Context(), staff, billID, idemKey, "confirm-cash")
	if err != nil {
		writeErrorJSON(w, r, err)
		return
	}
	if replayed {
		w.Header().Set("Idempotent-Replayed", "true")
	}
	writeJSON(w, r, code, data)
}

func (app *App) handleClosePaidSession(w http.ResponseWriter, r *http.Request) {
	staff, err := AuthenticateStaffRequest(r.Context(), app.db, r, true, RoleCashier, RoleWaiter, RoleManager, RoleAdmin)
	if err != nil {
		writeErrorJSON(w, r, err)
		return
	}
	tableID, err := parsePathID(r, "tableID")
	if err != nil {
		writeErrorJSON(w, r, err)
		return
	}
	if err := app.ClosePaidSessionToCleaning(r.Context(), staff, tableID); err != nil {
		writeErrorJSON(w, r, err)
		return
	}
	writeJSON(w, r, http.StatusOK, map[string]any{"status": FloorStatusNeedsCleaning})
}

func (app *App) handleMarkTableReady(w http.ResponseWriter, r *http.Request) {
	staff, err := AuthenticateStaffRequest(r.Context(), app.db, r, true, RoleCashier, RoleWaiter, RoleManager, RoleAdmin)
	if err != nil {
		writeErrorJSON(w, r, err)
		return
	}
	tableID, err := parsePathID(r, "tableID")
	if err != nil {
		writeErrorJSON(w, r, err)
		return
	}
	if err := app.MarkTableReadyAvailable(r.Context(), staff, tableID); err != nil {
		writeErrorJSON(w, r, err)
		return
	}
	writeJSON(w, r, http.StatusOK, map[string]any{"status": FloorStatusAvailable})
}

type forceCloseReq struct {
	Reason string `json:"reason"`
}

func (app *App) handleForceCloseTable(w http.ResponseWriter, r *http.Request) {
	staff, err := AuthenticateStaffRequest(r.Context(), app.db, r, true, RoleManager, RoleAdmin)
	if err != nil {
		writeErrorJSON(w, r, err)
		return
	}
	tableID, err := parsePathID(r, "tableID")
	if err != nil {
		writeErrorJSON(w, r, err)
		return
	}
	var req forceCloseReq
	if err := decodeJSONBody(r, &req); err != nil {
		writeErrorJSON(w, r, err)
		return
	}
	if err := app.ForceCloseTableSession(r.Context(), staff, tableID, req.Reason); err != nil {
		writeErrorJSON(w, r, err)
		return
	}
	writeJSON(w, r, http.StatusOK, map[string]any{"closed": true})
}

func (app *App) handleGetCounterRevenue(w http.ResponseWriter, r *http.Request) {
	staff, err := AuthenticateStaffRequest(r.Context(), app.db, r, false, RoleCashier, RoleManager, RoleAdmin)
	if err != nil {
		writeErrorJSON(w, r, err)
		return
	}
	dateStr := r.URL.Query().Get("date")
	rev, err := app.GetDailyRevenueSummary(r.Context(), staff.BranchID, dateStr)
	if err != nil {
		writeErrorJSON(w, r, err)
		return
	}
	writeJSON(w, r, http.StatusOK, rev)
}

// Admin Handlers
func (app *App) handleAdminOverview(w http.ResponseWriter, r *http.Request) {
	staff, err := AuthenticateStaffRequest(r.Context(), app.db, r, false, RoleAdmin, RoleManager)
	if err != nil {
		writeErrorJSON(w, r, err)
		return
	}
	ov, err := app.GetAdminOverview(r.Context(), staff, r.URL.Query().Get("date"))
	if err != nil {
		writeErrorJSON(w, r, err)
		return
	}
	writeJSON(w, r, http.StatusOK, ov)
}

func (app *App) handleAdminGetMenu(w http.ResponseWriter, r *http.Request) {
	staff, err := AuthenticateStaffRequest(r.Context(), app.db, r, false, RoleAdmin, RoleManager)
	if err != nil {
		writeErrorJSON(w, r, err)
		return
	}
	menu, err := app.GetBranchMenu(r.Context(), staff.BranchID, true)
	if err != nil {
		writeErrorJSON(w, r, err)
		return
	}
	writeJSON(w, r, http.StatusOK, menu)
}

func (app *App) handleAdminCreateCategory(w http.ResponseWriter, r *http.Request) {
	staff, err := AuthenticateStaffRequest(r.Context(), app.db, r, true, RoleAdmin, RoleManager)
	if err != nil {
		writeErrorJSON(w, r, err)
		return
	}
	var req CategoryRequest
	if err := decodeJSONBody(r, &req); err != nil {
		writeErrorJSON(w, r, err)
		return
	}
	cat, err := app.CreateCategory(r.Context(), staff, req)
	if err != nil {
		writeErrorJSON(w, r, err)
		return
	}
	writeJSON(w, r, http.StatusCreated, cat)
}

func (app *App) handleAdminUpdateCategory(w http.ResponseWriter, r *http.Request) {
	staff, err := AuthenticateStaffRequest(r.Context(), app.db, r, true, RoleAdmin, RoleManager)
	if err != nil {
		writeErrorJSON(w, r, err)
		return
	}
	catID, err := parsePathID(r, "categoryID")
	if err != nil {
		writeErrorJSON(w, r, err)
		return
	}
	var req CategoryRequest
	if err := decodeJSONBody(r, &req); err != nil {
		writeErrorJSON(w, r, err)
		return
	}
	cat, err := app.UpdateCategory(r.Context(), staff, catID, req)
	if err != nil {
		writeErrorJSON(w, r, err)
		return
	}
	writeJSON(w, r, http.StatusOK, cat)
}

func (app *App) handleAdminCreateItem(w http.ResponseWriter, r *http.Request) {
	staff, err := AuthenticateStaffRequest(r.Context(), app.db, r, true, RoleAdmin, RoleManager)
	if err != nil {
		writeErrorJSON(w, r, err)
		return
	}
	var req MenuItemRequest
	if err := decodeJSONBody(r, &req); err != nil {
		writeErrorJSON(w, r, err)
		return
	}
	item, err := app.CreateMenuItem(r.Context(), staff, req)
	if err != nil {
		writeErrorJSON(w, r, err)
		return
	}
	writeJSON(w, r, http.StatusCreated, item)
}

func (app *App) handleAdminUpdateItem(w http.ResponseWriter, r *http.Request) {
	staff, err := AuthenticateStaffRequest(r.Context(), app.db, r, true, RoleAdmin, RoleManager, RoleCashier)
	if err != nil {
		writeErrorJSON(w, r, err)
		return
	}
	itemID, err := parsePathID(r, "itemID")
	if err != nil {
		writeErrorJSON(w, r, err)
		return
	}
	var req MenuItemRequest
	if err := decodeJSONBody(r, &req); err != nil {
		writeErrorJSON(w, r, err)
		return
	}
	item, err := app.UpdateMenuItem(r.Context(), staff, itemID, req)
	if err != nil {
		writeErrorJSON(w, r, err)
		return
	}
	writeJSON(w, r, http.StatusOK, item)
}

func (app *App) handleAdminGetTables(w http.ResponseWriter, r *http.Request) {
	staff, err := AuthenticateStaffRequest(r.Context(), app.db, r, false, RoleAdmin, RoleManager)
	if err != nil {
		writeErrorJSON(w, r, err)
		return
	}
	floor, err := app.GetFloorStatus(r.Context(), staff.BranchID)
	if err != nil {
		writeErrorJSON(w, r, err)
		return
	}
	for i := range floor {
		floor[i].Table.CustomerURL = app.cfg.FrontendBaseURL + "/t/" + floor[i].Table.QRToken
	}
	writeJSON(w, r, http.StatusOK, floor)
}

func (app *App) handleAdminCreateTable(w http.ResponseWriter, r *http.Request) {
	staff, err := AuthenticateStaffRequest(r.Context(), app.db, r, true, RoleAdmin, RoleManager)
	if err != nil {
		writeErrorJSON(w, r, err)
		return
	}
	var req TableAdminRequest
	if err := decodeJSONBody(r, &req); err != nil {
		writeErrorJSON(w, r, err)
		return
	}
	tbl, err := app.CreateTable(r.Context(), staff, req)
	if err != nil {
		writeErrorJSON(w, r, err)
		return
	}
	writeJSON(w, r, http.StatusCreated, tbl)
}

func (app *App) handleAdminUpdateTable(w http.ResponseWriter, r *http.Request) {
	staff, err := AuthenticateStaffRequest(r.Context(), app.db, r, true, RoleAdmin, RoleManager)
	if err != nil {
		writeErrorJSON(w, r, err)
		return
	}
	tableID, err := parsePathID(r, "tableID")
	if err != nil {
		writeErrorJSON(w, r, err)
		return
	}
	var req TableAdminRequest
	if err := decodeJSONBody(r, &req); err != nil {
		writeErrorJSON(w, r, err)
		return
	}
	tbl, err := app.UpdateTable(r.Context(), staff, tableID, req)
	if err != nil {
		writeErrorJSON(w, r, err)
		return
	}
	writeJSON(w, r, http.StatusOK, tbl)
}

func (app *App) handleAdminRotateQR(w http.ResponseWriter, r *http.Request) {
	staff, err := AuthenticateStaffRequest(r.Context(), app.db, r, true, RoleAdmin, RoleManager)
	if err != nil {
		writeErrorJSON(w, r, err)
		return
	}
	tableID, err := parsePathID(r, "tableID")
	if err != nil {
		writeErrorJSON(w, r, err)
		return
	}
	tbl, err := app.RotateTableQRToken(r.Context(), staff, tableID)
	if err != nil {
		writeErrorJSON(w, r, err)
		return
	}
	writeJSON(w, r, http.StatusOK, tbl)
}

func (app *App) handleAdminUpdateSettings(w http.ResponseWriter, r *http.Request) {
	staff, err := AuthenticateStaffRequest(r.Context(), app.db, r, true, RoleAdmin, RoleManager)
	if err != nil {
		writeErrorJSON(w, r, err)
		return
	}
	var req BranchSettingsRequest
	if err := decodeJSONBody(r, &req); err != nil {
		writeErrorJSON(w, r, err)
		return
	}
	b, err := app.UpdateBranchSettings(r.Context(), staff, req)
	if err != nil {
		writeErrorJSON(w, r, err)
		return
	}
	writeJSON(w, r, http.StatusOK, b)
}

func (app *App) handleAdminListStaff(w http.ResponseWriter, r *http.Request) {
	staff, err := AuthenticateStaffRequest(r.Context(), app.db, r, false, RoleAdmin, RoleManager)
	if err != nil {
		writeErrorJSON(w, r, err)
		return
	}
	users, err := app.ListStaffUsers(r.Context(), staff)
	if err != nil {
		writeErrorJSON(w, r, err)
		return
	}
	writeJSON(w, r, http.StatusOK, users)
}

func (app *App) handleAdminCreateStaff(w http.ResponseWriter, r *http.Request) {
	staff, err := AuthenticateStaffRequest(r.Context(), app.db, r, true, RoleAdmin)
	if err != nil {
		writeErrorJSON(w, r, err)
		return
	}
	var req UpdateStaffRequest
	if err := decodeJSONBody(r, &req); err != nil {
		writeErrorJSON(w, r, err)
		return
	}
	u, err := app.CreateStaffUser(r.Context(), staff, req)
	if err != nil {
		writeErrorJSON(w, r, err)
		return
	}
	writeJSON(w, r, http.StatusCreated, u)
}

func (app *App) handleAdminUpdateStaff(w http.ResponseWriter, r *http.Request) {
	staff, err := AuthenticateStaffRequest(r.Context(), app.db, r, true, RoleAdmin)
	if err != nil {
		writeErrorJSON(w, r, err)
		return
	}
	userID, err := parsePathID(r, "userID")
	if err != nil {
		writeErrorJSON(w, r, err)
		return
	}
	var req UpdateStaffRequest
	if err := decodeJSONBody(r, &req); err != nil {
		writeErrorJSON(w, r, err)
		return
	}
	u, err := app.UpdateStaffUser(r.Context(), staff, userID, req)
	if err != nil {
		writeErrorJSON(w, r, err)
		return
	}
	writeJSON(w, r, http.StatusOK, u)
}

func (app *App) handleAdminAuditLogs(w http.ResponseWriter, r *http.Request) {
	staff, err := AuthenticateStaffRequest(r.Context(), app.db, r, false, RoleAdmin, RoleManager)
	if err != nil {
		writeErrorJSON(w, r, err)
		return
	}
	limit := 50
	if raw := r.URL.Query().Get("limit"); raw != "" {
		if n, convErr := strconv.Atoi(raw); convErr == nil && n > 0 {
			limit = n
		}
	}
	logs, err := app.GetAuditLogs(r.Context(), staff, limit)
	if err != nil {
		writeErrorJSON(w, r, err)
		return
	}
	writeJSON(w, r, http.StatusOK, logs)
}
