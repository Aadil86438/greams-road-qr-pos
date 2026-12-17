package main

import (
	"errors"
	"net/http"
)

const (
	ErrCodeValidation       = "ERR_VAL_001"
	ErrCodeUnauthorized     = "ERR_AUTH_001"
	ErrCodeSessionConflict  = "ERR_AUTH_002"
	ErrCodeSessionRevoked   = "ERR_AUTH_003"
	ErrCodeForbidden        = "ERR_AUTH_004"
	ErrCodeRateLimited      = "ERR_AUTH_005"
	ErrCodeInvalidPIN       = "ERR_AUTH_006"
	ErrCodeNotFound         = "ERR_DB_001"
	ErrCodeConflict         = "ERR_DB_002"
	ErrCodeIdempotency      = "ERR_DB_003"
	ErrCodeVersionConflict  = "ERR_DB_004"
	ErrCodeInvalidState     = "ERR_BIZ_001"
	ErrCodeItemUnavailable  = "ERR_BIZ_002"
	ErrCodeUnsubmittedCart  = "ERR_BIZ_003"
	ErrCodePaymentDeclined  = "ERR_BIZ_004"
	ErrCodePaymentLocked    = "ERR_BIZ_005"
	ErrCodeInternal         = "ERR_SYS_001"
)

// AppError represents a domain or validation error safe to return to HTTP clients.
type AppError struct {
	HTTPStatus int
	Code       string
	Message    string
	Details    any
	Err        error
}

func (e *AppError) Error() string {
	if e.Err != nil {
		return e.Message + ": " + e.Err.Error()
	}
	return e.Message
}

func (e *AppError) Unwrap() error {
	return e.Err
}

func newAppError(status int, code, msg string, details ...any) *AppError {
	var det any
	if len(details) > 0 {
		det = details[0]
	}
	return &AppError{
		HTTPStatus: status,
		Code:       code,
		Message:    msg,
		Details:    det,
	}
}

func wrapInternal(msg string, err error) *AppError {
	return &AppError{
		HTTPStatus: http.StatusInternalServerError,
		Code:       ErrCodeInternal,
		Message:    msg,
		Err:        err,
	}
}

func asAppError(err error) *AppError {
	var appErr *AppError
	if errors.As(err, &appErr) {
		return appErr
	}
	return &AppError{
		HTTPStatus: http.StatusInternalServerError,
		Code:       ErrCodeInternal,
		Message:    "An unexpected server error occurred",
		Err:        err,
	}
}
