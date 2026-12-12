package tools

import (
	"strings"
	"testing"

	"public/internal/profile"
)

func TestSetHealthBaseline(t *testing.T) {
	s := testStore(t)
	res, err := s.HandleSetHealthBaseline(SetBaselineArgs{
		DateOfBirth: "1962-06-28",
		Conditions:  []profile.MedicalCondition{profile.ConditionHighBloodPressure, profile.ConditionHighCholesterol},
		Notes:       "hypertension and hyperlipidemia",
		Rules: []profile.GuardrailRule{
			{RuleID: "rule_sodium", Category: profile.CategorySodium, Directive: "sodium <= 1500mg/day", Severity: profile.SeverityHardLimit, RationaleCondition: profile.ConditionHighBloodPressure},
		},
		ModelName: "gemini-2.5-flash",
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if res.ComputedAge != 64 {
		t.Errorf("ComputedAge = %d, want 64", res.ComputedAge)
	}
	if res.RuleCount != 1 {
		t.Errorf("RuleCount = %d, want 1", res.RuleCount)
	}
	if res.Status != string(profile.StatusInProgress) {
		t.Errorf("Status = %q, want %q", res.Status, profile.StatusInProgress)
	}

	p := s.Snapshot("p1")
	if p.Demographics == nil || p.Demographics.ComputedAgeYears != 64 {
		t.Errorf("stored demographics age = %v, want 64", p.Demographics)
	}
	if p.MedicalHistory == nil || len(p.MedicalHistory.Conditions) != 2 {
		t.Errorf("stored conditions = %v, want 2", p.MedicalHistory.Conditions)
	}
	if p.AINutritionGuardrails == nil || len(p.AINutritionGuardrails.Rules) != 1 {
		t.Errorf("stored rules = %v, want 1", p.AINutritionGuardrails.Rules)
	}
	if p.SessionMeta.Status != profile.StatusInProgress {
		t.Errorf("session status = %q, want %q", p.SessionMeta.Status, profile.StatusInProgress)
	}
}

func TestSetHealthBaselineInvalidDOB(t *testing.T) {
	s := testStore(t)
	_, err := s.HandleSetHealthBaseline(SetBaselineArgs{
		DateOfBirth: "not-a-date",
	})
	if err == nil {
		t.Fatal("expected error for invalid DOB, got nil")
	}
	if !strings.Contains(err.Error(), "invalid date_of_birth") {
		t.Errorf("unexpected error: %v", err)
	}
	// State must be unchanged after a failed commit
	p := s.Snapshot("p1")
	if p.Demographics != nil {
		t.Errorf("expected no demographics after failed baseline, got %v", p.Demographics)
	}
}

func TestSetHealthBaselineAgeOutOfRange(t *testing.T) {
	s := testStore(t)
	_, err := s.HandleSetHealthBaseline(SetBaselineArgs{
		DateOfBirth: "2020-01-01",
	})
	if err == nil {
		t.Fatal("expected error for age below 18, got nil")
	}
}
