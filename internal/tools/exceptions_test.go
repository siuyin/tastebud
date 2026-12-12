package tools

import (
	"strings"
	"testing"

	"public/internal/profile"
)

func TestRecordScopedExceptionNew(t *testing.T) {
	s := testStore(t)
	s.HandleSetHealthBaseline(SetBaselineArgs{
		DateOfBirth: "1958-11-15",
		Conditions:  []profile.MedicalCondition{profile.ConditionType2Diabetes},
		Rules: []profile.GuardrailRule{
			{RuleID: "rule_sugar", Category: profile.CategorySugarGlycemic, Directive: "minimal added sugar", Severity: profile.SeverityHardLimit, RationaleCondition: profile.ConditionType2Diabetes},
		},
	})
	out, err := s.HandleRecordScopedException(RecordExceptionArgs{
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

	p := s.Snapshot("p1")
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
	s.HandleSetHealthBaseline(SetBaselineArgs{
		DateOfBirth: "1958-11-15",
		Conditions:  []profile.MedicalCondition{profile.ConditionType2Diabetes},
		Rules: []profile.GuardrailRule{
			{RuleID: "rule_sugar", Category: profile.CategorySugarGlycemic, Directive: "minimal added sugar", Severity: profile.SeverityHardLimit, RationaleCondition: profile.ConditionType2Diabetes},
		},
	})
	_, err := s.HandleRecordScopedException(RecordExceptionArgs{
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
	s.HandleSetHealthBaseline(SetBaselineArgs{
		DateOfBirth: "1958-11-15",
		Conditions:  []profile.MedicalCondition{profile.ConditionType2Diabetes},
		Rules: []profile.GuardrailRule{
			{RuleID: "rule_sugar", Category: profile.CategorySugarGlycemic, Directive: "minimal added sugar", Severity: profile.SeverityHardLimit, RationaleCondition: profile.ConditionType2Diabetes},
		},
	})
	// First record unconfirmed
	_, err := s.HandleRecordScopedException(RecordExceptionArgs{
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
	p := s.Snapshot("p1")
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
	out, err := s.HandleRecordScopedException(RecordExceptionArgs{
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

	p2 := s.Snapshot("p1")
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
