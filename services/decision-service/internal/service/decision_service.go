package service

import (
	"context"
	"log/slog"
	"strings"
	"time"

	"github.com/fraudguard/decision-service/internal/domain"
)

// Timeouts configures per-hop context deadline budgets for the synchronous authorization path.
type Timeouts struct {
	RuleTimeout    time.Duration
	FeatureTimeout time.Duration
	ScoringTimeout time.Duration
}

// DefaultTimeouts returns sensible low-latency SLA budgets.
func DefaultTimeouts() Timeouts {
	return Timeouts{
		RuleTimeout:    25 * time.Millisecond,
		FeatureTimeout: 35 * time.Millisecond,
		ScoringTimeout: 60 * time.Millisecond,
	}
}

// DecisionService orchestrates pre-ML rule short-circuiting, feature enrichment, and ONNX scoring.
type DecisionService struct {
	rules    domain.RuleClient
	features domain.FeatureClient
	scoring  domain.ScoringClient
	idem     domain.IdempotencyStore
	cb       *domain.CircuitBreaker
	timeouts Timeouts
	logger   *slog.Logger
}

// NewDecisionService constructs a DecisionService with resilience primitives.
func NewDecisionService(
	rules domain.RuleClient,
	features domain.FeatureClient,
	scoring domain.ScoringClient,
	idem domain.IdempotencyStore,
	cb *domain.CircuitBreaker,
	timeouts Timeouts,
	logger *slog.Logger,
) *DecisionService {
	if logger == nil {
		logger = slog.Default()
	}
	if timeouts.RuleTimeout <= 0 {
		timeouts = DefaultTimeouts()
	}
	return &DecisionService{
		rules:    rules,
		features: features,
		scoring:  scoring,
		idem:     idem,
		cb:       cb,
		timeouts: timeouts,
		logger:   logger,
	}
}

