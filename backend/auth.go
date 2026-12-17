package main

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"
)

const (
	CustomerCookieName = "fs_customer_session"
	StaffCookieName    = "fs_staff_session"
	CSRFCookieName     = "fs_csrf_token"
)

func staffScopeCookieNames(r *http.Request, explicitScope string) (sessionCookie, csrfCookie string) {
	scope := strings.ToLower(strings.TrimSpace(explicitScope))
	if scope == "" && r != nil {
		scope = strings.ToLower(strings.TrimSpace(r.Header.Get("X-Staff-Scope")))
		if scope == "" {
			scope = strings.ToLower(strings.TrimSpace(r.URL.Query().Get("scope")))
		}
	}
	switch scope {
	case "kitchen":
		return "fs_staff_kitchen", "fs_csrf_kitchen"
	case "counter", "cashier":
		return "fs_staff_counter", "fs_csrf_counter"
	case "admin":
		return "fs_staff_admin", "fs_csrf_admin"
	default:
		return StaffCookieName, CSRFCookieName
	}
}

type CustomerAuthContext struct {
	SessionID      int64
	OrganisationID int64
	BranchID       int64
	TableID        int64
	TableNumber    int
	TableLabel     string
	DeviceID       int64
	SessionStatus  string
}

type StaffAuthContext struct {
	UserID         int64
	OrganisationID int64
	BranchID       int64
	Username       string
	FullName       string
	Role           string
	CSRFToken      string
}

// IdentityProvider is the production authentication boundary for external IdPs (OIDC/SAML/bcrypt store).
type IdentityProvider interface {
	VerifyExternalToken(ctx context.Context, token string) (subject string, err error)
}

type NoopProdIdentityProvider struct{}

func (NoopProdIdentityProvider) VerifyExternalToken(_ context.Context, _ string) (string, error) {
	return "", newAppError(http.StatusNotImplemented, ErrCodeUnauthorized, "Production identity provider is not configured")
}

func hashToken(raw string) string {
	sum := sha256.Sum256([]byte(raw))
	return hex.EncodeToString(sum[:])
}

func constantTimeEqual(a, b string) bool {
	if len(a) != len(b) {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(a), []byte(b)) == 1
}

func setSessionCookie(w http.ResponseWriter, name, value string, ttl time.Duration, httpOnly, secure bool) {
	sameSite := http.SameSiteLaxMode
	http.SetCookie(w, &http.Cookie{
		Name:     name,
		Value:    value,
		Path:     "/",
		MaxAge:   int(ttl.Seconds()),
		Expires:  time.Now().UTC().Add(ttl),
		HttpOnly: httpOnly,
		Secure:   secure,
		SameSite: sameSite,
	})
}

func clearCookie(w http.ResponseWriter, name string, httpOnly, secure bool) {
	http.SetCookie(w, &http.Cookie{
		Name:     name,
		Value:    "",
		Path:     "/",
		MaxAge:   -1,
		Expires:  time.Unix(0, 0).UTC(),
		HttpOnly: httpOnly,
		Secure:   secure,
		SameSite: http.SameSiteLaxMode,
	})
}

// CheckAndRecordPINAttempt enforces server-side rate limiting and lockout on PIN verification.
func CheckPINLockout(ctx context.Context, db *sql.DB, scope, scopeKey string) error {
	var failedCount int
	var lockedUntil sql.NullTime
	err := db.QueryRowContext(ctx, `
		SELECT failed_count, locked_until
		FROM pin_attempts
		WHERE scope = $1 AND scope_key = $2
	`, scope, scopeKey).Scan(&failedCount, &lockedUntil)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return wrapInternal("Failed to verify rate limit state", err)
	}
	if lockedUntil.Valid && time.Now().UTC().Before(lockedUntil.Time) {
		secs := int(time.Until(lockedUntil.Time).Seconds()) + 1
		return newAppError(http.StatusTooManyRequests, ErrCodeRateLimited, fmt.Sprintf("Too many incorrect PIN attempts. Please try again in %d seconds.", secs))
	}
	return nil
}

func RecordPINFailure(ctx context.Context, db *sql.DB, cfg Config, scope, scopeKey string) error {
	var failedCount int
	err := db.QueryRowContext(ctx, `
		INSERT INTO pin_attempts (scope, scope_key, failed_count, last_attempt_at)
		VALUES ($1, $2, 1, NOW())
		ON CONFLICT (scope, scope_key) DO UPDATE
		SET failed_count = CASE
				WHEN pin_attempts.locked_until IS NOT NULL AND pin_attempts.locked_until < NOW() THEN 1
				ELSE pin_attempts.failed_count + 1
			END,
			locked_until = CASE
				WHEN (CASE WHEN pin_attempts.locked_until IS NOT NULL AND pin_attempts.locked_until < NOW() THEN 1 ELSE pin_attempts.failed_count + 1 END) >= $3
				THEN NOW() + ($4 * INTERVAL '1 second')
				ELSE NULL
			END,
			last_attempt_at = NOW()
		RETURNING failed_count
	`, scope, scopeKey, cfg.RateLimitMaxAttempts, int(cfg.RateLimitLockout.Seconds())).Scan(&failedCount)
	if err != nil {
		return wrapInternal("Failed to record PIN attempt", err)
	}
	return nil
}

