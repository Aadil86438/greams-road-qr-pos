package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/gorilla/websocket"
)

const (
	wsWriteWait      = 10 * time.Second
	wsPongWait       = 45 * time.Second
	wsPingPeriod     = 20 * time.Second
	wsMaxMessageSize = 4096
)

type WSMessage struct {
	EventID   int64          `json:"eventId"`
	Channel   string         `json:"channel"`
	EventType string         `json:"eventType"`
	BranchID  int64          `json:"branchId"`
	SessionID *int64         `json:"sessionId,omitempty"`
	Payload   map[string]any `json:"payload"`
	Timestamp time.Time      `json:"timestamp"`
}

// EventBroker defines the boundary for real-time event broadcasting
// (in-process hub now; Redis/NATS PubSub adapter for multi-instance scaling later).
type EventBroker interface {
	Publish(msg WSMessage)
}

type wsClient struct {
	hub       *WSHub
	conn      *websocket.Conn
	send      chan []byte
	topicKeys []string
}

type WSHub struct {
	mu      sync.RWMutex
	topics  map[string]map[*wsClient]struct{}
	notify  chan struct{}
	allowed map[string]bool
}

func NewWSHub(allowedOrigins []string) *WSHub {
	allowed := make(map[string]bool, len(allowedOrigins))
	for _, o := range allowedOrigins {
		allowed[o] = true
	}
	return &WSHub{
		topics:  make(map[string]map[*wsClient]struct{}),
		notify:  make(chan struct{}, 64),
		allowed: allowed,
	}
}

func (h *WSHub) TriggerOutboxDispatch() {
	select {
	case h.notify <- struct{}{}:
	default:
	}
}

func (h *WSHub) register(c *wsClient) {
	h.mu.Lock()
	defer h.mu.Unlock()
	for _, key := range c.topicKeys {
		if h.topics[key] == nil {
			h.topics[key] = make(map[*wsClient]struct{})
		}
		h.topics[key][c] = struct{}{}
	}
}

func (h *WSHub) unregister(c *wsClient) {
	h.mu.Lock()
	defer h.mu.Unlock()
	for _, key := range c.topicKeys {
		if subs, ok := h.topics[key]; ok {
			delete(subs, c)
			if len(subs) == 0 {
				delete(h.topics, key)
			}
		}
	}
	close(c.send)
}

func (h *WSHub) Publish(msg WSMessage) {
	raw, err := json.Marshal(msg)
	if err != nil {
		slog.Error("ws marshal message failed", "error", err)
		return
	}

	var keys []string
	switch msg.Channel {
	case "customer":
		if msg.SessionID != nil {
			keys = append(keys, topicCustomerSession(*msg.SessionID))
		}
	case "kitchen":
		keys = append(keys, topicBranchChannel(msg.BranchID, "kitchen"))
	case "cashier":
		keys = append(keys, topicBranchChannel(msg.BranchID, "cashier"))
	case "admin":
		keys = append(keys, topicBranchChannel(msg.BranchID, "admin"))
	}

	h.mu.RLock()
	defer h.mu.RUnlock()
	seen := make(map[*wsClient]bool)
	for _, key := range keys {
		for client := range h.topics[key] {
			if seen[client] {
				continue
			}
			seen[client] = true
			select {
			case client.send <- raw:
			default:
				// Slow consumer buffer full; connection will close on write error/timeout.
			}
		}
	}
}

func topicCustomerSession(sessionID int64) string {
	return "customer:session:" + int64ToStr(sessionID)
}

func topicBranchChannel(branchID int64, channel string) string {
	return "branch:" + int64ToStr(branchID) + ":" + channel
}

func int64ToStr(v int64) string {
	if v == 0 {
		return "0"
	}
	neg := v < 0
	if neg {
		v = -v
	}
	var buf [20]byte
	i := len(buf)
	for v > 0 {
		i--
		buf[i] = byte('0' + v%10)
		v /= 10
	}
	if neg {
		i--
		buf[i] = '-'
	}
	return string(buf[i:])
}

// StartOutboxDispatcher polls and dispatches committed outbox events cleanly until ctx is cancelled.
func (h *WSHub) StartOutboxDispatcher(ctx context.Context, db *sql.DB) {
	ticker := time.NewTicker(400 * time.Millisecond)
	defer ticker.Stop()

	for {
		h.dispatchBatch(ctx, db)
		select {
		case <-ctx.Done():
			return
		case <-h.notify:
		case <-ticker.C:
		}
	}
}

