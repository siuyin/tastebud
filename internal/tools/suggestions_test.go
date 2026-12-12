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
