package conversation

import "errors"

var ErrReadOnly = errors.New("conversation is read-only")

type readOnlyError struct{ reason string }

func (e readOnlyError) Error() string { return e.reason }
func (e readOnlyError) Unwrap() error { return ErrReadOnly }

// Reason is suitable for display; callers classify write failures with ErrReadOnly.
func (d Document) Reason() string {
	if !d.ReadOnly {
		return ""
	}
	if d.readOnlyReason != "" {
		return d.readOnlyReason
	}
	return "Conversation is read-only"
}

func (d Document) WriteError() error {
	if !d.ReadOnly {
		return nil
	}
	return readOnlyError{reason: d.Reason()}
}
