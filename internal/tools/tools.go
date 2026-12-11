package tools

import (
	"fmt"
	"sync"
	"time"

	"google.golang.org/adk/v2/agent"
	"google.golang.org/adk/v2/tool"
	"google.golang.org/adk/v2/tool/functiontool"

	"public/internal/profile"
)

type Store struct {
	mu      sync.RWMutex
	prof    profile.Profile
	onState func(profile.Profile)
}

func NewStore(profileID string, onState func(profile.Profile)) *Store {
	p := profile.Profile{
		SchemaVersion: profile.DefaultSchemaVersion,
		ProfileID:     profileID,
		UpdatedAt:     time.Now().UTC(),
		SessionMeta: &profile.SessionMeta{
			TurnsCompleted: 0,
			MaxTurnsLimit:  5,
			Status:         profile.StatusInitialized,
		},
	}
	return &Store{prof: p, onState: onState}
}

// Reset clears all profile state back to the initial empty session and publishes it.
func (s *Store) Reset() error {
	return s.commit(func(p *profile.Profile) error {
		*p = profile.Profile{
			SchemaVersion: profile.DefaultSchemaVersion,
			ProfileID:     p.ProfileID,
			UpdatedAt:     time.Now().UTC(),
			SessionMeta: &profile.SessionMeta{
				TurnsCompleted: 0,
				MaxTurnsLimit:  5,
				Status:         profile.StatusInitialized,
			},
		}
		return nil
	})
}

func (s *Store) Snapshot() profile.Profile {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.prof
}

func (s *Store) commit(mutate func(p *profile.Profile) error) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	next := s.prof
	next.UpdatedAt = time.Now().UTC()
	if err := mutate(&next); err != nil {
		return err
	}
	if err := next.Validate(); err != nil {
		return err
	}
	s.prof = next
	if s.onState != nil {
		s.onState(next)
	}
	return nil
}

// --- Tool 1: SetHealthBaseline ---

type SetBaselineArgs struct {
	DateOfBirth string                     `json:"date_of_birth" jsonschema:"YYYY-MM-DD birth date"`
	Conditions  []profile.MedicalCondition `json:"conditions" jsonschema:"List of medical conditions: none, high_blood_pressure, type_2_diabetes, prediabetes, high_cholesterol, fatty_liver, gout, chronic_kidney_disease, stomach_ulcer, stomach_cancer, colon_cancer, gastrointestinal_other, other"`
	Notes       string                     `json:"notes,omitempty" jsonschema:"Optional clinical or medication context"`
	Rules       []profile.GuardrailRule    `json:"rules" jsonschema:"AI-generated nutrition guardrail rules tailored to age and conditions"`
	ModelName   string                     `json:"model_name" jsonschema:"Model identifier generating the rules"`
}

type SetBaselineResult struct {
	ComputedAge int    `json:"computed_age_years"`
	RuleCount   int    `json:"rule_count"`
	Status      string `json:"status"`
}

func (s *Store) HandleSetHealthBaseline(args SetBaselineArgs) (SetBaselineResult, error) {
	age, err := profile.ComputeAge(args.DateOfBirth, time.Now())
	if err != nil {
		return SetBaselineResult{}, err
	}
	err = s.commit(func(p *profile.Profile) error {
		p.Demographics = &profile.Demographics{
			DateOfBirth:      args.DateOfBirth,
			ComputedAgeYears: age,
		}
		p.MedicalHistory = &profile.MedicalHistory{
			Conditions: args.Conditions,
			Notes:      args.Notes,
		}
		p.AINutritionGuardrails = &profile.AINutritionGuardrails{
			GeneratedByModel: args.ModelName,
			Rules:            args.Rules,
		}
		if p.SessionMeta == nil {
			p.SessionMeta = &profile.SessionMeta{MaxTurnsLimit: 5}
		}
		p.SessionMeta.Status = profile.StatusInProgress
		return nil
	})
	if err != nil {
		return SetBaselineResult{}, err
	}
	return SetBaselineResult{
		ComputedAge: age,
		RuleCount:   len(args.Rules),
		Status:      string(profile.StatusInProgress),
	}, nil
}

func (s *Store) SetHealthBaselineTool() (tool.Tool, error) {
	return functiontool.New(functiontool.Config{
		Name:        "set_health_baseline",
		Description: "Records the user's date of birth, computes their age, saves medical history (including GI conditions), and persists AI-generated nutrition guardrails.",
	}, func(ctx agent.Context, args SetBaselineArgs) (SetBaselineResult, error) {
		return s.HandleSetHealthBaseline(args)
	})
}

// --- Tool 2: SearchContrastingExamples ---

type SearchExamplesArgs struct {
	SpokenAffinity string `json:"spoken_affinity" jsonschema:"Extracted food or flavor affinity from user speech"`
}

type DishCandidate struct {
	Role        profile.DishExampleRole `json:"role"`
	DishName    string                  `json:"dish_name"`
	Description string                  `json:"description"`
}

type SearchExamplesResult struct {
	Candidates []DishCandidate `json:"candidates"`
}

