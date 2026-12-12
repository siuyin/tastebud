package tools

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"strings"

	"google.golang.org/adk/v2/agent"
	"google.golang.org/adk/v2/tool"
	"google.golang.org/adk/v2/tool/functiontool"

	"public/internal/profile"
)

// --- Tool 2: SearchContrastingExamples ---

type SearchExamplesArgs struct {
	ProfileID      string `json:"profile_id" jsonschema:"The user's profile ID"`
	SpokenAffinity string `json:"spoken_affinity" jsonschema:"Extracted food or flavor affinity from user speech"`
}

type DishCandidate struct {
	Role        profile.DishExampleRole `json:"role"`
	DishName    string                  `json:"dish_name"`
	Description string                  `json:"description"`
}

type SearchExamplesResult struct {
	Candidates []DishCandidate `json:"candidates"`
}

func (s *Store) HandleSearchExamples(args SearchExamplesArgs, httpClient ...*http.Client) (SearchExamplesResult, error) {
	prof := s.Snapshot(args.ProfileID)
	hasGI := false
	if prof.MedicalHistory != nil {
		for _, c := range prof.MedicalHistory.Conditions {
			if c.IsGastrointestinal() {
				hasGI = true
			}
		}
	}

	affinity := strings.TrimSpace(args.SpokenAffinity)
	if affinity == "" {
		affinity = "food"
	}

	// Try Tavily web search first for relevant alternatives based on the user's affinity
	apiKey := os.Getenv("TAVILY_API_KEY")
	if apiKey != "" {
		candidates, err := s.searchExamplesViaTavily(affinity, hasGI, httpClient...)
		if err == nil && len(candidates) == 3 {
			return SearchExamplesResult{Candidates: candidates}, nil
		}
	}

	// Fallback: hardcoded examples adapted to GI/chronic profile
	if hasGI {
		return SearchExamplesResult{
			Candidates: []DishCandidate{
				{Role: profile.RoleAuthenticMatch, DishName: "Traditional Steamed Minced Pork with Water Chestnuts", Description: "Classic home-steamed patty, rich umami"},
				{Role: profile.RoleNutritionistHybrid, DishName: "Soft Steamed Silken Tofu & Minced Chicken with Ginger Broth", Description: "Gentle on stomach lining, non-irritating, high digestible protein"},
				{Role: profile.RoleAdjacentContrast, DishName: "Teochew Clear Fish & Napa Cabbage Soup", Description: "Light, soothing broth with soft-cooked greens"},
			},
		}, nil
	}

	return SearchExamplesResult{
		Candidates: []DishCandidate{
			{Role: profile.RoleAuthenticMatch, DishName: "Traditional Braised Pork Belly (Tau Eu Bak)", Description: "Rich fermented soybean & dark soy braise"},
			{Role: profile.RoleNutritionistHybrid, DishName: "Lean Pork Loin & Napa Cabbage Low-Sodium Soybean Braise", Description: "Same savory taucu aroma with 50% vegetable volume and reduced saturated fat"},
			{Role: profile.RoleAdjacentContrast, DishName: "Braised Chicken Thigh with Shiitake Mushrooms", Description: "Tender braised texture with lighter lipid profile"},
		},
	}, nil
}

// searchExamplesViaTavily uses Tavily to find 3 contrasting dishes based on the user's spoken affinity.
func (s *Store) searchExamplesViaTavily(affinity string, hasGI bool, httpClient ...*http.Client) ([]DishCandidate, error) {
	query := fmt.Sprintf("%s similar dishes alternatives recipe variations", affinity)
	if hasGI {
		query = fmt.Sprintf("%s gentle easy to digest stomach friendly alternatives", affinity)
	}

	body, _ := json.Marshal(map[string]any{
		"api_key":        os.Getenv("TAVILY_API_KEY"),
		"query":          query,
		"search_depth":   "basic",
		"include_answer": true,
		"max_results":    5,
	})

	baseURL := os.Getenv("TAVILY_BASE_URL")
	if baseURL == "" {
		baseURL = "https://api.tavily.com/search"
	}

	client := http.DefaultClient
	if len(httpClient) > 0 && httpClient[0] != nil {
		client = httpClient[0]
	}

	req, err := http.NewRequest("POST", baseURL, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}

	req.Header.Set("Content-Type", "application/json")

	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}

	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("tavily search failed: status %d", resp.StatusCode)
	}

	var result TavilySearchResult
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		return nil, err
	}

	candidates := make([]DishCandidate, 0, 3)
	roles := []profile.DishExampleRole{profile.RoleAuthenticMatch, profile.RoleNutritionistHybrid, profile.RoleAdjacentContrast}

	for i, r := range result.Results {
		if i >= 3 {
			break
		}
		candidates = append(candidates, DishCandidate{
			Role:        roles[i],
			DishName:    r.Title,
			Description: r.Content,
		})
	}

	if len(candidates) < 3 {
		return nil, fmt.Errorf("not enough results from tavily: %d", len(candidates))
	}
	return candidates, nil
}

func (s *Store) SearchExamplesTool() (tool.Tool, error) {
	return functiontool.New(functiontool.Config{
		Name:        "search_contrasting_examples",
		Description: "Searches local/home dishes returning 3 contrasting roles (authentic_match, nutritionist_hybrid, adjacent_contrast) filtered against active medical guardrails so the user can refine their taste.",
	}, func(ctx agent.Context, args SearchExamplesArgs) (SearchExamplesResult, error) {
		return s.HandleSearchExamples(args)
	})
}
