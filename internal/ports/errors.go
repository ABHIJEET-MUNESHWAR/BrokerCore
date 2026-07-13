package ports

import "errors"

// Repository sentinel errors. Adapters return these; the application layer and
// transport adapters branch on them with errors.Is and map to status codes.
var (
	// ErrNotFound indicates the requested aggregate does not exist.
	ErrNotFound = errors.New("not found")
	// ErrDuplicate indicates a primary-key/idempotency collision on insert.
	ErrDuplicate = errors.New("duplicate")
	// ErrVersionConflict indicates an optimistic-concurrency version mismatch.
	ErrVersionConflict = errors.New("version conflict")
)
