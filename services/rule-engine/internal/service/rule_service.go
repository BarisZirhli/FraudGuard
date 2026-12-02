package service

import (
	"context"
	"errors"
	"strings"

	"github.com/fraudguard/rule-engine/internal/domain"
)

var (
	// ErrInvalidInput indicates missing or invalid fields in a management request.
	ErrInvalidInput = errors.New("invalid input")
)

// RuleManagementService provides CRUD operations for rules and blocklist entries.
type RuleManagementService struct {
	rules     domain.RuleRepository
	blocklist domain.BlocklistRepository
}

// NewRuleManagementService creates a RuleManagementService.
func NewRuleManagementService(rules domain.RuleRepository, blocklist domain.BlocklistRepository) *RuleManagementService {
	return &RuleManagementService{
		rules:     rules,
		blocklist: blocklist,
	}
}

func (s *RuleManagementService) ListRules(ctx context.Context) ([]domain.Rule, error) {
	return s.rules.List(ctx)
}

func (s *RuleManagementService) UpsertRule(ctx context.Context, rule domain.Rule) (domain.Rule, error) {
	if strings.TrimSpace(rule.ID) == "" || strings.TrimSpace(rule.Name) == "" {
		return domain.Rule{}, fmtInvalid("rule id and name are required")
	}
	if rule.Layer == "" {
		rule.Layer = domain.Layer1Domain
	}
	if rule.Action == "" {
		rule.Action = domain.ActionStepUp
	}
	return s.rules.Upsert(ctx, rule)
}

func (s *RuleManagementService) SetRuleEnabled(ctx context.Context, id string, enabled bool) (domain.Rule, error) {
	if strings.TrimSpace(id) == "" {
		return domain.Rule{}, fmtInvalid("rule id is required")
	}
	return s.rules.SetEnabled(ctx, id, enabled)
}

func (s *RuleManagementService) ListBlocklist(ctx context.Context) ([]domain.BlocklistEntry, error) {
	return s.blocklist.List(ctx)
}

func (s *RuleManagementService) AddBlocklistEntry(ctx context.Context, entry domain.BlocklistEntry) (domain.BlocklistEntry, error) {
	if strings.TrimSpace(entry.Value) == "" {
		return domain.BlocklistEntry{}, fmtInvalid("blocklist value is required")
	}
	switch entry.Type {
	case domain.BlocklistCardToken, domain.BlocklistMerchantID, domain.BlocklistDeviceHash, domain.BlocklistCountry:
	default:
		return domain.BlocklistEntry{}, fmtInvalid("unsupported blocklist type")
	}
	return s.blocklist.Add(ctx, entry)
}

func (s *RuleManagementService) RemoveBlocklistEntry(ctx context.Context, bType domain.BlocklistType, value string) error {
	if strings.TrimSpace(value) == "" {
		return fmtInvalid("blocklist value is required")
	}
	return s.blocklist.Remove(ctx, bType, value)
}

func fmtInvalid(msg string) error {
	return errors.Join(ErrInvalidInput, errors.New(msg))
}
