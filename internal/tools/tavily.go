package tools

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"os"

	"google.golang.org/adk/v2/agent"
	"google.golang.org/adk/v2/tool"
	"google.golang.org/adk/v2/tool/functiontool"
)

// --- Tool 6: TavilyWebSearch ---

type TavilySearchArgs struct {
	ProfileID string `json:"profile_id" jsonschema:"The user's profile ID"`
	Query     string `json:"query" jsonschema:"The search query to look up on the web"`
}

type TavilyResult struct {
	Title   string  `json:"title"`
	URL     string  `json:"url"`
	Content string  `json:"content"`
	Score   float64 `json:"score"`
}

type TavilySearchResult struct {
	Answer  string         `json:"answer"`
	Results []TavilyResult `json:"results"`
}

func (s *Store) HandleTavilySearch(args TavilySearchArgs, httpClient ...*http.Client) (TavilySearchResult, error) {
	apiKey := os.Getenv("TAVILY_API_KEY")
	if apiKey == "" {
		return TavilySearchResult{}, fmt.Errorf("TAVILY_API_KEY not set")
	}

	baseURL := os.Getenv("TAVILY_BASE_URL")
	if baseURL == "" {
		baseURL = "https://api.tavily.com/search"
	}

	client := http.DefaultClient
	if len(httpClient) > 0 && httpClient[0] != nil {
		client = httpClient[0]
	}

	body, _ := json.Marshal(map[string]any{
		"api_key":        apiKey,
		"query":          args.Query,
		"search_depth":   "basic",
		"include_answer": true,
		"max_results":    5,
	})

	req, err := http.NewRequest("POST", baseURL, bytes.NewReader(body))
	if err != nil {
		return TavilySearchResult{}, err
	}
	req.Header.Set("Content-Type", "application/json")

	resp, err := client.Do(req)
	if err != nil {
		return TavilySearchResult{}, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return TavilySearchResult{}, fmt.Errorf("tavily search failed: status %d", resp.StatusCode)
	}

	var result TavilySearchResult
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		return TavilySearchResult{}, err
	}
	return result, nil
}

func (s *Store) TavilySearchTool() (tool.Tool, error) {
	return functiontool.New(functiontool.Config{
		Name:        "tavily_search",
		Description: "Searches the web for current information using Tavily. Use this when the user asks about topics beyond their personal profile, such as restaurants, ingredients, nutrition facts, or food trends.",
	}, func(ctx agent.Context, args TavilySearchArgs) (TavilySearchResult, error) {
		return s.HandleTavilySearch(args)
	})
}
