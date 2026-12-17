package main

import (
	"bufio"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net"
	"net/http"
	"runtime/debug"
	"strings"
	"time"
)

type ctxKey string

const (
	ctxRequestID ctxKey = "requestId"
)

type responseRecorder struct {
	http.ResponseWriter
	status int
}

func (rw *responseRecorder) WriteHeader(code int) {
	rw.status = code
	rw.ResponseWriter.WriteHeader(code)
}

func (rw *responseRecorder) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	hj, ok := rw.ResponseWriter.(http.Hijacker)
	if !ok {
		return nil, nil, errors.New("underlying ResponseWriter does not implement http.Hijacker")
	}
	return hj.Hijack()
}

func (rw *responseRecorder) Flush() {
	if fl, ok := rw.ResponseWriter.(http.Flusher); ok {
		fl.Flush()
	}
}

// RequestContextMiddleware attaches request IDs, CORS headers, panic recovery,
// size limits, and request timeouts (skipping deadline on /ws upgrades).
func (app *App) RequestContextMiddleware(next http.Handler) http.Handler {
	allowedSet := make(map[string]bool, len(app.cfg.AllowedOrigins))
	for _, o := range app.cfg.AllowedOrigins {
		allowedSet[o] = true
	}

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		reqID := strings.TrimSpace(r.Header.Get("X-Request-ID"))
		if reqID == "" {
			if rnd, err := generateRandomHex(8); err == nil {
				reqID = "req_" + rnd
			} else {
				reqID = "req_unknown"
			}
		}
		w.Header().Set("X-Request-ID", reqID)

		// Explicit origin CORS (never wildcard with credentials)
		origin := strings.TrimSpace(r.Header.Get("Origin"))
		if origin != "" && allowedSet[origin] {
			w.Header().Set("Access-Control-Allow-Origin", origin)
			w.Header().Set("Vary", "Origin")
			w.Header().Set("Access-Control-Allow-Credentials", "true")
			w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PUT, PATCH, DELETE, OPTIONS")
			w.Header().Set("Access-Control-Allow-Headers", "Content-Type, X-Request-ID, X-CSRF-Token, X-Staff-Scope, Idempotency-Key, Accept")
		}

		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}

		// Security headers
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("X-Frame-Options", "DENY")

		ctx := context.WithValue(r.Context(), ctxRequestID, reqID)
		isWS := r.URL.Path == "/ws"
		if !isWS {
			var cancel context.CancelFunc
			ctx, cancel = context.WithTimeout(ctx, 30*time.Second)
			defer cancel()
			r.Body = http.MaxBytesReader(w, r.Body, 1<<20) // 1 MB limit
		}
		r = r.WithContext(ctx)

		rec := &responseRecorder{ResponseWriter: w, status: http.StatusOK}

		defer func() {
			if recov := recover(); recov != nil {
				slog.Error("panic recovered",
					"requestId", reqID,
					"path", r.URL.Path,
					"panic", recov,
					"stack", string(debug.Stack()),
				)
				if !isWS {
					writeErrorJSON(rec, r, wrapInternal("An unexpected error occurred", nil))
				}
			}
		}()

		next.ServeHTTP(rec, r)

		if !isWS {
			slog.Info("http_request",
				"requestId", reqID,
				"method", r.Method,
				"path", r.URL.Path,
				"status", rec.status,
				"durationMs", time.Since(start).Milliseconds(),
			)
		}
	})
}

func requestIDFromContext(ctx context.Context) string {
	if v, ok := ctx.Value(ctxRequestID).(string); ok && v != "" {
		return v
	}
	return "req_unknown"
}

func decodeJSONBody(r *http.Request, dst any) error {
	body, err := io.ReadAll(r.Body)
	if err != nil {
		return newAppError(http.StatusBadRequest, ErrCodeValidation, "Failed to read request body")
	}
	if len(strings.TrimSpace(string(body))) == 0 {
		return newAppError(http.StatusBadRequest, ErrCodeValidation, "Request body cannot be empty")
	}
	if err := json.Unmarshal(body, dst); err != nil {
		return newAppError(http.StatusBadRequest, ErrCodeValidation, "Invalid JSON payload")
	}
	return nil
}

func readRawBodyAndHash(r *http.Request, dst any) (string, error) {
	body, err := io.ReadAll(r.Body)
	if err != nil {
		return "", newAppError(http.StatusBadRequest, ErrCodeValidation, "Failed to read request body")
	}
	if len(strings.TrimSpace(string(body))) == 0 {
		return "", newAppError(http.StatusBadRequest, ErrCodeValidation, "Request body cannot be empty")
	}
	if err := json.Unmarshal(body, dst); err != nil {
		return "", newAppError(http.StatusBadRequest, ErrCodeValidation, "Invalid JSON payload")
	}
	sum := sha256.Sum256(body)
	return hex.EncodeToString(sum[:]), nil
}

func writeJSON(w http.ResponseWriter, r *http.Request, status int, data any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	env := map[string]any{
		"status": "success",
		"code":   status,
		"data":   data,
		"meta": map[string]any{
			"requestId": requestIDFromContext(r.Context()),
			"timestamp": time.Now().UTC().Format(time.RFC3339),
		},
	}
	if err := json.NewEncoder(w).Encode(env); err != nil {
		slog.Error("encode response failed", "error", err)
	}
}

func writeErrorJSON(w http.ResponseWriter, r *http.Request, err error) {
	appErr := asAppError(err)
	if appErr.HTTPStatus >= 500 {
		slog.Error("server error",
			"requestId", requestIDFromContext(r.Context()),
			"code", appErr.Code,
			"error", appErr.Err,
		)
	}
	details := appErr.Details
	if details == nil {
		details = []any{}
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(appErr.HTTPStatus)
	env := map[string]any{
		"status": "error",
		"code":   appErr.HTTPStatus,
		"error": map[string]any{
			"errorCode": appErr.Code,
			"message":   appErr.Message,
			"details":   details,
		},
		"meta": map[string]any{
			"requestId": requestIDFromContext(r.Context()),
			"timestamp": time.Now().UTC().Format(time.RFC3339),
		},
	}
	_ = json.NewEncoder(w).Encode(env)
}
