package audit

import "context"

// Repository defines data access contract for audit logs.
type Repository interface {
	List(ctx context.Context, category string, limit int) ([]AuditLog, error)
	Create(ctx context.Context, log AuditLog) error
}

// ListFilter describes optional filters and pagination for audit queries.
type ListFilter struct {
	Category string
	Action   string
	Actor    string
	Status   string
	From     string
	To       string
	Limit    int
	Offset   int
}

// FilteredRepository is an optional repository capability for filtered,
// paginated audit listing. Repositories that do not implement it fall back to
// in-memory filtering of List results.
type FilteredRepository interface {
	ListFiltered(ctx context.Context, filter ListFilter) ([]AuditLog, int, error)
}