func (s *Store) HandleSearchExamples(args SearchExamplesArgs) (SearchExamplesResult, error) {
	prof := s.Snapshot()
	hasGI := false
	if prof.MedicalHistory != nil {
		for _, c := range prof.MedicalHistory.Conditions {
			if c.IsGastrointestinal() {
				hasGI = true
			}
		}
	}

	// Grounded examples adapted to GI/chronic profile
	if hasGI {
		return SearchExamplesResult{
			Candidates: []DishCandidate{
				{Role: profile.RoleAuthenticMatch, DishName: "Traditional Steamed Minced Pork with Water Chestnuts", Description: "Classic home-steamed patty, rich umami"},
				{Role: profile.RoleNutritionistHybrid, DishName: "Soft Steamed Silken Tofu & Minced Chicken with Ginger Broth", Description: "Gentle on stomach lining, non-irritating, high digestible protein"},
				{Role: profile.RoleAdjacentContrast, DishName: "Teochew Clear Fish & Napa Cabbage Soup", Description: "Light, soothing broth with soft-cooked greens"},
			},
		}, nil
	}

	return SearchExamplesResult{
		Candidates: []DishCandidate{
			{Role: profile.RoleAuthenticMatch, DishName: "Traditional Braised Pork Belly (Tau Eu Bak)", Description: "Rich fermented soybean & dark soy braise"},
			{Role: profile.RoleNutritionistHybrid, DishName: "Lean Pork Loin & Napa Cabbage Low-Sodium Soybean Braise", Description: "Same savory taucu aroma with 50% vegetable volume and reduced saturated fat"},
			{Role: profile.RoleAdjacentContrast, DishName: "Braised Chicken Thigh with Shiitake Mushrooms", Description: "Tender braised texture with lighter lipid profile"},
		},
	}, nil
}

func (s *Store) SearchExamplesTool() (tool.Tool, error) {
	return functiontool.New(functiontool.Config{
		Name:        "search_contrasting_examples",
		Description: "Searches local/home dishes returning 3 contrasting roles (authentic_match, nutritionist_hybrid, adjacent_contrast) filtered against active medical guardrails so the user can refine their taste.",
	}, func(ctx agent.Context, args SearchExamplesArgs) (SearchExamplesResult, error) {
		return s.HandleSearchExamples(args)
	})
}

// --- Tool 3: RecordPalateAnchor ---

type RecordAnchorArgs struct {
	DishName            string                  `json:"dish_name"`
	Role                profile.DishExampleRole `json:"role"`
	ExtractedAffinities []string                `json:"extracted_affinities"`
	PreparationNotes    string                  `json:"preparation_notes,omitempty"`
}

func (s *Store) HandleRecordPalateAnchor(args RecordAnchorArgs) (map[string]any, error) {
	var turnID string
	err := s.commit(func(p *profile.Profile) error {
		if p.SessionMeta == nil {
			p.SessionMeta = &profile.SessionMeta{MaxTurnsLimit: 5}
		}
		p.SessionMeta.TurnsCompleted++
		turnID = fmt.Sprintf("turn_%02d", p.SessionMeta.TurnsCompleted)
		p.PalateAnchors = append(p.PalateAnchors, profile.PalateAnchor{
			AnchorID:            fmt.Sprintf("anc_%02d", len(p.PalateAnchors)+1),
			DishName:            args.DishName,
			Role:                args.Role,
			ExtractedAffinities: args.ExtractedAffinities,
			PreparationNotes:    args.PreparationNotes,
			SourceTurn:          turnID,
		})
		return nil
	})
	if err != nil {
		return nil, err
	}
	return map[string]any{"recorded": true, "source_turn": turnID}, nil
}

func (s *Store) RecordPalateAnchorTool() (tool.Tool, error) {
	return functiontool.New(functiontool.Config{
		Name:        "record_palate_anchor",
		Description: "Saves a confirmed dish example that the user selected or refined during conversation.",
	}, func(ctx agent.Context, args RecordAnchorArgs) (map[string]any, error) {
		return s.HandleRecordPalateAnchor(args)
	})
}

// --- Tool 4: RecordScopedException ---

type RecordExceptionArgs struct {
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
	err := s.commit(func(p *profile.Profile) error {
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

// --- Tool 5: ConfirmProfileComplete ---

type ConfirmCompleteArgs struct {
	PlainLanguageSummary string `json:"plain_language_summary" jsonschema:"Warm, concise plain-language summary of guardrails, anchor dishes, and confirmed exceptions"`
}

func (s *Store) HandleConfirmProfileComplete(args ConfirmCompleteArgs) (profile.Profile, error) {
	err := s.commit(func(p *profile.Profile) error {
		if p.SessionMeta == nil {
			p.SessionMeta = &profile.SessionMeta{MaxTurnsLimit: 5}
		}
		p.SessionMeta.Status = profile.StatusConfirmedComplete
		p.SessionMeta.PlainLanguageSummary = args.PlainLanguageSummary
		return nil
	})
	if err != nil {
		return profile.Profile{}, err
	}
	return s.Snapshot(), nil
}

func (s *Store) ConfirmProfileCompleteTool() (tool.Tool, error) {
	return functiontool.New(functiontool.Config{
		Name:        "confirm_profile_complete",
		Description: "Finalizes the TasteBud profile after 3 to 5 turns once the user confirms the plain-language summary.",
	}, func(ctx agent.Context, args ConfirmCompleteArgs) (profile.Profile, error) {
		return s.HandleConfirmProfileComplete(args)
	})
}
