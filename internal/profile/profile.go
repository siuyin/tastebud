package profile

import (
	"errors"
	"fmt"
	"regexp"
	"time"
)

const DefaultSchemaVersion = "0.0.1"

type MedicalCondition string

const (
	ConditionNone                  MedicalCondition = "none"
	ConditionHighBloodPressure     MedicalCondition = "high_blood_pressure"
	ConditionType2Diabetes         MedicalCondition = "type_2_diabetes"
	ConditionPrediabetes           MedicalCondition = "prediabetes"
	ConditionHighCholesterol       MedicalCondition = "high_cholesterol"
	ConditionFattyLiver            MedicalCondition = "fatty_liver"
	ConditionGout                  MedicalCondition = "gout"
	ConditionChronicKidneyDisease  MedicalCondition = "chronic_kidney_disease"
	ConditionStomachUlcer          MedicalCondition = "stomach_ulcer"
	ConditionStomachCancer         MedicalCondition = "stomach_cancer"
	ConditionColonCancer           MedicalCondition = "colon_cancer"
	ConditionGastrointestinalOther MedicalCondition = "gastrointestinal_other"
	ConditionOther                 MedicalCondition = "other"
)

func (c MedicalCondition) IsGastrointestinal() bool {
	switch c {
	case ConditionStomachUlcer, ConditionStomachCancer, ConditionColonCancer, ConditionGastrointestinalOther:
		return true
	default:
		return false
	}
}

type GuardrailCategory string

const (
	CategorySodium                 GuardrailCategory = "sodium"
	CategorySugarGlycemic          GuardrailCategory = "sugar_glycemic"
	CategorySaturatedFat           GuardrailCategory = "saturated_fat"
	CategoryProteinFloor           GuardrailCategory = "protein_floor"
	CategoryFiberVolume            GuardrailCategory = "fiber_volume"
	CategoryCookingMethod          GuardrailCategory = "cooking_method"
	CategoryPortionControl         GuardrailCategory = "portion_control"
	CategoryGastrointestinalGentle GuardrailCategory = "gastrointestinal_gentle"
	CategoryOther                  GuardrailCategory = "other"
)

type GuardrailSeverity string

const (
	SeverityHardLimit        GuardrailSeverity = "hard_limit"
	SeverityStrongGuidance   GuardrailSeverity = "strong_guidance"
	SeverityPreventiveTarget GuardrailSeverity = "preventive_target"
)

type DishExampleRole string

const (
	RoleAuthenticMatch     DishExampleRole = "authentic_match"
	RoleNutritionistHybrid DishExampleRole = "nutritionist_hybrid"
	RoleAdjacentContrast   DishExampleRole = "adjacent_contrast"
	RoleOther              DishExampleRole = "other"
)

type ExceptionScope string

const (
	ScopeDishSpecific ExceptionScope = "dish_specific"
	ScopeContextBound ExceptionScope = "context_bound"
	ScopeOther        ExceptionScope = "other"
)

type ConflictType string

const (
	ConflictDishSpecificException  ConflictType = "dish_specific_exception"
	ConflictTemporalContextTension ConflictType = "temporal_context_tension"
	ConflictPalateVsGuardrail      ConflictType = "palate_vs_guardrail"
	ConflictOther                  ConflictType = "other"
)

type SessionStatus string

const (
	StatusInitialized           SessionStatus = "initialized"
	StatusInProgress            SessionStatus = "in_progress"
	StatusAwaitingClarification SessionStatus = "awaiting_clarification"
	StatusConfirmedComplete     SessionStatus = "confirmed_complete"
)

type Profile struct {
	SchemaVersion         string                 `json:"schema_version"`
	ProfileID             string                 `json:"profile_id"`
	UpdatedAt             time.Time              `json:"updated_at"`
	Demographics          *Demographics          `json:"demographics,omitempty"`
	MedicalHistory        *MedicalHistory        `json:"medical_history,omitempty"`
	AINutritionGuardrails *AINutritionGuardrails `json:"ai_nutrition_guardrails,omitempty"`
	PalateAnchors         []PalateAnchor         `json:"palate_anchors,omitempty"`
	ScopedExceptions      []ScopedException      `json:"scoped_exceptions,omitempty"`
	SessionMeta           *SessionMeta           `json:"session_meta,omitempty"`
}

type Demographics struct {
	DateOfBirth      string `json:"date_of_birth"`
	ComputedAgeYears int    `json:"computed_age_years"`
}

type MedicalHistory struct {
	Conditions []MedicalCondition `json:"conditions"`
	Notes      string             `json:"notes,omitempty"`
}

type AINutritionGuardrails struct {
	GeneratedByModel string          `json:"generated_by_model"`
	Rules            []GuardrailRule `json:"rules"`
}

type GuardrailRule struct {
	RuleID             string            `json:"rule_id"`
	Category           GuardrailCategory `json:"category"`
	Directive          string            `json:"directive"`
	Severity           GuardrailSeverity `json:"severity"`
	RationaleCondition MedicalCondition  `json:"rationale_condition"`
}

