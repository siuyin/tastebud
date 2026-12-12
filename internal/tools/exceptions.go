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
	err := s.commit(args.ProfileID, func(p *profile.Profile) error {
		if p.SessionMeta == nil {
			p.SessionMeta = &profile.SessionMeta{MaxTurnsLimit: 5}
		}
		p.SessionMeta.TurnsCompleted++
		turnID := fmt.Sprintf("turn_%02d", p.SessionMeta.TurnsCompleted)

		// Update existing unconfirmed exception if matching trigger
		for i := range p.ScopedExceptions {
			if p.ScopedExceptions[i].TriggerDishOrContext == args.TriggerDishOrContext {
				p.ScopedExceptions[i].AllowedBehavior = args.AllowedBehavior
				p.ScopedExceptions[i].FrequencyCap = args.FrequencyCap
				p.ScopedExceptions[i].MitigationPairing = args.MitigationPairing
				p.ScopedExceptions[i].ConfirmedByUser = args.ConfirmedByUser
				p.ScopedExceptions[i].SourceTurn = turnID
				if args.ConfirmedByUser {
					p.SessionMeta.Status = profile.StatusInProgress
				} else {
					p.SessionMeta.Status = profile.StatusAwaitingClarification
				}
				return nil
			}
		}

		p.ScopedExceptions = append(p.ScopedExceptions, profile.ScopedException{
			ExceptionID:          fmt.Sprintf("exc_%02d", len(p.ScopedExceptions)+1),
			Scope:                args.Scope,
			ConflictType:         args.ConflictType,
			ConflictsWithRuleID:  args.ConflictsWithRuleID,
			TriggerDishOrContext: args.TriggerDishOrContext,
			AllowedBehavior:      args.AllowedBehavior,
			FrequencyCap:         args.FrequencyCap,
			MitigationPairing:    args.MitigationPairing,
			ConfirmedByUser:      args.ConfirmedByUser,
			SourceTurn:           turnID,
		})
		if args.ConfirmedByUser {
			p.SessionMeta.Status = profile.StatusInProgress
		} else {
			p.SessionMeta.Status = profile.StatusAwaitingClarification
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return map[string]any{"saved": true, "confirmed": args.ConfirmedByUser}, nil
}

func (s *Store) RecordScopedExceptionTool() (tool.Tool, error) {
	return functiontool.New(functiontool.Config{
		Name:        "record_scoped_exception",
		Description: "Records or confirms a dish-specific or context-bound exception (e.g., salty bak chang dipped in sugar) without deleting global nutrition guardrails.",
	}, func(ctx agent.Context, args RecordExceptionArgs) (map[string]any, error) {
		return s.HandleRecordScopedException(args)
	})
}
