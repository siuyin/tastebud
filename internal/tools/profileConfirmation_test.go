package tools

import (
	"strings"
	"testing"

	"public/internal/profile"
)

func TestConfirmProfileComplete(t *testing.T) {
	s := testStore(t)
	s.HandleSetHealthBaseline(SetBaselineArgs{
		DateOfBirth: "1962-06-28",
		Conditions:  []profile.MedicalCondition{profile.ConditionHighBloodPressure},
		Rules: []profile.GuardrailRule{
			{RuleID: "rule_sodium", Category: profile.CategorySodium, Directive: "sodium <= 1500mg/day", Severity: profile.SeverityHardLimit, RationaleCondition: profile.ConditionHighBloodPressure},
		},
	})
	s.HandleRecordPalateAnchor(RecordAnchorArgs{
		DishName: "Traditional Braised Pork Belly",
		Role:     profile.RoleAuthenticMatch,
	})
	_, err := s.HandleRecordScopedException(RecordExceptionArgs{
		Scope:                profile.ScopeDishSpecific,
		ConflictType:         profile.ConflictDishSpecificException,
		ConflictsWithRuleID:  "rule_sodium",
		TriggerDishOrContext: "salted egg",
		AllowedBehavior:      "half egg",
		ConfirmedByUser:      true,
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	prof, err := s.HandleConfirmProfileComplete(ConfirmCompleteArgs{
		PlainLanguageSummary: "Low sodium for hypertension; braised pork is my anchor; salted egg capped at half portion.",
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if prof.SessionMeta.Status != profile.StatusConfirmedComplete {
		t.Errorf("status = %q, want %q", prof.SessionMeta.Status, profile.StatusConfirmedComplete)
	}
	if prof.SessionMeta.PlainLanguageSummary == "" {
		t.Error("expected plain language summary to be set")
	}
}

func TestConfirmProfileCompleteMissingBaseline(t *testing.T) {
	s := testStore(t)
	_, err := s.HandleConfirmProfileComplete(ConfirmCompleteArgs{
		PlainLanguageSummary: "summary",
	})
	if err == nil {
		t.Fatal("expected error when confirming incomplete profile, got nil")
	}
	if !strings.Contains(err.Error(), "health baseline required before confirmed_complete") {
		t.Errorf("unexpected error: %v", err)
	}
}
