package printer

import "fmt"

// Kind classifies a printer HTTP failure without collapsing the cause.
type Kind int

const (
	KindNetwork Kind = iota + 1
	KindTimeout
	KindCanceled
	KindHTTPStatus
	KindJSON
	KindShape
	KindTooLarge
	KindConfig
	KindProtocol
	KindLocal
)

// Error is a typed printer-client failure. Raw is the response body when one
// was read, including shape and JSON failures, so a sibling call can still
// be reported.
type Error struct {
	Kind   Kind
	Op     string
	URL    string
	Status int
	Raw    []byte
	Err    error
}

func (e *Error) Error() string {
	if e == nil {
		return "printer: nil error"
	}
	switch e.Kind {
	case KindHTTPStatus:
		return fmt.Sprintf("printer: %s: HTTP %d", e.Op, e.Status)
	case KindTimeout:
		return fmt.Sprintf("printer: %s: timeout", e.Op)
	case KindCanceled:
		return fmt.Sprintf("printer: %s: canceled", e.Op)
	case KindJSON:
		return fmt.Sprintf("printer: %s: malformed JSON", e.Op)
	case KindShape:
		return fmt.Sprintf("printer: %s: unexpected JSON shape", e.Op)
	case KindTooLarge:
		return fmt.Sprintf("printer: %s: response exceeds %d bytes", e.Op, MaxBody)
	case KindProtocol:
		if e.Err != nil {
			return fmt.Sprintf("printer: %s: protocol error: %s", e.Op, e.Err.Error())
		}
		return fmt.Sprintf("printer: %s: protocol error", e.Op)
	case KindLocal:
		if e.Err != nil {
			return fmt.Sprintf("printer: %s", e.Err.Error())
		}
		return "printer: local file error"
	case KindConfig:
		if e.Err != nil {
			return fmt.Sprintf("printer: %s", e.Err.Error())
		}
		return "printer: invalid configuration"
	default:
		if e.Err != nil {
			return fmt.Sprintf("printer: %s: %s", e.Op, e.Err.Error())
		}
		return fmt.Sprintf("printer: %s: network error", e.Op)
	}
}

func (e *Error) Unwrap() error {
	if e == nil {
		return nil
	}
	return e.Err
}

// Is reports whether target is an *Error of the same kind. A non-zero Status or
// a non-empty Op on target must match. Wrapped causes are still compared by
// errors.Is through Unwrap.
func (e *Error) Is(target error) bool {
	other, ok := target.(*Error)
	if !ok || other == nil || e == nil || other.Kind == 0 || other.Kind != e.Kind {
		return false
	}
	if other.Op != "" && other.Op != e.Op {
		return false
	}
	if other.Status != 0 && other.Status != e.Status {
		return false
	}
	return true
}
