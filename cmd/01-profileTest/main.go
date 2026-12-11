package main

import (
	"encoding/json"
	"fmt"
	"os"
	"time"

	"github.com/siuyin/dflt"
	"github.com/siuyin/tastebud/internal/profile"
)

func main() {
	dob := dflt.EnvString("TASTEBUD_DOB", "1962-06-28")
	ref := dflt.EnvString("TASTEBUD_REF", time.Now().Format("2006-01-02"))
	conditions := dflt.EnvString("TASTEBUD_CONDITIONS", "high_blood_pressure,high_cholesterol")
	rules := dflt.EnvIntMust("TASTEBUD_RULES", 2)

	refDate, err := time.Parse("2006-01-02", ref)
	if err != nil {
		fmt.Fprintf(os.Stderr, "invalid TASTEBUD_REF %q: %v\n", ref, err)
		os.Exit(2)
	}

	age, err := profile.ComputeAge(dob, refDate)
	if err != nil {
		fmt.Fprintf(os.Stderr, "ComputeAge failed: %v\n", err)
		os.Exit(1)
	}
	fmt.Printf("DOB=%s  Ref=%s  ->  computed_age=%d\n\n", dob, ref, age)

	var conds []profile.MedicalCondition
	for _, c := range splitComma(conditions) {
		if c == "" {
			continue
		}
		conds = append(conds, profile.MedicalCondition(c))
	}
	if len(conds) == 0 {
		conds = append(conds, profile.ConditionNone)
	}

	guardRules := make([]profile.GuardrailRule, 0, rules)
	for i := 0; i < rules; i++ {
		guardRules = append(guardRules, profile.GuardrailRule{
			RuleID:             fmt.Sprintf("rule_%d", i+1),
			Category:           profile.CategorySodium,
			Directive:          "limit sodium intake",
			Severity:           profile.SeverityHardLimit,
			RationaleCondition: conds[0],
		})
	}

	p := profile.Profile{
		SchemaVersion: profile.DefaultSchemaVersion,
		ProfileID:     "env-test-01",
		UpdatedAt:     time.Now().UTC(),
		Demographics: &profile.Demographics{
			DateOfBirth:      dob,
			ComputedAgeYears: age,
		},
		MedicalHistory: &profile.MedicalHistory{
			Conditions: conds,
			Notes:      "entered via env var smoke test",
		},
		AINutritionGuardrails: &profile.AINutritionGuardrails{
			GeneratedByModel: "env-smoke-test",
			Rules:            guardRules,
		},
		PalateAnchors: []profile.PalateAnchor{
			{
				AnchorID:            "anc_01",
				DishName:            "Traditional Braised Pork Belly",
				Role:                profile.RoleAuthenticMatch,
				ExtractedAffinities: []string{"braised pork", "fermented soy beans"},
				SourceTurn:          "turn_01",
			},
		},
		SessionMeta: &profile.SessionMeta{
			TurnsCompleted:       1,
			MaxTurnsLimit:        5,
			Status:               profile.StatusInProgress,
			PlainLanguageSummary: "env var smoke test profile",
		},
	}

	if err := p.Validate(); err != nil {
		fmt.Printf("Validate FAILED: %v\n", err)
		os.Exit(1)
	}
	fmt.Println("Validate OK")

	out, _ := json.MarshalIndent(p, "", "  ")
	fmt.Println(string(out))
}

func splitComma(s string) []string {
	var out []string
	start := 0
	for i := 0; i < len(s); i++ {
		if s[i] == ',' {
			out = append(out, s[start:i])
			start = i + 1
		}
	}
	out = append(out, s[start:])
	return out
}
