package tools

import (
	"strings"
	"testing"

	"github.com/siuyin/tastebud/internal/profile"
)

func testStore(t *testing.T) *Store {
	t.Helper()
	return NewStore("p1", nil)
}

func TestSetHealthBaseline(t *testing.T) {
	s := testStore(t)
	res, err := s.handleSetHealthBaseline(SetBaselineArgs{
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

	p := s.Snapshot()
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
	_, err := s.handleSetHealthBaseline(SetBaselineArgs{
		DateOfBirth: "not-a-date",
	})
	if err == nil {
		t.Fatal("expected error for invalid DOB, got nil")
	}
	if !strings.Contains(err.Error(), "invalid date_of_birth") {
		t.Errorf("unexpected error: %v", err)
	}
	// State must be unchanged after a failed commit
	p := s.Snapshot()
	if p.Demographics != nil {
		t.Errorf("expected no demographics after failed baseline, got %v", p.Demographics)
	}
}

func TestSetHealthBaselineAgeOutOfRange(t *testing.T) {
	s := testStore(t)
	_, err := s.handleSetHealthBaseline(SetBaselineArgs{
		DateOfBirth: "2020-01-01",
	})
	if err == nil {
		t.Fatal("expected error for age below 18, got nil")
	}
}

func TestSearchExamplesNoGI(t *testing.T) {
	s := testStore(t)
	s.handleSetHealthBaseline(SetBaselineArgs{
		DateOfBirth: "1962-06-28",
		Conditions:  []profile.MedicalCondition{profile.ConditionHighBloodPressure},
		Rules:       []profile.GuardrailRule{{RuleID: "r1", Category: profile.CategorySodium}},
		ModelName:   "m",
	})
	res, err := s.handleSearchExamples(SearchExamplesArgs{SpokenAffinity: "braised pork"})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(res.Candidates) != 3 {
		t.Errorf("expected 3 candidates, got %d", len(res.Candidates))
	}
	roles := []string{string(res.Candidates[0].Role), string(res.Candidates[1].Role), string(res.Candidates[2].Role)}
	wantRoles := []string{string(profile.RoleAuthenticMatch), string(profile.RoleNutritionistHybrid), string(profile.RoleAdjacentContrast)}
	for i := range roles {
		if roles[i] != wantRoles[i] {
			t.Errorf("candidate %d role = %q, want %q", i, roles[i], wantRoles[i])
		}
	}
}

func TestSearchExamplesGI(t *testing.T) {
	s := testStore(t)
	s.handleSetHealthBaseline(SetBaselineArgs{
		DateOfBirth: "1962-06-28",
		Conditions:  []profile.MedicalCondition{profile.ConditionStomachUlcer},
	})
	res, err := s.handleSearchExamples(SearchExamplesArgs{SpokenAffinity: "soft steamed fish"})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(res.Candidates) != 3 {
		t.Errorf("expected 3 candidates, got %d", len(res.Candidates))
	}
	// GI profile should return gentle dishes
	if !strings.Contains(res.Candidates[1].DishName, "Tofu") {
		t.Errorf("expected gentle nutritionist dish for GI, got %q", res.Candidates[1].DishName)
	}
}

func TestRecordPalateAnchor(t *testing.T) {
	s := testStore(t)
	out, err := s.handleRecordPalateAnchor(RecordAnchorArgs{
		DishName:            "Traditional Braised Pork Belly",
		Role:                profile.RoleAuthenticMatch,
		ExtractedAffinities: []string{"braised pork", "fermented soy beans"},
		PreparationNotes:    "slow-braised with dark soy",
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if out["recorded"] != true {
		t.Errorf("expected recorded=true, got %v", out["recorded"])
	}
	turnID, _ := out["source_turn"].(string)
	if turnID != "turn_01" {
		t.Errorf("source_turn = %q, want turn_01", turnID)
	}

	p := s.Snapshot()
	if len(p.PalateAnchors) != 1 {
		t.Fatalf("expected 1 anchor, got %d", len(p.PalateAnchors))
	}
	a := p.PalateAnchors[0]
	if a.DishName != "Traditional Braised Pork Belly" {
		t.Errorf("anchor dish = %q", a.DishName)
	}
	if a.Role != profile.RoleAuthenticMatch {
		t.Errorf("anchor role = %q", a.Role)
	}
	if a.SourceTurn != "turn_01" {
		t.Errorf("anchor source_turn = %q, want turn_01", a.SourceTurn)
	}
	if p.SessionMeta.TurnsCompleted != 1 {
		t.Errorf("turns_completed = %d, want 1", p.SessionMeta.TurnsCompleted)
	}

	// Second anchor increments turn
	out2, err := s.handleRecordPalateAnchor(RecordAnchorArgs{
		DishName: "Lean Pork Loin",
		Role:     profile.RoleNutritionistHybrid,
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	turnID2, _ := out2["source_turn"].(string)
	if turnID2 != "turn_02" {
		t.Errorf("second source_turn = %q, want turn_02", turnID2)
	}
	p2 := s.Snapshot()
	if len(p2.PalateAnchors) != 2 {
		t.Errorf("expected 2 anchors, got %d", len(p2.PalateAnchors))
	}
	if p2.SessionMeta.TurnsCompleted != 2 {
		t.Errorf("turns_completed = %d, want 2", p2.SessionMeta.TurnsCompleted)
	}
}

func TestRecordScopedExceptionNew(t *testing.T) {
	s := testStore(t)
	s.handleSetHealthBaseline(SetBaselineArgs{
		DateOfBirth: "1958-11-15",
		Conditions:  []profile.MedicalCondition{profile.ConditionType2Diabetes},
		Rules: []profile.GuardrailRule{
			{RuleID: "rule_sugar", Category: profile.CategorySugarGlycemic, Directive: "minimal added sugar", Severity: profile.SeverityHardLimit, RationaleCondition: profile.ConditionType2Diabetes},
		},
	})
	out, err := s.handleRecordScopedException(RecordExceptionArgs{
		Scope:                profile.ScopeDishSpecific,
		ConflictType:         profile.ConflictDishSpecificException,
		ConflictsWithRuleID:  "rule_sugar",
		TriggerDishOrContext: "salty bak chang with white sugar",
		AllowedBehavior:      "half portion as rare treat",
		FrequencyCap:         "max 1x/2wks",
		MitigationPairing:    "unsweetened tea",
		ConfirmedByUser:      true,
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if out["saved"] != true || out["confirmed"] != true {
		t.Errorf("expected saved+confirmed, got %v", out)
	}

	p := s.Snapshot()
	if len(p.ScopedExceptions) != 1 {
		t.Fatalf("expected 1 exception, got %d", len(p.ScopedExceptions))
	}
	ex := p.ScopedExceptions[0]
	if ex.ExceptionID != "exc_01" {
		t.Errorf("exception id = %q, want exc_01", ex.ExceptionID)
	}
	if ex.Scope != profile.ScopeDishSpecific {
		t.Errorf("scope = %q", ex.Scope)
	}
	if !ex.ConfirmedByUser {
		t.Errorf("expected confirmed exception")
	}
	if ex.SourceTurn != "turn_01" {
		t.Errorf("source_turn = %q, want turn_01", ex.SourceTurn)
	}
	if p.SessionMeta.Status != profile.StatusInProgress {
		t.Errorf("status = %q, want %q", p.SessionMeta.Status, profile.StatusInProgress)
	}
}

func TestRecordScopedExceptionUnknownRule(t *testing.T) {
	s := testStore(t)
	s.handleSetHealthBaseline(SetBaselineArgs{
		DateOfBirth: "1958-11-15",
		Conditions:  []profile.MedicalCondition{profile.ConditionType2Diabetes},
		Rules: []profile.GuardrailRule{
			{RuleID: "rule_sugar", Category: profile.CategorySugarGlycemic, Directive: "minimal added sugar", Severity: profile.SeverityHardLimit, RationaleCondition: profile.ConditionType2Diabetes},
		},
	})
	_, err := s.handleRecordScopedException(RecordExceptionArgs{
		Scope:                profile.ScopeDishSpecific,
		ConflictType:         profile.ConflictDishSpecificException,
		ConflictsWithRuleID:  "nonexistent_rule",
		TriggerDishOrContext: "bak chang",
		AllowedBehavior:      "treat",
		ConfirmedByUser:      true,
	})
	if err == nil {
		t.Fatal("expected error for unknown rule_id, got nil")
	}
	if !strings.Contains(err.Error(), "references unknown rule_id") {
		t.Errorf("unexpected error: %v", err)
	}
}

func TestRecordScopedExceptionUpdateExisting(t *testing.T) {
	s := testStore(t)
	s.handleSetHealthBaseline(SetBaselineArgs{
		DateOfBirth: "1958-11-15",
		Conditions:  []profile.MedicalCondition{profile.ConditionType2Diabetes},
		Rules: []profile.GuardrailRule{
			{RuleID: "rule_sugar", Category: profile.CategorySugarGlycemic, Directive: "minimal added sugar", Severity: profile.SeverityHardLimit, RationaleCondition: profile.ConditionType2Diabetes},
		},
	})
	// First record unconfirmed
	_, err := s.handleRecordScopedException(RecordExceptionArgs{
		Scope:                profile.ScopeDishSpecific,
		ConflictType:         profile.ConflictDishSpecificException,
		ConflictsWithRuleID:  "rule_sugar",
		TriggerDishOrContext: "bak chang",
		AllowedBehavior:      "rare treat",
		ConfirmedByUser:      false,
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	p := s.Snapshot()
	if len(p.ScopedExceptions) != 1 {
		t.Fatalf("expected 1 exception, got %d", len(p.ScopedExceptions))
	}
	if p.ScopedExceptions[0].ConfirmedByUser {
		t.Errorf("expected unconfirmed exception")
	}
	if p.SessionMeta.Status != profile.StatusAwaitingClarification {
		t.Errorf("status = %q, want %q", p.SessionMeta.Status, profile.StatusAwaitingClarification)
	}

	// Now confirm the same trigger dish
	out, err := s.handleRecordScopedException(RecordExceptionArgs{
		Scope:                profile.ScopeDishSpecific,
		ConflictType:         profile.ConflictDishSpecificException,
		ConflictsWithRuleID:  "rule_sugar",
		TriggerDishOrContext: "bak chang",
		AllowedBehavior:      "half portion with tea",
		FrequencyCap:         "max 1x/2wks",
		ConfirmedByUser:      true,
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if out["confirmed"] != true {
		t.Errorf("expected confirmed=true")
	}

	p2 := s.Snapshot()
	if len(p2.ScopedExceptions) != 1 {
		t.Errorf("expected still 1 exception (updated), got %d", len(p2.ScopedExceptions))
	}
	ex := p2.ScopedExceptions[0]
	if ex.ConfirmedByUser != true {
		t.Errorf("expected exception now confirmed")
	}
	if ex.AllowedBehavior != "half portion with tea" {
		t.Errorf("allowed behavior not updated: %q", ex.AllowedBehavior)
	}
}

func TestConfirmProfileComplete(t *testing.T) {
	s := testStore(t)
	s.handleSetHealthBaseline(SetBaselineArgs{
		DateOfBirth: "1962-06-28",
		Conditions:  []profile.MedicalCondition{profile.ConditionHighBloodPressure},
		Rules: []profile.GuardrailRule{
			{RuleID: "rule_sodium", Category: profile.CategorySodium, Directive: "sodium <= 1500mg/day", Severity: profile.SeverityHardLimit, RationaleCondition: profile.ConditionHighBloodPressure},
		},
	})
	s.handleRecordPalateAnchor(RecordAnchorArgs{
		DishName: "Traditional Braised Pork Belly",
		Role:     profile.RoleAuthenticMatch,
	})
	_, err := s.handleRecordScopedException(RecordExceptionArgs{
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

	prof, err := s.handleConfirmProfileComplete(ConfirmCompleteArgs{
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
	_, err := s.handleConfirmProfileComplete(ConfirmCompleteArgs{
		PlainLanguageSummary: "summary",
	})
	if err == nil {
		t.Fatal("expected error when confirming incomplete profile, got nil")
	}
	if !strings.Contains(err.Error(), "health baseline required before confirmed_complete") {
		t.Errorf("unexpected error: %v", err)
	}
}

func TestConcurrentStoreAccess(t *testing.T) {
	s := testStore(t)
	done := make(chan bool)
	for i := 0; i < 10; i++ {
		go func() {
			s.handleRecordPalateAnchor(RecordAnchorArgs{
				DishName: "Dish",
				Role:     profile.RoleAuthenticMatch,
			})
			done <- true
		}()
	}
	for i := 0; i < 10; i++ {
		<-done
	}
	p := s.Snapshot()
	if len(p.PalateAnchors) != 10 {
		t.Errorf("expected 10 anchors under concurrency, got %d", len(p.PalateAnchors))
	}
}
