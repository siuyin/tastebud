package tools

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
)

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
