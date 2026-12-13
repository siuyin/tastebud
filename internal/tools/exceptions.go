package tools

import (
	"fmt"

	"google.golang.org/adk/v2/agent"
	"google.golang.org/adk/v2/tool"
	"google.golang.org/adk/v2/tool/functiontool"

	"public/internal/profile"
)

// --- Tool 4: RecordScopedException ---

type RecordExceptionArgs struct {
	ProfileID            string                 `json:"profile_id" jsonschema:"The user's profile ID"`
	Scope                profile.ExceptionScope `json:"scope"`
	ConflictType         profile.ConflictType   `json:"conflict_type"`
	ConflictsWithRuleID  string                 `json:"conflicts_with_rule_id"`
	TriggerDishOrContext string                 `json:"trigger_dish_or_context"`
	AllowedBehavior      string                 `json:"allowed_behavior"`
	FrequencyCap         string                 `json:"frequency_cap,omitempty"`
	MitigationPairing    string                 `json:"mitigation_pairing"`
	ConfirmedByUser      bool                   `json:"confirmed_by_user"`
}

func (s *Store) HandleRecordScopedException(args RecordExceptionArgs) (map[string]any, error) {
	var turnID string
	err := s.commit(args.ProfileID, func(p *profile.Profile) error {
		ensureSessionMeta(p)
		turnID = nextTurnID(p)

		upsertException(p, args, turnID)
		setSessionStatus(p, args.ConfirmedByUser)
		return nil
	})
	if err != nil {
		return nil, err
	}
	return map[string]any{"saved": true, "confirmed": args.ConfirmedByUser}, nil
}

func upsertException(p *profile.Profile, args RecordExceptionArgs, turnID string) {
	if exc := findMatchingException(p, args.TriggerDishOrContext); exc != nil {
		updateException(exc, args, turnID)
		return
	}
	exceptionID := fmt.Sprintf("exc_%02d", len(p.ScopedExceptions)+1)
	p.ScopedExceptions = append(p.ScopedExceptions, createException(args, exceptionID, turnID))
}

func findMatchingException(p *profile.Profile, trigger string) *profile.ScopedException {
	for i := range p.ScopedExceptions {
		if p.ScopedExceptions[i].TriggerDishOrContext == trigger {
			return &p.ScopedExceptions[i]
		}
	}
	return nil
}

func updateException(exc *profile.ScopedException, args RecordExceptionArgs, turnID string) {
	exc.AllowedBehavior = args.AllowedBehavior
	exc.FrequencyCap = args.FrequencyCap
	exc.MitigationPairing = args.MitigationPairing
	exc.ConfirmedByUser = args.ConfirmedByUser
	exc.SourceTurn = turnID
}

func createException(args RecordExceptionArgs, exceptionID, turnID string) profile.ScopedException {
	return profile.ScopedException{
		ExceptionID:          exceptionID,
		Scope:                args.Scope,
		ConflictType:         args.ConflictType,
		ConflictsWithRuleID:  args.ConflictsWithRuleID,
		TriggerDishOrContext: args.TriggerDishOrContext,
		AllowedBehavior:      args.AllowedBehavior,
		FrequencyCap:         args.FrequencyCap,
		MitigationPairing:    args.MitigationPairing,
		ConfirmedByUser:      args.ConfirmedByUser,
		SourceTurn:           turnID,
	}
}

func (s *Store) RecordScopedExceptionTool() (tool.Tool, error) {
	return functiontool.New(functiontool.Config{
		Name:        "record_scoped_exception",
		Description: "Records or confirms a dish-specific or context-bound exception (e.g., salty bak chang dipped in sugar) without deleting global nutrition guardrails.",
	}, func(ctx agent.Context, args RecordExceptionArgs) (map[string]any, error) {
		return s.HandleRecordScopedException(args)
	})
}
