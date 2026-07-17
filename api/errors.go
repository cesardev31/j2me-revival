package api

import "fmt"

// ErrorCode is a stable, machine-readable failure category for frontends.
type ErrorCode string

const (
	ErrorInvalidArgument ErrorCode = "invalid_argument"
	ErrorInvalidState    ErrorCode = "invalid_state"
	ErrorUnsupported     ErrorCode = "unsupported"
	ErrorCorruptPackage  ErrorCode = "corrupt_package"
	ErrorIO              ErrorCode = "io"
	ErrorInternal        ErrorCode = "internal"
)

// Error adds stable classification and operation context to an underlying
// error without exposing implementation details as part of the API contract.
type Error struct {
	Code ErrorCode
	Op   string
	Err  error
}

func (e *Error) Error() string {
	if e == nil {
		return "<nil>"
	}
	if e.Err == nil {
		return fmt.Sprintf("%s: %s", e.Op, e.Code)
	}
	return fmt.Sprintf("%s: %s: %v", e.Op, e.Code, e.Err)
}

func (e *Error) Unwrap() error {
	if e == nil {
		return nil
	}
	return e.Err
}

// NewError constructs a classified API error.
func NewError(code ErrorCode, op string, err error) error {
	return &Error{Code: code, Op: op, Err: err}
}