// Authorize executes the hybrid FraudGuard decision pipeline and returns a sanitized DTO.
func (s *DecisionService) Authorize(ctx context.Context, req domain.AuthorizeRequestDTO) (domain.AuthorizeResponseDTO, error) {
	reqID := domain.RequestIDFromContext(ctx)
	maskedCard := domain.MaskToken(req.CardToken)

	// 1. Idempotency check
	if s.idem != nil {
		if cached, ok := s.idem.Get(ctx, req.TransactionID); ok {
			s.logger.Info("idempotency cache hit",
				"request_id", reqID,
				"transaction_id", req.TransactionID,
				"card_token", maskedCard,
			)
			return cached, nil
		}
	}

	// 2. Layer 0 Pre-Check (skip Feature & ML if hard-declined)
	preCtx, preCancel := context.WithTimeout(ctx, s.timeouts.RuleTimeout)
	preRes, err := s.rules.EvaluatePreCheck(preCtx, req.ToPreCheckRequest())
	preCancel()
	if err != nil {
		s.logger.Warn("layer0 pre-check failed, continuing pipeline",
			"request_id", reqID,
			"transaction_id", req.TransactionID,
			"error", err,
		)
	} else if preRes.HardDecline || strings.EqualFold(preRes.RecommendedAction, "DECLINE") {
		s.logger.Info("short-circuit decline at layer0",
			"request_id", reqID,
			"transaction_id", req.TransactionID,
			"card_token", maskedCard,
		)
		resp := domain.NewAuthorizeResponseDTO(req.TransactionID, domain.DecisionDecline, "L5_DECLINE_BLOCK")
		s.cacheResult(ctx, req.TransactionID, resp)
		return resp, nil
	}

	// 3. Feature extraction (graceful degradation to empty feature map on failure)
	feats := map[string]float64{}
	if s.features != nil {
		featCtx, featCancel := context.WithTimeout(ctx, s.timeouts.FeatureTimeout)
		featRes, featErr := s.features.ExtractFeatures(featCtx, domain.FeatureRequestDTO{Transaction: req})
		featCancel()
		if featErr != nil {
			s.logger.Warn("feature-service unavailable, falling back to stateless evaluation",
				"request_id", reqID,
				"transaction_id", req.TransactionID,
				"error", featErr,
			)
		} else if featRes.Features != nil {
			feats = featRes.Features
		}
	}

	// 4. Layer 1 Rules (short-circuit DECLINE before ML scoring)
	ruleCtx, ruleCancel := context.WithTimeout(ctx, s.timeouts.RuleTimeout)
	ruleRes, ruleErr := s.rules.EvaluateFull(ruleCtx, domain.RuleEngineEvalRequestDTO{
		Transaction: req,
		Features:    feats,
	})
	ruleCancel()
	if ruleErr != nil {
		s.logger.Warn("layer1 rule evaluation failed",
			"request_id", reqID,
			"transaction_id", req.TransactionID,
			"error", ruleErr,
		)
	} else if ruleRes.HardDecline || strings.EqualFold(ruleRes.RecommendedAction, "DECLINE") {
		s.logger.Info("short-circuit decline at layer1",
			"request_id", reqID,
			"transaction_id", req.TransactionID,
			"card_token", maskedCard,
		)
		resp := domain.NewAuthorizeResponseDTO(req.TransactionID, domain.DecisionDecline, "L5_DECLINE_BLOCK")
		s.cacheResult(ctx, req.TransactionID, resp)
		return resp, nil
	}

	// 5. ML Scoring protected by Circuit Breaker + Graceful Degradation
	if s.scoring != nil && (s.cb == nil || s.cb.Allow()) {
		scoreCtx, scoreCancel := context.WithTimeout(ctx, s.timeouts.ScoringTimeout)
		scoreRes, scoreErr := s.scoring.Score(scoreCtx, domain.ScoringRequestDTO{
			TransactionID: req.TransactionID,
			Features:      feats,
		})
		scoreCancel()
		if scoreErr == nil {
			if s.cb != nil {
				s.cb.RecordSuccess()
			}
			decision := combineRuleAndTier(ruleRes.RecommendedAction, scoreRes.Tier)
			resp := domain.NewAuthorizeResponseDTO(req.TransactionID, decision, scoreRes.Tier)
			s.cacheResult(ctx, req.TransactionID, resp)
			return resp, nil
		}
		if s.cb != nil {
			s.cb.RecordFailure()
		}
		s.logger.Warn("scoring-service failed, degrading gracefully to rule decision",
			"request_id", reqID,
			"transaction_id", req.TransactionID,
			"error", scoreErr,
		)
	} else if s.cb != nil {
		s.logger.Warn("scoring circuit breaker open, degrading gracefully to rule decision",
			"request_id", reqID,
			"transaction_id", req.TransactionID,
		)
	}

	// Fallback: rely on rule-engine recommendation when ML scoring is unavailable
	resp := fallbackFromRuleAction(req.TransactionID, ruleRes.RecommendedAction)
	s.cacheResult(ctx, req.TransactionID, resp)
	return resp, nil
}

func (s *DecisionService) cacheResult(ctx context.Context, txID string, resp domain.AuthorizeResponseDTO) {
	if s.idem != nil {
		s.idem.Set(ctx, txID, resp)
	}
}

func combineRuleAndTier(ruleAction, tier string) domain.Decision {
	switch tier {
	case "L5_DECLINE_BLOCK":
		return domain.DecisionDecline
	case "L4_AUDIT_CALL", "L3_SMS_OTP", "L2_PUSH":
		return domain.DecisionStepUp
	}
	if strings.EqualFold(ruleAction, "STEP_UP") {
		return domain.DecisionStepUp
	}
	return domain.DecisionApprove
}

func fallbackFromRuleAction(txID, ruleAction string) domain.AuthorizeResponseDTO {
	if strings.EqualFold(ruleAction, "STEP_UP") {
		return domain.NewAuthorizeResponseDTO(txID, domain.DecisionStepUp, "L3_SMS_OTP")
	}
	return domain.NewAuthorizeResponseDTO(txID, domain.DecisionApprove, "L0_APPROVE")
}