func (h *WSHub) dispatchBatch(ctx context.Context, db *sql.DB) {
	qCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()

	tx, err := db.BeginTx(qCtx, nil)
	if err != nil {
		return
	}
	defer func() {
		_ = tx.Rollback()
	}()

	rows, err := tx.QueryContext(qCtx, `
		SELECT id, branch_id, session_id, channel, event_type, payload, created_at
		FROM outbox_events
		WHERE published_at IS NULL
		ORDER BY id ASC
		LIMIT 100
		FOR UPDATE SKIP LOCKED
	`)
	if err != nil {
		return
	}

	type outboxRow struct {
		msg WSMessage
	}
	var batch []outboxRow
	var ids []int64

	for rows.Next() {
		var id, branchID int64
		var sessionID sql.NullInt64
		var channel, eventType string
		var payloadBytes []byte
		var createdAt time.Time
		if scanErr := rows.Scan(&id, &branchID, &sessionID, &channel, &eventType, &payloadBytes, &createdAt); scanErr != nil {
			_ = rows.Close()
			return
		}
		payload := map[string]any{}
		_ = json.Unmarshal(payloadBytes, &payload)
		var sidPtr *int64
		if sessionID.Valid {
			v := sessionID.Int64
			sidPtr = &v
		}
		ids = append(ids, id)
		batch = append(batch, outboxRow{
			msg: WSMessage{
				EventID:   id,
				Channel:   channel,
				EventType: eventType,
				BranchID:  branchID,
				SessionID: sidPtr,
				Payload:   payload,
				Timestamp: createdAt.UTC(),
			},
		})
	}
	_ = rows.Close()
	if len(ids) == 0 {
		return
	}

	if _, err := tx.ExecContext(qCtx, `UPDATE outbox_events SET published_at = NOW() WHERE id = ANY($1)`, Int64Array(ids)); err != nil {
		slog.Error("outbox mark published failed", "error", err)
		return
	}
	if err := tx.Commit(); err != nil {
		slog.Error("outbox commit failed", "error", err)
		return
	}

	for _, item := range batch {
		h.Publish(item.msg)
	}
}

func (app *App) handleWebSocket(w http.ResponseWriter, r *http.Request) {
	scope := strings.TrimSpace(r.URL.Query().Get("scope"))
	var topics []string

	switch scope {
	case "customer":
		custAuth, err := AuthenticateCustomerRequest(r.Context(), app.db, r)
		if err != nil {
			writeErrorJSON(w, r, err)
			return
		}
		topics = []string{topicCustomerSession(custAuth.SessionID)}

	case "kitchen":
		staffAuth, err := AuthenticateStaffRequest(r.Context(), app.db, r, false, RoleKitchen, RoleManager, RoleAdmin)
		if err != nil {
			writeErrorJSON(w, r, err)
			return
		}
		topics = []string{topicBranchChannel(staffAuth.BranchID, "kitchen")}

	case "cashier":
		staffAuth, err := AuthenticateStaffRequest(r.Context(), app.db, r, false, RoleCashier, RoleWaiter, RoleManager, RoleAdmin)
		if err != nil {
			writeErrorJSON(w, r, err)
			return
		}
		topics = []string{topicBranchChannel(staffAuth.BranchID, "cashier")}

	case "admin":
		staffAuth, err := AuthenticateStaffRequest(r.Context(), app.db, r, false, RoleAdmin, RoleManager)
		if err != nil {
			writeErrorJSON(w, r, err)
			return
		}
		topics = []string{topicBranchChannel(staffAuth.BranchID, "admin")}

	default:
		writeErrorJSON(w, r, newAppError(http.StatusBadRequest, ErrCodeValidation, "Invalid WebSocket scope"))
		return
	}

	upgrader := websocket.Upgrader{
		ReadBufferSize:  1024,
		WriteBufferSize: 4096,
		CheckOrigin: func(req *http.Request) bool {
			origin := strings.TrimSpace(req.Header.Get("Origin"))
			if origin == "" {
				return true
			}
			if app.wsHub.allowed[origin] {
				return true
			}
			// Allow Vite proxy same-host origins in local dev
			return strings.HasSuffix(origin, "://"+req.Host)
		},
	}

	conn, err := upgrader.Upgrade(w, r, nil)
	if err != nil {
		slog.Warn("websocket upgrade failed", "scope", scope, "error", err)
		return
	}

	client := &wsClient{
		hub:       app.wsHub,
		conn:      conn,
		send:      make(chan []byte, 64),
		topicKeys: topics,
	}
	app.wsHub.register(client)
	slog.Info("websocket client connected", "scope", scope, "topics", topics)

	go client.writePump()
	go client.readPump()
}

func (c *wsClient) readPump() {
	defer func() {
		c.hub.unregister(c)
		_ = c.conn.Close()
	}()
	c.conn.SetReadLimit(wsMaxMessageSize)
	_ = c.conn.SetReadDeadline(time.Now().Add(wsPongWait))
	c.conn.SetPongHandler(func(string) error {
		return c.conn.SetReadDeadline(time.Now().Add(wsPongWait))
	})
	for {
		if _, _, err := c.conn.ReadMessage(); err != nil {
			break
		}
	}
}

func (c *wsClient) writePump() {
	ticker := time.NewTicker(wsPingPeriod)
	defer func() {
		ticker.Stop()
		_ = c.conn.Close()
	}()
	for {
		select {
		case msg, ok := <-c.send:
			_ = c.conn.SetWriteDeadline(time.Now().Add(wsWriteWait))
			if !ok {
				_ = c.conn.WriteMessage(websocket.CloseMessage, []byte{})
				return
			}
			if err := c.conn.WriteMessage(websocket.TextMessage, msg); err != nil {
				return
			}
		case <-ticker.C:
			_ = c.conn.SetWriteDeadline(time.Now().Add(wsWriteWait))
			if err := c.conn.WriteMessage(websocket.PingMessage, nil); err != nil {
				return
			}
		}
	}
}
