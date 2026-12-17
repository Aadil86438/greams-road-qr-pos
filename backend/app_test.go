package main

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gorilla/websocket"
)

func TestCalcTaxPaise_Deterministic(t *testing.T) {
	cases := []struct {
		name     string
		sub      int64
		bps      int
		expected int64
	}{
		{"five_percent_1000_rupees", 100000, 500, 5000},
		{"five_percent_190_rupees", 19000, 500, 950},
		{"five_percent_165_rupees", 16500, 500, 825},
		{"half_up_rounding", 100, 550, 6},
		{"zero_subtotal", 0, 500, 0},
		{"zero_tax", 10000, 0, 0},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := calcTaxPaise(tc.sub, tc.bps)
			if got != tc.expected {
				t.Fatalf("calcTaxPaise(%d, %d) = %d, want %d", tc.sub, tc.bps, got, tc.expected)
			}
		})
	}
}

func TestAllowedOrderTransitions_Strict(t *testing.T) {
	if !allowedOrderTransitions[OrderStatusNew][OrderStatusServed] {
		t.Fatal("NEW -> SERVED should be allowed")
	}
	if allowedOrderTransitions[OrderStatusServed][OrderStatusNew] {
		t.Fatal("SERVED -> NEW must not be allowed")
	}
	if allowedOrderTransitions[OrderStatusCancelled][OrderStatusServed] {
		t.Fatal("CANCELLED -> SERVED must not be allowed")
	}
}

func TestDemoSimulatorGateway_PINVerification(t *testing.T) {
	gw := &DemoSimulatorGateway{DemoPIN: "1101", Enabled: true}

	ref, err := gw.VerifyAndCapture(context.Background(), "GPAY", 25000, "1101")
	if err != nil {
		t.Fatalf("expected success for PIN 1101, got err: %v", err)
	}
	if !strings.HasPrefix(ref, "UPI-") || len(ref) != 11 {
		t.Fatalf("unexpected tx ref format: %q", ref)
	}

	if _, err := gw.VerifyAndCapture(context.Background(), "GPAY", 25000, "9999"); err == nil {
		t.Fatal("expected error for incorrect PIN 9999")
	}

	prodGW := &DemoSimulatorGateway{DemoPIN: "1101", Enabled: false}
	if _, err := prodGW.VerifyAndCapture(context.Background(), "GPAY", 25000, "1101"); err == nil {
		t.Fatal("expected simulator to fail when disabled in production")
	}
}

func TestLoadConfig_DotEnv(t *testing.T) {
	tmp := filepath.Join(t.TempDir(), ".env")
	content := "# comment\nPORT=9090\nDEMO_MODE=false\n"
	if err := os.WriteFile(tmp, []byte(content), 0600); err != nil {
		t.Fatalf("write temp env: %v", err)
	}
	t.Setenv("PORT", "8085") // OS env must take precedence
	cfg := LoadConfig(tmp)
	if cfg.Port != "8085" {
		t.Fatalf("expected OS env PORT=8085 to win, got %s", cfg.Port)
	}
}

