package tools

import (
	"time"

	"google.golang.org/adk/v2/agent"
	"google.golang.org/adk/v2/tool"
	"google.golang.org/adk/v2/tool/functiontool"

	"public/internal/profile"
)

// --- Tool 1: SetHealthBaseline ---

type SetBaselineArgs struct {
	ProfileID   string                     `json:"profile_id" jsonschema:"The user's profile ID"`
	DateOfBirth string                     `json:"date_of_birth" jsonschema:"YYYY-MM-DD birth date"`
	Conditions  []profile.MedicalCondition `json:"conditions" jsonschema:"List of medical conditions: none, high_blood_pressure, type_2_diabetes, prediabetes, high_cholesterol, fatty_liver, gout, chronic_kidney_disease, stomach_ulcer, stomach_cancer, colon_cancer, gastrointestinal_other, other"`
	Notes       string                     `json:"notes,omitempty" jsonschema:"Optional clinical or medication context"`
	Rules       []profile.GuardrailRule    `json:"rules" jsonschema:"AI-generated nutrition guardrail rules tailored to age and conditions"`
	ModelName   string                     `json:"model_name" jsonschema:"Model identifier generating the rules"`
}

type SetBaselineResult struct {
	ProfileID   string `json:"profile_id"`
	ComputedAge int    `json:"computed_age_years"`
	RuleCount   int    `json:"rule_count"`
	Status      string `json:"status"`
}

func (s *Store) HandleSetHealthBaseline(args SetBaselineArgs) (SetBaselineResult, error) {
	age, err := profile.ComputeAge(args.DateOfBirth, time.Now())
	if err != nil {
		return SetBaselineResult{}, err
	}

	err = s.commit(args.ProfileID, func(p *profile.Profile) error {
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
		ProfileID:   args.ProfileID,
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
