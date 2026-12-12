package tools

import (
	"testing"

	"public/internal/profile"
)

func TestGetProfileFound(t *testing.T) {
	s := testStore(t)
	s.HandleSetHealthBaseline(SetBaselineArgs{
		DateOfBirth: "1962-06-28",
		Conditions:  []profile.MedicalCondition{profile.ConditionHighBloodPressure},
		Rules: []profile.GuardrailRule{
			{RuleID: "rule_sodium", Category: profile.CategorySodium, Directive: "sodium <= 1500mg/day", Severity: profile.SeverityHardLimit, RationaleCondition: profile.ConditionHighBloodPressure},
		},
		ModelName: "gemini-2.5-flash",
	})

	res, err := s.HandleGetProfile(GetProfileArgs{ProfileID: "p1"})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !res.Found {
		t.Error("expected found=true")
	}
	if res.ProfileID != "p1" {
		t.Errorf("profile_id = %q, want %q", res.ProfileID, "p1")
	}
	if res.DateOfBirth != "1962-06-28" {
		t.Errorf("date_of_birth = %q, want %q", res.DateOfBirth, "1962-06-28")
	}
	if res.ComputedAge != 64 {
		t.Errorf("computed_age = %d, want %d", res.ComputedAge, 64)
	}
	if len(res.Conditions) != 1 || res.Conditions[0] != profile.ConditionHighBloodPressure {
		t.Errorf("conditions = %v, want [%s]", res.Conditions, profile.ConditionHighBloodPressure)
	}
	if len(res.Rules) != 1 || res.Rules[0].RuleID != "rule_sodium" {
		t.Errorf("rules = %v, want rule_sodium", res.Rules)
	}
}

func TestGetProfileNotFound(t *testing.T) {
	s := testStore(t)
	s.HandleSetHealthBaseline(SetBaselineArgs{
		DateOfBirth: "1962-06-28",
		Conditions:  []profile.MedicalCondition{profile.ConditionHighBloodPressure},
		ModelName:   "gemini-2.5-flash",
	})

	res, err := s.HandleGetProfile(GetProfileArgs{ProfileID: "nonexistent_user"})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if res.Found {
		t.Error("expected found=false for nonexistent profile")
	}
	if res.ProfileID != "" {
		t.Errorf("profile_id = %q, want empty", res.ProfileID)
	}
}
