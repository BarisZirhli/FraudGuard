package domain

import "context"

// RuleRepository defines persistence operations for fraud rules.
type RuleRepository interface {
	List(ctx context.Context) ([]Rule, error)
	GetByID(ctx context.Context, id string) (Rule, error)
	Upsert(ctx context.Context, rule Rule) (Rule, error)
	SetEnabled(ctx context.Context, id string, enabled bool) (Rule, error)
}

// BlocklistRepository defines persistence operations for Layer 0 blocklists.
type BlocklistRepository interface {
	List(ctx context.Context) ([]BlocklistEntry, error)
	IsBlocked(ctx context.Context, bType BlocklistType, value string) (BlocklistEntry, bool, error)
	Add(ctx context.Context, entry BlocklistEntry) (BlocklistEntry, error)
	Remove(ctx context.Context, bType BlocklistType, value string) error
}
