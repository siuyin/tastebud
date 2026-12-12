package tools

import (
	"path/filepath"
	"testing"

	"public/internal/profile"
)

func testStore(t *testing.T) *Store {
	t.Helper()
	dbPath := filepath.Join(t.TempDir(), "test.db")
	s, err := NewStore(dbPath, "p1", nil)
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}
	t.Cleanup(func() {
		if err := s.Close(); err != nil {
			t.Logf("store close: %v", err)
		}
	})
	return s
}

func TestProfilePersistsAcrossSessions(t *testing.T) {
	s := testStore(t)

	// Session 1: set health baseline
	s.HandleSetHealthBaseline(SetBaselineArgs{
		DateOfBirth: "1962-06-28",
		Conditions:  []profile.MedicalCondition{profile.ConditionHighBloodPressure},
		Rules: []profile.GuardrailRule{
			{RuleID: "rule_sodium", Category: profile.CategorySodium, Directive: "sodium <= 1500mg/day", Severity: profile.SeverityHardLimit, RationaleCondition: profile.ConditionHighBloodPressure},
		},
		ModelName: "gemini-2.5-flash",
	})

	// Verify data persisted after session 1
	p1 := s.Snapshot("p1")
	if p1.Demographics == nil || p1.Demographics.ComputedAgeYears != 64 {
		t.Errorf("session 1: expected age 64, got %v", p1.Demographics)
	}
	if len(p1.MedicalHistory.Conditions) != 1 || p1.MedicalHistory.Conditions[0] != profile.ConditionHighBloodPressure {
		t.Errorf("session 1: expected conditions=[high_blood_pressure], got %v", p1.MedicalHistory.Conditions)
	}

	// Session 2: simulate a new WebSocket connection reusing the same store
	// (no store.Reset() between sessions)
	res, err := s.HandleGetProfile(GetProfileArgs{ProfileID: "p1"})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !res.Found {
		t.Error("expected found=true after session boundary")
	}
	if res.DateOfBirth != "1962-06-28" {
		t.Errorf("session 2: expected DOB 1962-06-28, got %q", res.DateOfBirth)
	}
	if res.ComputedAge != 64 {
		t.Errorf("session 2: expected age 64, got %d", res.ComputedAge)
	}
	if len(res.Conditions) != 1 || res.Conditions[0] != profile.ConditionHighBloodPressure {
		t.Errorf("session 2: expected conditions=[high_blood_pressure], got %v", res.Conditions)
	}

	// Session 3: add a palate anchor to further verify state accumulation
	s.HandleRecordPalateAnchor(RecordAnchorArgs{
		DishName: "Braised Pork Belly",
		Role:     profile.RoleAuthenticMatch,
	})

	p3 := s.Snapshot("p1")
	if len(p3.PalateAnchors) != 1 {
		t.Errorf("session 3: expected 1 palate anchor, got %d", len(p3.PalateAnchors))
	}
	if p3.PalateAnchors[0].DishName != "Braised Pork Belly" {
		t.Errorf("session 3: expected dish 'Braised Pork Belly', got %q", p3.PalateAnchors[0].DishName)
	}

	// Verify baseline data still intact after adding anchor
	p3again := s.Snapshot("p1")
	if p3again.Demographics == nil || p3again.Demographics.ComputedAgeYears != 64 {
		t.Errorf("session 3: expected age 64 still intact, got %v", p3again.Demographics)
	}
}

