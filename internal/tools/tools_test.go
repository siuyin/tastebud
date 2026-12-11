package tools

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"public/internal/profile"
)

func testStore(t *testing.T) *Store {
	t.Helper()
	return NewStore("p1", nil)
}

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
	p := s.Snapshot()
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

func TestSearchExamplesNoGI(t *testing.T) {
	oldBaseURL := os.Getenv("TAVILY_BASE_URL")
	defer func() { os.Setenv("TAVILY_BASE_URL", oldBaseURL) }()

	mockServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]any{
			"answer": "Braised pork alternatives",
			"results": []map[string]any{
				{"title": "Traditional Braised Pork Belly (Tau Eu Bak)", "url": "https://example.com/pork", "content": "Rich fermented soybean braise", "score": 0.95},
				{"title": "Lean Pork Loin & Napa Cabbage Low-Sodium Soybean Braise", "url": "https://example.com/loin", "content": "Reduced saturated fat", "score": 0.90},
				{"title": "Braised Chicken Thigh with Shiitake Mushrooms", "url": "https://example.com/chicken", "content": "Lighter lipid profile", "score": 0.85},
			},
		})
	}))
	defer mockServer.Close()

	os.Setenv("TAVILY_BASE_URL", mockServer.URL)

	s := testStore(t)
	s.HandleSetHealthBaseline(SetBaselineArgs{
		DateOfBirth: "1962-06-28",
		Conditions:  []profile.MedicalCondition{profile.ConditionHighBloodPressure},
		Rules:       []profile.GuardrailRule{{RuleID: "r1", Category: profile.CategorySodium}},
		ModelName:   "m",
	})
	res, err := s.HandleSearchExamples(SearchExamplesArgs{SpokenAffinity: "braised pork"}, mockServer.Client())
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
	oldBaseURL := os.Getenv("TAVILY_BASE_URL")
	defer func() { os.Setenv("TAVILY_BASE_URL", oldBaseURL) }()

	mockServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]any{
			"answer": "GI-friendly dish alternatives",
			"results": []map[string]any{
				{"title": "Steamed Minced Pork with Water Chestnuts", "url": "https://example.com/pork", "content": "Classic home-steamed patty", "score": 0.95},
				{"title": "Soft Steamed Silken Tofu & Minced Chicken with Ginger Broth", "url": "https://example.com/tofu", "content": "Gentle on stomach lining", "score": 0.90},
				{"title": "Teochew Clear Fish & Napa Cabbage Soup", "url": "https://example.com/fish", "content": "Light soothing broth", "score": 0.85},
			},
		})
	}))
	defer mockServer.Close()

	os.Setenv("TAVILY_BASE_URL", mockServer.URL)

	s := testStore(t)
	s.HandleSetHealthBaseline(SetBaselineArgs{
		DateOfBirth: "1962-06-28",
		Conditions:  []profile.MedicalCondition{profile.ConditionStomachUlcer},
	})
	res, err := s.HandleSearchExamples(SearchExamplesArgs{SpokenAffinity: "soft steamed fish"}, mockServer.Client())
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
	out, err := s.HandleRecordPalateAnchor(RecordAnchorArgs{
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
	out2, err := s.HandleRecordPalateAnchor(RecordAnchorArgs{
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

func TestConcurrentStoreAccess(t *testing.T) {
	s := testStore(t)
	done := make(chan bool)
	for i := 0; i < 10; i++ {
		go func() {
			s.HandleRecordPalateAnchor(RecordAnchorArgs{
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

func TestRemovePalateAnchorByID(t *testing.T) {
	s := testStore(t)
	s.HandleRecordPalateAnchor(RecordAnchorArgs{DishName: "Dish A", Role: profile.RoleAuthenticMatch})
	s.HandleRecordPalateAnchor(RecordAnchorArgs{DishName: "Dish B", Role: profile.RoleAuthenticMatch})
	s.HandleRecordPalateAnchor(RecordAnchorArgs{DishName: "Dish C", Role: profile.RoleAuthenticMatch})

	p := s.Snapshot()
	if len(p.PalateAnchors) != 3 {
		t.Fatalf("expected 3 anchors, got %d", len(p.PalateAnchors))
	}
	if p.PalateAnchors[0].AnchorID == p.PalateAnchors[1].AnchorID || p.PalateAnchors[1].AnchorID == p.PalateAnchors[2].AnchorID {
		t.Error("anchor IDs must be unique")
	}

	// Remove middle anchor by ID
	out, err := s.HandleRemovePalateAnchor(RemoveAnchorArgs{AnchorID: p.PalateAnchors[1].AnchorID})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !out.Removed {
		t.Error("expected removed=true")
	}
	if out.Remaining != 2 {
		t.Errorf("expected 2 remaining anchors, got %d", out.Remaining)
	}

	p2 := s.Snapshot()
	if len(p2.PalateAnchors) != 2 {
		t.Fatalf("expected 2 anchors after removal, got %d", len(p2.PalateAnchors))
	}
	if p2.PalateAnchors[0].DishName != "Dish A" || p2.PalateAnchors[1].DishName != "Dish C" {
		t.Errorf("unexpected anchors after removal: %v", p2.PalateAnchors)
	}

	// New anchor must not reuse a deleted ID
	s.HandleRecordPalateAnchor(RecordAnchorArgs{DishName: "Dish D", Role: profile.RoleAuthenticMatch})
	p3 := s.Snapshot()
	if len(p3.PalateAnchors) != 3 {
		t.Fatalf("expected 3 anchors after re-add, got %d", len(p3.PalateAnchors))
	}
	ids := map[string]bool{}
	for _, a := range p3.PalateAnchors {
		if ids[a.AnchorID] {
			t.Errorf("duplicate anchor_id %q after deletion/re-add", a.AnchorID)
		}
		ids[a.AnchorID] = true
	}
}

func TestRemovePalateAnchorByDishName(t *testing.T) {
	s := testStore(t)
	s.HandleRecordPalateAnchor(RecordAnchorArgs{DishName: "Dim Sum Yam Fritters", Role: profile.RoleAuthenticMatch})

	out, err := s.HandleRemovePalateAnchor(RemoveAnchorArgs{DishName: "Dim Sum Yam Fritters"})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !out.Removed {
		t.Error("expected removed=true")
	}
	if out.DishName != "Dim Sum Yam Fritters" {
		t.Errorf("removed dish_name = %q", out.DishName)
	}

	p := s.Snapshot()
	if len(p.PalateAnchors) != 0 {
		t.Errorf("expected 0 anchors after removal, got %d", len(p.PalateAnchors))
	}
}

func TestRemovePalateAnchorNotFound(t *testing.T) {
	s := testStore(t)
	s.HandleRecordPalateAnchor(RecordAnchorArgs{DishName: "Only Dish", Role: profile.RoleAuthenticMatch})

	out, err := s.HandleRemovePalateAnchor(RemoveAnchorArgs{AnchorID: "anc_99"})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if out.Removed {
		t.Error("expected removed=false for unknown anchor_id")
	}

	out2, err := s.HandleRemovePalateAnchor(RemoveAnchorArgs{DishName: "Non Existent"})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if out2.Removed {
		t.Error("expected removed=false for unknown dish_name")
	}

	p := s.Snapshot()
	if len(p.PalateAnchors) != 1 {
		t.Errorf("expected 1 anchor unchanged, got %d", len(p.PalateAnchors))
	}
}

func TestRemovePalateAnchorEmpty(t *testing.T) {
	s := testStore(t)
	out, err := s.HandleRemovePalateAnchor(RemoveAnchorArgs{AnchorID: "anc_01"})
	if err != nil {
		t.Fatalf("unexpected error on empty store: %v", err)
	}
	if out.Removed {
		t.Error("expected removed=false on empty store")
	}
}

func TestTavilySearchMissingAPIKey(t *testing.T) {
	oldKey := os.Getenv("TAVILY_API_KEY")
	os.Unsetenv("TAVILY_API_KEY")
	defer func() { os.Setenv("TAVILY_API_KEY", oldKey) }()

	s := testStore(t)
	_, err := s.HandleTavilySearch(TavilySearchArgs{Query: "best dim sum singapore"})
	if err == nil {
		t.Fatal("expected error when TAVILY_API_KEY is unset, got nil")
	}
	if !strings.Contains(err.Error(), "TAVILY_API_KEY not set") {
		t.Errorf("unexpected error: %v", err)
	}
}

func TestTavilySearchSuccess(t *testing.T) {
	oldKey := os.Getenv("TAVILY_API_KEY")
	os.Setenv("TAVILY_API_KEY", "test-key-123")
	defer func() { os.Setenv("TAVILY_API_KEY", oldKey) }()

	oldBaseURL := os.Getenv("TAVILY_BASE_URL")
	defer func() { os.Setenv("TAVILY_BASE_URL", oldBaseURL) }()

	mockServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "expected POST", http.StatusMethodNotAllowed)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]any{
			"answer": "Dim sum is a style of Chinese cuisine.",
			"results": []map[string]any{
				{"title": "Dim Sum Guide", "url": "https://example.com/dimsum", "content": "Small bite-sized portions of food", "score": 0.95},
				{"title": "Yum Cha History", "url": "https://example.com/yumcha", "content": "Cantonese tradition of dim sum", "score": 0.88},
			},
		})
	}))
	defer mockServer.Close()

	os.Setenv("TAVILY_BASE_URL", mockServer.URL)

	s := testStore(t)
	result, err := s.HandleTavilySearch(TavilySearchArgs{Query: "dim sum"}, mockServer.Client())
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if result.Answer != "Dim sum is a style of Chinese cuisine." {
		t.Errorf("answer = %q", result.Answer)
	}
	if len(result.Results) != 2 {
		t.Errorf("expected 2 results, got %d", len(result.Results))
	}
	if result.Results[0].Title != "Dim Sum Guide" {
		t.Errorf("first result title = %q", result.Results[0].Title)
	}
	if result.Results[0].Score != 0.95 {
		t.Errorf("first result score = %v", result.Results[0].Score)
	}
}

func TestTavilySearchHTTPError(t *testing.T) {
	oldKey := os.Getenv("TAVILY_API_KEY")
	os.Setenv("TAVILY_API_KEY", "test-key-123")
	defer func() { os.Setenv("TAVILY_API_KEY", oldKey) }()

	oldBaseURL := os.Getenv("TAVILY_BASE_URL")
	defer func() { os.Setenv("TAVILY_BASE_URL", oldBaseURL) }()

	mockServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "rate limited", http.StatusTooManyRequests)
	}))
	defer mockServer.Close()

	os.Setenv("TAVILY_BASE_URL", mockServer.URL)

	s := testStore(t)
	_, err := s.HandleTavilySearch(TavilySearchArgs{Query: "dim sum"}, mockServer.Client())
	if err == nil {
		t.Fatal("expected error for non-200 status, got nil")
	}
	if !strings.Contains(err.Error(), "status 429") {
		t.Errorf("unexpected error: %v", err)
	}
}
