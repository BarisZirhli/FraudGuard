package memory

import (
	"context"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/fraudguard/rule-engine/internal/domain"
)

// BlocklistRepository is a thread-safe in-memory implementation of domain.BlocklistRepository.
type BlocklistRepository struct {
	mu      sync.RWMutex
	entries map[string]domain.BlocklistEntry
}

// NewBlocklistRepository creates a BlocklistRepository.
func NewBlocklistRepository() *BlocklistRepository {
	return &BlocklistRepository{
		entries: make(map[string]domain.BlocklistEntry),
	}
}

func compositeKey(bType domain.BlocklistType, value string) string {
	return string(bType) + ":" + strings.TrimSpace(value)
}

func (b *BlocklistRepository) List(_ context.Context) ([]domain.BlocklistEntry, error) {
	b.mu.RLock()
	defer b.mu.RUnlock()

	out := make([]domain.BlocklistEntry, 0, len(b.entries))
	for _, entry := range b.entries {
		out = append(out, entry)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Type == out[j].Type {
			return out[i].Value < out[j].Value
		}
		return out[i].Type < out[j].Type
	})
	return out, nil
}

func (b *BlocklistRepository) IsBlocked(_ context.Context, bType domain.BlocklistType, value string) (domain.BlocklistEntry, bool, error) {
	if strings.TrimSpace(value) == "" {
		return domain.BlocklistEntry{}, false, nil
	}
	b.mu.RLock()
	defer b.mu.RUnlock()

	entry, ok := b.entries[compositeKey(bType, value)]
	return entry, ok, nil
}

func (b *BlocklistRepository) Add(_ context.Context, entry domain.BlocklistEntry) (domain.BlocklistEntry, error) {
	b.mu.Lock()
	defer b.mu.Unlock()

	entry.Value = strings.TrimSpace(entry.Value)
	if entry.CreatedAt.IsZero() {
		entry.CreatedAt = time.Now().UTC()
	}
	b.entries[compositeKey(entry.Type, entry.Value)] = entry
	return entry, nil
}

func (b *BlocklistRepository) Remove(_ context.Context, bType domain.BlocklistType, value string) error {
	b.mu.Lock()
	defer b.mu.Unlock()

	delete(b.entries, compositeKey(bType, value))
	return nil
}