func TestMultipleProfileIDs(t *testing.T) {
	s := testStore(t)

	// Set baseline for profile "p1"
	_, err := s.HandleSetHealthBaseline(SetBaselineArgs{
		ProfileID:   "alice-smith",
		DateOfBirth: "1942-03-15",
		Conditions:  []profile.MedicalCondition{profile.ConditionHighBloodPressure},
		Rules: []profile.GuardrailRule{
			{RuleID: "rule_sodium", Category: profile.CategorySodium, Directive: "sodium <= 1500mg/day", Severity: profile.SeverityHardLimit, RationaleCondition: profile.ConditionHighBloodPressure},
		},
		ModelName: "gemini-2.5-flash",
	})
	if err != nil {
		t.Fatalf("unexpected error setting baseline for alice-smith: %v", err)
	}

	// Set baseline for profile "p2" (different ID)
	_, err = s.HandleSetHealthBaseline(SetBaselineArgs{
		ProfileID:   "bob-jones",
		DateOfBirth: "1938-07-22",
		Conditions:  []profile.MedicalCondition{profile.ConditionType2Diabetes},
		Rules: []profile.GuardrailRule{
			{RuleID: "rule_sugar", Category: profile.CategorySugarGlycemic, Directive: "sugar <= 25g/day", Severity: profile.SeverityHardLimit, RationaleCondition: profile.ConditionType2Diabetes},
		},
		ModelName: "gemini-2.5-flash",
	})
	if err != nil {
		t.Fatalf("unexpected error setting baseline for bob-jones: %v", err)
	}

	// Verify both profiles exist
	ids := s.ProfileIDs()
	foundAlice, foundBob := false, false
	for _, id := range ids {
		if id == "alice-smith" {
			foundAlice = true
		}
		if id == "bob-jones" {
			foundBob = true
		}
	}
	if !foundAlice {
		t.Error("expected alice-smith in profile IDs")
	}
	if !foundBob {
		t.Error("expected bob-jones in profile IDs")
	}
	if len(ids) < 2 {
		t.Errorf("expected at least 2 profile IDs, got %d: %v", len(ids), ids)
	}

	// Verify HasProfile
	if !s.HasProfile("alice-smith") {
		t.Error("expected HasProfile(alice-smith) = true")
	}
	if !s.HasProfile("bob-jones") {
		t.Error("expected HasProfile(bob-jones) = true")
	}
	if s.HasProfile("nonexistent") {
		t.Error("expected HasProfile(nonexistent) = false")
	}

	// Verify Snapshot returns independent data for each profile
	alice := s.Snapshot("alice-smith")
	if alice.Demographics == nil || alice.Demographics.DateOfBirth != "1942-03-15" {
		t.Errorf("alice-smith DOB = %q, want 1942-03-15", alice.Demographics.DateOfBirth)
	}
	if alice.MedicalHistory == nil || len(alice.MedicalHistory.Conditions) != 1 || alice.MedicalHistory.Conditions[0] != profile.ConditionHighBloodPressure {
		t.Errorf("alice-smith conditions = %v, want [high_blood_pressure]", alice.MedicalHistory)
	}
	if len(alice.AINutritionGuardrails.Rules) != 1 || alice.AINutritionGuardrails.Rules[0].Directive != "sodium <= 1500mg/day" {
		t.Errorf("alice-smith rules = %v, want [sodium <= 1500mg/day]", alice.AINutritionGuardrails.Rules)
	}

	bob := s.Snapshot("bob-jones")
	if bob.Demographics == nil || bob.Demographics.DateOfBirth != "1938-07-22" {
		t.Errorf("bob-jones DOB = %q, want 1938-07-22", bob.Demographics.DateOfBirth)
	}
	if bob.MedicalHistory == nil || len(bob.MedicalHistory.Conditions) != 1 || bob.MedicalHistory.Conditions[0] != profile.ConditionType2Diabetes {
		t.Errorf("bob-jones conditions = %v, want [type_2_diabetes]", bob.MedicalHistory)
	}
	if len(bob.AINutritionGuardrails.Rules) != 1 || bob.AINutritionGuardrails.Rules[0].Directive != "sugar <= 25g/day" {
		t.Errorf("bob-jones rules = %v, want [sugar <= 25g/day]", bob.AINutritionGuardrails.Rules)
	}

	// Verify alice-smith doesn't have bob's data
	if alice.MedicalHistory != nil && len(alice.MedicalHistory.Conditions) > 0 {
		for _, c := range alice.MedicalHistory.Conditions {
			if c == profile.ConditionType2Diabetes {
				t.Error("alice-smith should not have type_2_diabetes condition")
			}
		}
	}

	// Verify GetProfile returns found=true for both
	resAlice, err := s.HandleGetProfile(GetProfileArgs{ProfileID: "alice-smith"})
	if err != nil {
		t.Fatalf("unexpected error getting alice-smith: %v", err)
	}
	if !resAlice.Found {
		t.Error("expected found=true for alice-smith")
	}
	if resAlice.ComputedAge != 84 {
		t.Errorf("alice-smith computed age = %d, want 84", resAlice.ComputedAge)
	}

	resBob, err := s.HandleGetProfile(GetProfileArgs{ProfileID: "bob-jones"})
	if err != nil {
		t.Fatalf("unexpected error getting bob-jones: %v", err)
	}
	if !resBob.Found {
		t.Error("expected found=true for bob-jones")
	}
	if resBob.ComputedAge != 88 {
		t.Errorf("bob-jones computed age = %d, want 88", resBob.ComputedAge)
	}

	// Verify GetProfile returns found=false for nonexistent
	resNone, err := s.HandleGetProfile(GetProfileArgs{ProfileID: "nonexistent-user"})
	if err != nil {
		t.Fatalf("unexpected error getting nonexistent-user: %v", err)
	}
	if resNone.Found {
		t.Error("expected found=false for nonexistent-user")
	}

	// Verify profile persistence: updating one doesn't affect the other
	out, err := s.HandleRecordPalateAnchor(RecordAnchorArgs{
		ProfileID:           "alice-smith",
		DishName:            "Steamed Fish",
		Role:                profile.RoleAuthenticMatch,
		ExtractedAffinities: []string{"fish", "steamed"},
	})
	if err != nil {
		t.Fatalf("unexpected error recording palate anchor: %v", err)
	}
	if !out["recorded"].(bool) {
		t.Error("expected recorded=true")
	}

	aliceAgain := s.Snapshot("alice-smith")
	if len(aliceAgain.PalateAnchors) != 1 || aliceAgain.PalateAnchors[0].DishName != "Steamed Fish" {
		t.Errorf("alice-smith anchors = %v, want [Steamed Fish]", aliceAgain.PalateAnchors)
	}

	bobAgain := s.Snapshot("bob-jones")
	if len(bobAgain.PalateAnchors) != 0 {
		t.Errorf("bob-jones should have 0 anchors, got %d", len(bobAgain.PalateAnchors))
	}
}