func setupIntegrationApp(t *testing.T) (*App, http.Handler) {
	t.Helper()
	cfg := LoadConfig(".env")
	testDBName := os.Getenv("DB_NAME_TEST")
	if testDBName == "" {
		testDBName = "fruitshop_saas_test"
	}
	cfg.DBName = testDBName
	cfg.DemoMode = true
	cfg.AppEnv = "test"

	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()

	db, err := InitDatabase(ctx, cfg)
	if err != nil {
		t.Skipf("skipping PostgreSQL integration tests (database unavailable with current env credentials): %v", err)
		return nil, nil
	}

	// Reset test database tables cleanly between integration tests.
	_, err = db.ExecContext(ctx, `
		TRUNCATE TABLE
			outbox_events, audit_logs, idempotency_records, refunds, payment_attempts,
			bill_items, bills, order_item_modifiers, order_items, orders,
			cart_items, carts, pin_attempts, session_devices, table_sessions,
			menu_item_modifier_groups, modifiers, modifier_groups, menu_items, menu_categories,
			restaurant_tables, staff_sessions, users, branches, organisations
		RESTART IDENTITY CASCADE
	`)
	if err != nil {
		_ = db.Close()
		t.Fatalf("truncate test tables: %v", err)
	}

	if err := SeedDatabase(ctx, db, true); err != nil {
		_ = db.Close()
		t.Fatalf("seed test db: %v", err)
	}
	// Verify idempotent re-seed does not duplicate rows.
	if err := SeedDatabase(ctx, db, true); err != nil {
		_ = db.Close()
		t.Fatalf("re-seed test db: %v", err)
	}

	var itemCount int
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM menu_items`).Scan(&itemCount); err != nil {
		_ = db.Close()
		t.Fatalf("count seeded items: %v", err)
	}
	if itemCount != 20 {
		_ = db.Close()
		t.Fatalf("expected exactly 20 seeded menu items after idempotent re-seed, got %d", itemCount)
	}

	hub := NewWSHub(cfg.AllowedOrigins)
	app := NewApp(cfg, db, hub)
	t.Cleanup(func() {
		_ = db.Close()
	})
	return app, app.Routes()
}

func doJSONReq(t *testing.T, handler http.Handler, method, path string, body any, cookies []*http.Cookie, headers map[string]string) *httptest.ResponseRecorder {
	t.Helper()
	var buf bytes.Buffer
	if body != nil {
		if err := json.NewEncoder(&buf).Encode(body); err != nil {
			t.Fatalf("encode req body: %v", err)
		}
	}
	req := httptest.NewRequest(method, path, &buf)
	req.Header.Set("Content-Type", "application/json")
	for _, c := range cookies {
		req.AddCookie(c)
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	return rec
}

func TestEndToEnd_QR_SessionRecovery_Orders_Payment_And_Turnover(t *testing.T) {
	app, handler := setupIntegrationApp(t)
	if app == nil {
		return
	}

	// 1. Fetch demo config to get Table 1 QR token.
	res := doJSONReq(t, handler, http.MethodGet, "/api/demo/config", nil, nil, nil)
	if res.Code != http.StatusOK {
		t.Fatalf("demo config status = %d, body = %s", res.Code, res.Body.String())
	}
	var demoEnv struct {
		Data DemoConfigPayload `json:"data"`
	}
	if err := json.Unmarshal(res.Body.Bytes(), &demoEnv); err != nil {
		t.Fatalf("decode demo config: %v", err)
	}
	if len(demoEnv.Data.Tables) != 3 {
		t.Fatalf("expected 3 demo tables, got %d", len(demoEnv.Data.Tables))
	}
	t1 := demoEnv.Data.Tables[0]
	t2 := demoEnv.Data.Tables[1]

	// 2. Wrong PIN fails and is rejected.
	badPinRes := doJSONReq(t, handler, http.MethodPost, "/api/customer/sessions/start", map[string]any{
		"qrToken": t1.QRToken,
		"pin":     "9999",
	}, nil, nil)
	if badPinRes.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 for wrong table PIN, got %d", badPinRes.Code)
	}

	// 3. Valid PIN 1111 starts session & sets HttpOnly cookie.
	startRes := doJSONReq(t, handler, http.MethodPost, "/api/customer/sessions/start", map[string]any{
		"qrToken": t1.QRToken,
		"pin":     "1111",
	}, nil, nil)
	if startRes.Code != http.StatusCreated {
		t.Fatalf("expected 201 for valid session start, got %d: %s", startRes.Code, startRes.Body.String())
	}
	phoneACookies := startRes.Result().Cookies()
	if len(phoneACookies) == 0 {
		t.Fatal("expected HttpOnly session cookie on start")
	}

	// 4. Second device cannot start a duplicate session on Table 1.
	dupStart := doJSONReq(t, handler, http.MethodPost, "/api/customer/sessions/start", map[string]any{
		"qrToken": t1.QRToken,
		"pin":     "1111",
	}, nil, nil)
	if dupStart.Code != http.StatusConflict {
		t.Fatalf("expected 409 conflict on duplicate table session, got %d", dupStart.Code)
	}

	// 5. Person B resolves QR token -> sees active session & needsRecovery=true.
	resB := doJSONReq(t, handler, http.MethodGet, "/api/customer/tables/"+t1.QRToken, nil, nil, nil)
	var resolveB struct {
		Data ResolveTableResult `json:"data"`
	}
	_ = json.Unmarshal(resB.Body.Bytes(), &resolveB)
	if !resolveB.Data.HasActiveSession || !resolveB.Data.NeedsRecovery || resolveB.Data.IsAuthorizedDevice {
		t.Fatalf("unexpected resolve result for Phone B: %+v", resolveB.Data)
	}

	// 6. Phone A fetches menu, adds Watermelon Fresh Juice (No Sugar) and Belgian Chocolate Shake (Add Vanilla Ice Cream).
	menuRes := doJSONReq(t, handler, http.MethodGet, "/api/customer/menu", nil, phoneACookies, nil)
	var menuEnv struct {
		Data MenuPayload `json:"data"`
	}
	_ = json.Unmarshal(menuRes.Body.Bytes(), &menuEnv)

	var juiceID, shakeID, noSugarID, iceCreamID int64
	for _, it := range menuEnv.Data.Items {
		if it.Name == "Watermelon Fresh Juice" {
			juiceID = it.ID
		}
		if it.Name == "Belgian Chocolate Thick Shake" {
			shakeID = it.ID
		}
	}
	for _, mg := range menuEnv.Data.ModifierGroups {
		for _, m := range mg.Modifiers {
			if m.Name == "No Sugar" {
				noSugarID = m.ID
			}
			if m.Name == "Add Vanilla Ice Cream" {
				iceCreamID = m.ID
			}
		}
	}

	add1 := doJSONReq(t, handler, http.MethodPost, "/api/customer/cart/items", CartItemMutation{
		MenuItemID:  juiceID,
		Quantity:    1,
		ModifierIDs: []int64{noSugarID},
	}, phoneACookies, nil)
	if add1.Code != http.StatusOK {
		t.Fatalf("add1 status = %d: %s", add1.Code, add1.Body.String())
	}
	var cartEnv struct {
		Data Cart `json:"data"`
	}
	_ = json.Unmarshal(add1.Body.Bytes(), &cartEnv)

	// Cart version conflict check (stale expectedCartVersion = 1 should fail with 409).
	stale := int64(1)
	conflictRes := doJSONReq(t, handler, http.MethodPost, "/api/customer/cart/items", CartItemMutation{
		MenuItemID:          shakeID,
		Quantity:            1,
		ExpectedCartVersion: &stale,
	}, phoneACookies, nil)
	if conflictRes.Code != http.StatusConflict {
		t.Fatalf("expected 409 on stale cart version, got %d", conflictRes.Code)
	}

	// Add shake with correct version.
	add2 := doJSONReq(t, handler, http.MethodPost, "/api/customer/cart/items", CartItemMutation{
		MenuItemID:          shakeID,
		Quantity:            1,
		ModifierIDs:         []int64{iceCreamID},
		ExpectedCartVersion: &cartEnv.Data.Version,
	}, phoneACookies, nil)
	if add2.Code != http.StatusOK {
		t.Fatalf("add2 status = %d: %s", add2.Code, add2.Body.String())
	}

	// 7. Recover session onto Phone B -> Phone A must be revoked immediately!
	recRes := doJSONReq(t, handler, http.MethodPost, "/api/customer/sessions/recover", map[string]any{
		"qrToken": t1.QRToken,
		"pin":     "1111",
	}, nil, nil)
	if recRes.Code != http.StatusOK {
		t.Fatalf("recover failed: %d %s", recRes.Code, recRes.Body.String())
	}
	phoneBCookies := recRes.Result().Cookies()

	oldDeviceRes := doJSONReq(t, handler, http.MethodGet, "/api/customer/session", nil, phoneACookies, nil)
	if oldDeviceRes.Code != http.StatusUnauthorized {
		t.Fatalf("expected revoked Phone A to get 401, got %d", oldDeviceRes.Code)
	}

	// 8. Submit Order #101 twice with same Idempotency-Key -> only ONE order created!
	idemOrder1 := "order-round-1-idem-key-1234"
	ord1 := doJSONReq(t, handler, http.MethodPost, "/api/customer/orders", map[string]any{}, phoneBCookies, map[string]string{
		"Idempotency-Key": idemOrder1,
	})
	if ord1.Code != http.StatusCreated {
		t.Fatalf("order 1 status = %d: %s", ord1.Code, ord1.Body.String())
	}
	ord1Retry := doJSONReq(t, handler, http.MethodPost, "/api/customer/orders", map[string]any{}, phoneBCookies, map[string]string{
		"Idempotency-Key": idemOrder1,
	})
	if ord1Retry.Code != http.StatusCreated || ord1Retry.Header().Get("Idempotent-Replayed") != "true" {
		t.Fatalf("expected idempotent replay on order 1, code=%d hdr=%q", ord1Retry.Code, ord1Retry.Header().Get("Idempotent-Replayed"))
	}

	var ord1Env struct {
		Data OrderSubmissionResult `json:"data"`
	}
	_ = json.Unmarshal(ord1.Body.Bytes(), &ord1Env)
	order1ID := ord1Env.Data.Order.ID

	// 9. Kitchen staff login & verify Order #101 is in Kitchen queue.
	kitLogin := doJSONReq(t, handler, http.MethodPost, "/api/staff/demo-login", map[string]any{"username": "kitchen"}, nil, nil)
	var kitAuth struct {
		Data struct {
			CSRFToken string `json:"csrfToken"`
		} `json:"data"`
	}
	_ = json.Unmarshal(kitLogin.Body.Bytes(), &kitAuth)
	kitCookies := kitLogin.Result().Cookies()

	kitTickets := doJSONReq(t, handler, http.MethodGet, "/api/kitchen/tickets", nil, kitCookies, nil)
	if kitTickets.Code != http.StatusOK {
		t.Fatalf("kitchen tickets failed: %d", kitTickets.Code)
	}

	// Cashier login for counter & cash workflows.
	cashLogin := doJSONReq(t, handler, http.MethodPost, "/api/staff/demo-login", map[string]any{"username": "cashier"}, nil, nil)
	var cashAuth struct {
		Data struct {
			CSRFToken string `json:"csrfToken"`
		} `json:"data"`
	}
	_ = json.Unmarshal(cashLogin.Body.Bytes(), &cashAuth)
	cashCookies := cashLogin.Result().Cookies()

	// 10. Round 2 order on same session; cart was cleared so adding adds fresh round.
	addRound2 := doJSONReq(t, handler, http.MethodPost, "/api/customer/cart/items", CartItemMutation{
		MenuItemID: juiceID,
		Quantity:   1,
	}, phoneBCookies, nil)
	if addRound2.Code != http.StatusOK {
		t.Fatalf("addRound2 failed: %d", addRound2.Code)
	}

	// Guard: Proceed to Bill with unsubmitted cart items MUST fail with 422.
	unsubBill := doJSONReq(t, handler, http.MethodPost, "/api/customer/bills/generate", map[string]any{}, phoneBCookies, map[string]string{"Idempotency-Key": "bill-unsub-test-1234"})
	if unsubBill.Code != http.StatusUnprocessableEntity {
		t.Fatalf("expected 422 when cart has unsubmitted items, got %d", unsubBill.Code)
	}

	// Submit Order #102 -> queued in Kitchen.
	ord2 := doJSONReq(t, handler, http.MethodPost, "/api/customer/orders", map[string]any{}, phoneBCookies, map[string]string{"Idempotency-Key": "order-round-2-idem-key-1234"})
	if ord2.Code != http.StatusCreated {
		t.Fatalf("order 2 failed: %d", ord2.Code)
	}

	// Kitchen marks Order #101 Done to clear it from queue.
	kitDone := doJSONReq(t, handler, http.MethodPost, "/api/kitchen/orders/"+int64ToStr(order1ID)+"/status", map[string]any{"status": "SERVED"}, kitCookies, map[string]string{"X-CSRF-Token": kitAuth.Data.CSRFToken})
	if kitDone.Code != http.StatusOK {
		t.Fatalf("kitchen done failed: %d %s", kitDone.Code, kitDone.Body.String())
	}

	// Customer finishes eating -> generates consolidated bill, tests Reopen Menu, regenerates bill.
	billRes1 := doJSONReq(t, handler, http.MethodPost, "/api/customer/bills/generate", map[string]any{}, phoneBCookies, map[string]string{"Idempotency-Key": "bill-gen-key-1-1234"})
	if billRes1.Code != http.StatusCreated {
		t.Fatalf("bill gen 1 failed: %d %s", billRes1.Code, billRes1.Body.String())
	}

	// Table 1 must still show OCCUPIED (only AVAILABLE or OCCUPIED allowed!).
	floorRes1 := doJSONReq(t, handler, http.MethodGet, "/api/counter/floor", nil, cashCookies, nil)
	var floorEnv1 struct {
		Data struct {
			Tables []FloorTableSummary `json:"tables"`
		} `json:"data"`
	}
	_ = json.Unmarshal(floorRes1.Body.Bytes(), &floorEnv1)
	if floorEnv1.Data.Tables[0].FloorStatus != FloorStatusOccupied {
		t.Fatalf("expected Table 1 floorStatus OCCUPIED while bill generated, got %s", floorEnv1.Data.Tables[0].FloorStatus)
	}

	reopenRes := doJSONReq(t, handler, http.MethodPost, "/api/customer/bills/reopen", map[string]any{}, phoneBCookies, nil)
	if reopenRes.Code != http.StatusOK {
		t.Fatalf("reopen menu failed: %d %s", reopenRes.Code, reopenRes.Body.String())
	}
	billRes2 := doJSONReq(t, handler, http.MethodPost, "/api/customer/bills/generate", map[string]any{}, phoneBCookies, map[string]string{"Idempotency-Key": "bill-gen-key-2-1234"})
	if billRes2.Code != http.StatusCreated {
		t.Fatalf("bill gen 2 failed: %d %s", billRes2.Code, billRes2.Body.String())
	}

	// 11. Wrong payment PIN fails, bill stays unpaid; PIN 1101 succeeds with concurrent duplicate protection.
	badPay := doJSONReq(t, handler, http.MethodPost, "/api/customer/payments/online", OnlinePaymentRequest{
		Method: "GPAY",
		PIN:    "0000",
	}, phoneBCookies, map[string]string{"Idempotency-Key": "pay-bad-12345678"})
	if badPay.Code != http.StatusUnprocessableEntity {
		t.Fatalf("expected 422 on wrong payment PIN, got %d", badPay.Code)
	}

	// Concurrent payment race test with 2 goroutines using different idempotency keys: only ONE must succeed!
	var wg sync.WaitGroup
	codes := make([]int, 2)
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			r := doJSONReq(t, handler, http.MethodPost, "/api/customer/payments/online", OnlinePaymentRequest{
				Method: "GPAY",
				PIN:    "1101",
			}, phoneBCookies, map[string]string{"Idempotency-Key": "pay-race-key-" + int64ToStr(int64(idx+1)) + "-1234"})
			codes[idx] = r.Code
		}(i)
	}
	wg.Wait()
	successCount := 0
	for _, c := range codes {
		if c == http.StatusOK {
			successCount++
		}
	}
	if successCount != 1 {
		t.Fatalf("expected exactly 1 payment success under concurrent race, got codes %v", codes)
	}

	// Immediately after payment, Table 1 must be AVAILABLE!
	floorAfterOnline := doJSONReq(t, handler, http.MethodGet, "/api/counter/floor", nil, cashCookies, nil)
	var floorAfterOnlineEnv struct {
		Data struct {
			Tables []FloorTableSummary `json:"tables"`
		} `json:"data"`
	}
	_ = json.Unmarshal(floorAfterOnline.Body.Bytes(), &floorAfterOnlineEnv)
	if floorAfterOnlineEnv.Data.Tables[0].FloorStatus != FloorStatusAvailable {
		t.Fatalf("expected Table 1 immediately AVAILABLE after payment, got %s", floorAfterOnlineEnv.Data.Tables[0].FloorStatus)
	}
	// Customer can still read their paid receipt!
	receiptRes := doJSONReq(t, handler, http.MethodGet, "/api/customer/session", nil, phoneBCookies, nil)
	if receiptRes.Code != http.StatusOK {
		t.Fatalf("expected customer receipt read to succeed (200), got %d", receiptRes.Code)
	}

	// 12. Table 2 Cash Flow -> immediately AVAILABLE after cash confirmed!
	t2Start := doJSONReq(t, handler, http.MethodPost, "/api/customer/sessions/start", map[string]any{
		"qrToken": t2.QRToken,
		"pin":     "2222",
	}, nil, nil)
	if t2Start.Code != http.StatusCreated {
		t.Fatalf("t2 start failed: %d", t2Start.Code)
	}
	t2Cookies := t2Start.Result().Cookies()
	_ = doJSONReq(t, handler, http.MethodPost, "/api/customer/cart/items", CartItemMutation{MenuItemID: juiceID, Quantity: 2}, t2Cookies, nil)
	_ = doJSONReq(t, handler, http.MethodPost, "/api/customer/orders", map[string]any{}, t2Cookies, map[string]string{"Idempotency-Key": "t2-order-1-123456"})
	t2Bill := doJSONReq(t, handler, http.MethodPost, "/api/customer/bills/generate", map[string]any{}, t2Cookies, map[string]string{"Idempotency-Key": "t2-bill-1-123456"})
	var bill2Env struct {
		Data Bill `json:"data"`
	}
	_ = json.Unmarshal(t2Bill.Body.Bytes(), &bill2Env)

	cashSel := doJSONReq(t, handler, http.MethodPost, "/api/customer/payments/cash", map[string]any{}, t2Cookies, nil)
	if cashSel.Code != http.StatusOK {
		t.Fatalf("cash select failed: %d", cashSel.Code)
	}

	// While awaiting cash, Table 2 floorStatus is still strictly OCCUPIED.
	floorCashWait := doJSONReq(t, handler, http.MethodGet, "/api/counter/floor", nil, cashCookies, nil)
	var floorCashWaitEnv struct {
		Data struct {
			Tables []FloorTableSummary `json:"tables"`
		} `json:"data"`
	}
	_ = json.Unmarshal(floorCashWait.Body.Bytes(), &floorCashWaitEnv)
	if floorCashWaitEnv.Data.Tables[1].FloorStatus != FloorStatusOccupied {
		t.Fatalf("expected Table 2 OCCUPIED while awaiting cash, got %s", floorCashWaitEnv.Data.Tables[1].FloorStatus)
	}

	cashConfirm := doJSONReq(t, handler, http.MethodPost, "/api/counter/bills/"+int64ToStr(bill2Env.Data.ID)+"/confirm-cash", map[string]any{}, cashCookies, map[string]string{
		"X-CSRF-Token":    cashAuth.Data.CSRFToken,
		"Idempotency-Key": "cash-confirm-1-1234",
	})
	if cashConfirm.Code != http.StatusOK {
		t.Fatalf("confirm cash failed: %d %s", cashConfirm.Code, cashConfirm.Body.String())
	}

	// Immediately after cash confirmation, Table 2 must be AVAILABLE and ready for a new guest!
	t2Restart := doJSONReq(t, handler, http.MethodPost, "/api/customer/sessions/start", map[string]any{
		"qrToken": t2.QRToken,
		"pin":     "2222",
	}, nil, nil)
	if t2Restart.Code != http.StatusCreated {
		t.Fatalf("expected Table 2 immediately AVAILABLE for new guest after cash settled, got %d: %s", t2Restart.Code, t2Restart.Body.String())
	}

	// Verify audit logs exist.
	adminLogin := doJSONReq(t, handler, http.MethodPost, "/api/staff/demo-login", map[string]any{"username": "admin"}, nil, nil)
	auditRes := doJSONReq(t, handler, http.MethodGet, "/api/admin/audit-logs?limit=50", nil, adminLogin.Result().Cookies(), nil)
	if auditRes.Code != http.StatusOK {
		t.Fatalf("audit logs status = %d", auditRes.Code)
	}
	var auditEnv struct {
		Data []AuditLogEntry `json:"data"`
	}
	_ = json.Unmarshal(auditRes.Body.Bytes(), &auditEnv)
	if len(auditEnv.Data) < 8 {
		t.Fatalf("expected rich audit trail, got only %d records", len(auditEnv.Data))
	}

	// Verify Cross-Branch Tenant Isolation: create a second branch and ensure branch 1 staff cannot touch branch 2 table.
	var branch2ID, tableB2ID int64
	_ = app.db.QueryRowContext(context.Background(), `
		INSERT INTO branches (organisation_id, name, code) VALUES (1, 'Bengaluru Branch', 'BLR-01') RETURNING id
	`).Scan(&branch2ID)
	_ = app.db.QueryRowContext(context.Background(), `
		INSERT INTO restaurant_tables (organisation_id, branch_id, table_number, label, capacity, qr_token, pin_code)
		VALUES (1, $1, 1, 'BLR Table 1', 4, 'blr-qr-token-test', '4444') RETURNING id
	`, branch2ID).Scan(&tableB2ID)

	crossBranchRes := doJSONReq(t, handler, http.MethodGet, "/api/counter/tables/"+int64ToStr(tableB2ID), nil, cashCookies, nil)
	if crossBranchRes.Code != http.StatusNotFound {
		t.Fatalf("expected 404 when branch 1 cashier accesses branch 2 table, got %d", crossBranchRes.Code)
	}

	// Verify SQL db connection pool stays healthy.
	var dummy sql.NullInt64
	if err := app.db.QueryRowContext(context.Background(), `SELECT 1`).Scan(&dummy); err != nil {
		t.Fatalf("db ping failed: %v", err)
	}
}

func TestWebSocket_RealTimeOrderAndKitchenSync(t *testing.T) {
	app, handler := setupIntegrationApp(t)
	if app == nil {
		return
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go app.wsHub.StartOutboxDispatcher(ctx, app.db)

	srv := httptest.NewServer(handler)
	defer srv.Close()
	wsBase := "ws" + strings.TrimPrefix(srv.URL, "http")

	// 1. Fetch Table 1 QR & start customer session
	res := doJSONReq(t, handler, http.MethodGet, "/api/demo/config", nil, nil, nil)
	var demoEnv struct {
		Data DemoConfigPayload `json:"data"`
	}
	_ = json.Unmarshal(res.Body.Bytes(), &demoEnv)
	t1 := demoEnv.Data.Tables[0]

	startRes := doJSONReq(t, handler, http.MethodPost, "/api/customer/sessions/start", map[string]any{
		"qrToken": t1.QRToken,
		"pin":     "1111",
	}, nil, nil)
	if startRes.Code != http.StatusCreated {
		t.Fatalf("start session failed: %d", startRes.Code)
	}
	custCookies := startRes.Result().Cookies()

	// 2. Sign in Kitchen & Cashier with scoped cookies in same browser model
	kitLogin := doJSONReq(t, handler, http.MethodPost, "/api/staff/demo-login", map[string]any{
		"username": "kitchen",
		"scope":    "kitchen",
	}, nil, map[string]string{"X-Staff-Scope": "kitchen"})
	kitCookies := kitLogin.Result().Cookies()
	var kitAuth struct {
		Data struct {
			CSRFToken string `json:"csrfToken"`
		} `json:"data"`
	}
	_ = json.Unmarshal(kitLogin.Body.Bytes(), &kitAuth)

	cashLogin := doJSONReq(t, handler, http.MethodPost, "/api/staff/demo-login", map[string]any{
		"username": "cashier",
		"scope":    "counter",
	}, nil, map[string]string{"X-Staff-Scope": "counter"})
	cashCookies := cashLogin.Result().Cookies()

	// Helper to dial authenticated WebSocket
	dialWS := func(scope string, cookies []*http.Cookie) *websocket.Conn {
		hdr := http.Header{}
		var parts []string
		for _, c := range cookies {
			parts = append(parts, c.Name+"="+c.Value)
		}
		hdr.Set("Cookie", strings.Join(parts, "; "))
		conn, resp, err := websocket.DefaultDialer.Dial(wsBase+"/ws?scope="+scope, hdr)
		if err != nil {
			status := 0
			if resp != nil {
				status = resp.StatusCode
			}
			t.Fatalf("dial ws %s failed (status=%d): %v", scope, status, err)
		}
		return conn
	}

	kitWS := dialWS("kitchen", kitCookies)
	defer kitWS.Close()
	cashWS := dialWS("cashier", cashCookies)
	defer cashWS.Close()
	custWS := dialWS("customer", custCookies)
	defer custWS.Close()

	// Drain initial SESSION_CREATED / TABLE_STATUS_UPDATED events that occurred before connect
	readEvent := func(conn *websocket.Conn, wantType string) WSMessage {
		_ = conn.SetReadDeadline(time.Now().Add(3 * time.Second))
		for {
			_, raw, err := conn.ReadMessage()
			if err != nil {
				t.Fatalf("expected WS event %s, read failed: %v", wantType, err)
			}
			var msg WSMessage
			if err := json.Unmarshal(raw, &msg); err != nil {
				continue
			}
			if msg.EventType == wantType {
				return msg
			}
		}
	}

	// 3. Customer adds item & submits order -> Kitchen and Cashier MUST receive WS events immediately
	menuRes := doJSONReq(t, handler, http.MethodGet, "/api/customer/menu", nil, custCookies, nil)
	var menuEnv struct {
		Data MenuPayload `json:"data"`
	}
	_ = json.Unmarshal(menuRes.Body.Bytes(), &menuEnv)
	firstItem := menuEnv.Data.Items[0]

	_ = doJSONReq(t, handler, http.MethodPost, "/api/customer/cart/items", CartItemMutation{
		MenuItemID: firstItem.ID,
		Quantity:   1,
	}, custCookies, nil)
	ordRes := doJSONReq(t, handler, http.MethodPost, "/api/customer/orders", map[string]any{}, custCookies, map[string]string{
		"Idempotency-Key": "ws-test-order-1-12345",
	})
	if ordRes.Code != http.StatusCreated {
		t.Fatalf("order submit failed: %d", ordRes.Code)
	}
	var ordEnv struct {
		Data OrderSubmissionResult `json:"data"`
	}
	_ = json.Unmarshal(ordRes.Body.Bytes(), &ordEnv)

	kitMsg := readEvent(kitWS, "NEW_ORDER")
	if int64(kitMsg.Payload["orderId"].(float64)) != ordEnv.Data.Order.ID {
		t.Fatalf("kitchen received wrong orderId: %+v", kitMsg.Payload)
	}
	readEvent(cashWS, "ORDER_CREATED")

	// 4. Kitchen marks order SERVED -> Customer & Cashier MUST receive WS events immediately
	prepRes := doJSONReq(t, handler, http.MethodPost, "/api/kitchen/orders/"+int64ToStr(ordEnv.Data.Order.ID)+"/status", map[string]any{"status": "SERVED"}, kitCookies, map[string]string{
		"X-CSRF-Token":  kitAuth.Data.CSRFToken,
		"X-Staff-Scope": "kitchen",
	})
	if prepRes.Code != http.StatusOK {
		t.Fatalf("kitchen mark served failed: %d %s", prepRes.Code, prepRes.Body.String())
	}

	custMsg := readEvent(custWS, "ORDER_STATUS_UPDATED")
	if custMsg.Payload["status"] != "SERVED" {
		t.Fatalf("expected customer WS SERVED, got %+v", custMsg.Payload)
	}
	readEvent(cashWS, "ORDER_SERVED")
}