type PalateAnchor struct {
	AnchorID            string          `json:"anchor_id"`
	DishName            string          `json:"dish_name"`
	Role                DishExampleRole `json:"role"`
	ExtractedAffinities []string        `json:"extracted_affinities"`
	PreparationNotes    string          `json:"preparation_notes,omitempty"`
	SourceTurn          string          `json:"source_turn"`
}

type ScopedException struct {
	ExceptionID          string         `json:"exception_id"`
	Scope                ExceptionScope `json:"scope"`
	ConflictType         ConflictType   `json:"conflict_type"`
	ConflictsWithRuleID  string         `json:"conflicts_with_rule_id"`
	TriggerDishOrContext string         `json:"trigger_dish_or_context"`
	AllowedBehavior      string         `json:"allowed_behavior"`
	FrequencyCap         string         `json:"frequency_cap,omitempty"`
	MitigationPairing    string         `json:"mitigation_pairing"`
	ConfirmedByUser      bool           `json:"confirmed_by_user"`
	SourceTurn           string         `json:"source_turn"`
}

type SessionMeta struct {
	TurnsCompleted       int           `json:"turns_completed"`
	MaxTurnsLimit        int           `json:"max_turns_limit"`
	Status               SessionStatus `json:"status"`
	PlainLanguageSummary string        `json:"plain_language_summary,omitempty"`
	AnchorCounter        int           `json:"anchor_counter,omitempty"`
}

var (
	semverPattern = regexp.MustCompile(`^[0-9]+\.[0-9]+\.[0-9]+$`)
	turnPattern   = regexp.MustCompile(`^turn_[0-9]{2}$`)
)

func ComputeAge(dob string, refDate time.Time) (int, error) {
	born, err := time.Parse("2006-01-02", dob)
	if err != nil {
		return 0, fmt.Errorf("invalid date_of_birth %q: %w", dob, err)
	}
	age := refDate.Year() - born.Year()
	if refDate.Month() < born.Month() || (refDate.Month() == born.Month() && refDate.Day() < born.Day()) {
		age--
	}
	if age < 18 || age > 130 {
		return 0, fmt.Errorf("computed age %d outside supported range [18, 130]", age)
	}
	return age, nil
}

func (p Profile) Validate() error {
	if !semverPattern.MatchString(p.SchemaVersion) {
		return fmt.Errorf("unsupported schema_version %q, want ^X.Y.Z", p.SchemaVersion)
	}
	if p.ProfileID == "" {
		return errors.New("profile_id is required")
	}
	if p.UpdatedAt.IsZero() {
		return errors.New("updated_at is required")
	}
	if p.Demographics != nil && (p.Demographics.ComputedAgeYears < 18 || p.Demographics.ComputedAgeYears > 130) {
		return fmt.Errorf("computed_age_years %d out of range", p.Demographics.ComputedAgeYears)
	}
	if p.MedicalHistory != nil {
		if len(p.MedicalHistory.Conditions) == 0 {
			return errors.New("conditions cannot be empty")
		}
		if len(p.MedicalHistory.Conditions) > 1 {
			for _, c := range p.MedicalHistory.Conditions {
				if c == ConditionNone {
					return errors.New(`cannot combine "none" with other conditions`)
				}
			}
		}
	}
	ruleIDs := make(map[string]bool)
	if p.AINutritionGuardrails != nil {
		for _, r := range p.AINutritionGuardrails.Rules {
			ruleIDs[r.RuleID] = true
		}
	}
	for _, a := range p.PalateAnchors {
		if !turnPattern.MatchString(a.SourceTurn) {
			return fmt.Errorf("invalid anchor source_turn %q", a.SourceTurn)
		}
	}
	for _, ex := range p.ScopedExceptions {
		if len(ruleIDs) > 0 && !ruleIDs[ex.ConflictsWithRuleID] {
			return fmt.Errorf("exception %q references unknown rule_id %q", ex.ExceptionID, ex.ConflictsWithRuleID)
		}
		if !turnPattern.MatchString(ex.SourceTurn) {
			return fmt.Errorf("invalid exception source_turn %q", ex.SourceTurn)
		}
	}
	if p.SessionMeta != nil && p.SessionMeta.Status == StatusConfirmedComplete {
		if p.Demographics == nil || p.MedicalHistory == nil || p.AINutritionGuardrails == nil {
			return errors.New("health baseline required before confirmed_complete")
		}
		if len(p.PalateAnchors) == 0 {
			return errors.New("at least one palate_anchor required before confirmed_complete")
		}
		for _, ex := range p.ScopedExceptions {
			if !ex.ConfirmedByUser {
				return fmt.Errorf("unconfirmed exception %q blocks completion", ex.ExceptionID)
			}
		}
		if p.SessionMeta.PlainLanguageSummary == "" {
			return errors.New("plain_language_summary required before confirmed_complete")
		}
	}
	return nil
}