func TestSQLitePersistenceAcrossStoreReopen(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "persist.db")

	// Store 1: create and populate
	s1, err := NewStore(dbPath, "p1", nil)
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}
	_, err = s1.HandleSetHealthBaseline(SetBaselineArgs{
		ProfileID:   "alice-smith",
		DateOfBirth: "1942-03-15",
		Conditions:  []profile.MedicalCondition{profile.ConditionHighBloodPressure},
		Rules: []profile.GuardrailRule{
			{RuleID: "rule_sodium", Category: profile.CategorySodium, Directive: "sodium <= 1500mg/day", Severity: profile.SeverityHardLimit, RationaleCondition: profile.ConditionHighBloodPressure},
		},
		ModelName: "gemini-2.5-flash",
	})
	if err != nil {
		t.Fatalf("set baseline: %v", err)
	}
	if err := s1.Close(); err != nil {
		t.Fatalf("close store 1: %v", err)
	}

	// Store 2: reopen same DB (simulates server restart)
	s2, err := NewStore(dbPath, "p1", nil)
	if err != nil {
		t.Fatalf("NewStore reopen: %v", err)
	}
	t.Cleanup(func() {
		if err := s2.Close(); err != nil {
			t.Logf("store close: %v", err)
		}
	})

	// Profile should still exist
	if !s2.HasProfile("alice-smith") {
		t.Error("expected alice-smith to persist across store reopen")
	}

	// Data should be intact
	p := s2.Snapshot("alice-smith")
	if p.Demographics == nil || p.Demographics.DateOfBirth != "1942-03-15" {
		t.Errorf("persisted DOB = %q, want 1942-03-15", p.Demographics.DateOfBirth)
	}
	if p.MedicalHistory == nil || len(p.MedicalHistory.Conditions) != 1 || p.MedicalHistory.Conditions[0] != profile.ConditionHighBloodPressure {
		t.Errorf("persisted conditions = %v, want [high_blood_pressure]", p.MedicalHistory)
	}
	if len(p.AINutritionGuardrails.Rules) != 1 || p.AINutritionGuardrails.Rules[0].Directive != "sodium <= 1500mg/day" {
		t.Errorf("persisted rules = %v, want [sodium <= 1500mg/day]", p.AINutritionGuardrails.Rules)
	}

	// get_user_profile should return found=true
	res, err := s2.HandleGetProfile(GetProfileArgs{ProfileID: "alice-smith"})
	if err != nil {
		t.Fatalf("get profile: %v", err)
	}
	if !res.Found {
		t.Error("expected found=true after store reopen")
	}
	if res.ComputedAge != 84 {
		t.Errorf("computed age = %d, want 84", res.ComputedAge)
	}
}