func ClearPINFailures(ctx context.Context, db *sql.DB, scope, scopeKey string) {
	_, _ = db.ExecContext(ctx, `DELETE FROM pin_attempts WHERE scope = $1 AND scope_key = $2`, scope, scopeKey)
}

func AuthenticateCustomerRequest(ctx context.Context, db *sql.DB, r *http.Request) (*CustomerAuthContext, error) {
	return authenticateCustomer(ctx, db, r, false)
}

func AuthenticateCustomerReceiptRead(ctx context.Context, db *sql.DB, r *http.Request) (*CustomerAuthContext, error) {
	return authenticateCustomer(ctx, db, r, true)
}

func authenticateCustomer(ctx context.Context, db *sql.DB, r *http.Request, allowClosedPaid bool) (*CustomerAuthContext, error) {
	cookie, err := r.Cookie(CustomerCookieName)
	if err != nil || strings.TrimSpace(cookie.Value) == "" {
		return nil, newAppError(http.StatusUnauthorized, ErrCodeUnauthorized, "No active customer table session cookie")
	}

	tokenHash := hashToken(strings.TrimSpace(cookie.Value))
	var auth CustomerAuthContext
	var deviceActive bool
	var revokedAt sql.NullTime
	err = db.QueryRowContext(ctx, `
		SELECT
			ts.id, ts.organisation_id, ts.branch_id, ts.table_id,
			rt.table_number, rt.label,
			sd.id, ts.status, sd.is_active, sd.revoked_at
		FROM session_devices sd
		JOIN table_sessions ts ON ts.id = sd.session_id
		JOIN restaurant_tables rt ON rt.id = ts.table_id
		WHERE sd.token_hash = $1
	`, tokenHash).Scan(
		&auth.SessionID,
		&auth.OrganisationID,
		&auth.BranchID,
		&auth.TableID,
		&auth.TableNumber,
		&auth.TableLabel,
		&auth.DeviceID,
		&auth.SessionStatus,
		&deviceActive,
		&revokedAt,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, newAppError(http.StatusUnauthorized, ErrCodeUnauthorized, "Invalid customer session")
	}
	if err != nil {
		return nil, wrapInternal("Failed to validate customer session", err)
	}

	if !deviceActive || revokedAt.Valid {
		return nil, newAppError(http.StatusUnauthorized, ErrCodeSessionRevoked, "Ordering control for this table has moved to another device")
	}
	if auth.SessionStatus == SessionStatusAbandoned || (auth.SessionStatus == SessionStatusClosed && !allowClosedPaid) {
		return nil, newAppError(http.StatusUnauthorized, ErrCodeSessionRevoked, "This table session has ended")
	}

	_, _ = db.ExecContext(ctx, `UPDATE session_devices SET last_seen_at = NOW() WHERE id = $1`, auth.DeviceID)
	return &auth, nil
}

func AuthenticateStaffRequest(ctx context.Context, db *sql.DB, r *http.Request, requireCSRF bool, allowedRoles ...string) (*StaffAuthContext, error) {
	scopedName, _ := staffScopeCookieNames(r, "")
	cookie, err := r.Cookie(scopedName)
	if (err != nil || strings.TrimSpace(cookie.Value) == "") && scopedName != StaffCookieName {
		cookie, err = r.Cookie(StaffCookieName)
	}
	if err != nil || strings.TrimSpace(cookie.Value) == "" {
		return nil, newAppError(http.StatusUnauthorized, ErrCodeUnauthorized, "Staff authentication required")
	}

	tokenHash := hashToken(strings.TrimSpace(cookie.Value))
	var auth StaffAuthContext
	var expiresAt time.Time
	var revokedAt sql.NullTime
	var userActive bool

	err = db.QueryRowContext(ctx, `
		SELECT
			u.id, u.organisation_id, u.branch_id, u.username, u.full_name, u.role, u.is_active,
			ss.csrf_token, ss.expires_at, ss.revoked_at
		FROM staff_sessions ss
		JOIN users u ON u.id = ss.user_id
		WHERE ss.token_hash = $1
	`, tokenHash).Scan(
		&auth.UserID,
		&auth.OrganisationID,
		&auth.BranchID,
		&auth.Username,
		&auth.FullName,
		&auth.Role,
		&userActive,
		&auth.CSRFToken,
		&expiresAt,
		&revokedAt,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, newAppError(http.StatusUnauthorized, ErrCodeUnauthorized, "Invalid staff session")
	}
	if err != nil {
		return nil, wrapInternal("Failed to verify staff session", err)
	}
	if !userActive || revokedAt.Valid || time.Now().UTC().After(expiresAt) {
		return nil, newAppError(http.StatusUnauthorized, ErrCodeUnauthorized, "Staff session has expired or been revoked")
	}

	if requireCSRF {
		csrfHdr := strings.TrimSpace(r.Header.Get("X-CSRF-Token"))
		if csrfHdr == "" || !constantTimeEqual(csrfHdr, auth.CSRFToken) {
			return nil, newAppError(http.StatusForbidden, ErrCodeForbidden, "Invalid or missing CSRF token")
		}
	}

	if len(allowedRoles) > 0 {
		matched := false
		for _, role := range allowedRoles {
			if auth.Role == role {
				matched = true
				break
			}
		}
		if !matched {
			return nil, newAppError(http.StatusForbidden, ErrCodeForbidden, "You do not have permission to perform this action")
		}
	}

	return &auth, nil
}
