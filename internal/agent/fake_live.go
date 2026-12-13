package agent

import (
	"context"
	"fmt"
	"regexp"
	"strings"
	"sync"

	"google.golang.org/genai"
)

// fakeLiveSession is a scripted, in-process stand-in for a Gemini Live
// session. It lets E2E tests exercise the full browser -> WebSocket ->
// tool-dispatch -> SSE path deterministically, without a real model,
// network, or API quota. Select it with TASTEBUD_FAKE_LIVE=1.
//
// The fake reacts to the text the browser sends (the same texts the real
// flow produces) by emitting tool calls, and reacts to tool responses by
// emitting model text — mirroring the real model turn structure closely
// enough for UI/profile assertions.
type fakeLiveSession struct {
	queue     chan *genai.LiveServerMessage
	done      chan struct{}
	closeOnce sync.Once

	mu             sync.Mutex
	profileID      string
	candidates     []fakeCandidate
	lastAnchorDish string
	callSeq        int
}

type fakeCandidate struct {
	Role     string
	DishName string
}

var (
	fakeProfileIDRe = regexp.MustCompile(`(?i)profile ID is ([A-Za-z0-9_-]+)`)
	fakeDOBRe       = regexp.MustCompile(`\d{4}-\d{2}-\d{2}`)
	fakeLikeRe      = regexp.MustCompile(`(?i)\bi like (.+)$`)
)

func newFakeLiveSession() *fakeLiveSession {
	return &fakeLiveSession{
		queue: make(chan *genai.LiveServerMessage, 64),
		done:  make(chan struct{}),
	}
}

// Compile-time check: the fake must satisfy the liveConn interface.
var _ liveConn = (*fakeLiveSession)(nil)

func (f *fakeLiveSession) Receive() (*genai.LiveServerMessage, error) {
	select {
	case msg := <-f.queue:
		return msg, nil
	case <-f.done:
		return nil, context.Canceled
	}
}

func (f *fakeLiveSession) SendRealtimeInput(genai.LiveRealtimeInput) error {
	return nil
}

func (f *fakeLiveSession) SendClientContent(input genai.LiveClientContentInput) error {
	select {
	case <-f.done:
		return nil
	default:
	}

	text := strings.TrimSpace(clientContentText(input))
	if text == "" {
		return nil
	}

	f.handleUserText(text)
	return nil
}

func (f *fakeLiveSession) SendToolResponse(input genai.LiveToolResponseInput) error {
	for _, fr := range input.FunctionResponses {
		f.handleToolResponse(fr)
	}

	return nil
}

func (f *fakeLiveSession) Close() error {
	f.closeOnce.Do(func() { close(f.done) })

	return nil
}

func clientContentText(input genai.LiveClientContentInput) string {
	var sb strings.Builder
	for _, turn := range input.Turns {
		if turn == nil {
			continue
		}
		for _, part := range turn.Parts {
			if part != nil && part.Text != "" {
				sb.WriteString(part.Text)
				sb.WriteString(" ")
			}
		}
	}

	return sb.String()
}

func (f *fakeLiveSession) enqueue(msg *genai.LiveServerMessage) {
	select {
	case f.queue <- msg:
	case <-f.done:
	}
}

func (f *fakeLiveSession) enqueueText(text string) {
	f.enqueue(&genai.LiveServerMessage{
		ServerContent: &genai.LiveServerContent{
			OutputTranscription: &genai.Transcription{Text: text, Finished: true},
			TurnComplete:        true,
		},
	})
}

func (f *fakeLiveSession) enqueueToolCall(name string, args map[string]any) {
	f.mu.Lock()
	f.callSeq++
	id := fmt.Sprintf("fake_call_%d", f.callSeq)
	f.mu.Unlock()

	f.enqueue(&genai.LiveServerMessage{
		ToolCall: &genai.LiveServerToolCall{
			FunctionCalls: []*genai.FunctionCall{
				{ID: id, Name: name, Args: args},
			},
		},
	})
}

func (f *fakeLiveSession) currentProfileID() string {
	f.mu.Lock()
	defer f.mu.Unlock()

	return f.profileID
}

func (f *fakeLiveSession) handleUserText(text string) {
	lower := strings.ToLower(text)

	if strings.Contains(lower, "please introduce yourself") {
		f.enqueueText("Hello, I'm TasteBud, your warm culinary companion. Please type your profile ID so I can pull up your profile.")
		return
	}

	if m := fakeProfileIDRe.FindStringSubmatch(text); m != nil {
		f.mu.Lock()
		f.profileID = m[1]
		f.mu.Unlock()

		f.enqueueToolCall("get_user_profile", map[string]any{"profile_id": m[1]})
		return
	}

	if strings.Contains(lower, "date of birth") {
		f.handleBaselineText(text, lower)
		return
	}

	if strings.Contains(lower, "remove") && strings.Contains(lower, "anchor") {
		dish := parseFakeRemoveDish(text)
		f.mu.Lock()
		if dish == "" {
			dish = f.lastAnchorDish
		}
		f.mu.Unlock()

		f.enqueueToolCall("remove_palate_anchor", map[string]any{
			"profile_id": f.currentProfileID(),
			"dish_name":  dish,
		})
		return
	}

	if strings.Contains(lower, "authentic match") {
		f.handleAuthenticMatch()
		return
	}

	if m := fakeLikeRe.FindStringSubmatch(text); m != nil {
		affinity := strings.TrimSpace(m[1])
		f.enqueueToolCall("search_contrasting_examples", map[string]any{
			"profile_id":      f.currentProfileID(),
			"spoken_affinity": affinity,
		})
		return
	}

	if strings.Contains(lower, "health benefits") || strings.Contains(lower, "what are") || strings.Contains(lower, "what is") {
		f.enqueueToolCall("tavily_search", map[string]any{
			"profile_id": f.currentProfileID(),
			"query":      text,
		})
		return
	}

	f.enqueueText("Thanks for sharing that. How can I help with your food profile today?")
}

func (f *fakeLiveSession) handleBaselineText(text, lower string) {
	dob := fakeDOBRe.FindString(text)
	if dob == "" {
		f.enqueueText("Could you share your date of birth in YYYY-MM-DD format?")
		return
	}

	conditions := []string{"none"}
	category := "other"
	if strings.Contains(lower, "high blood pressure") {
		conditions = []string{"high_blood_pressure"}
		category = "sodium"
	}

	f.enqueueToolCall("set_health_baseline", map[string]any{
		"profile_id":    f.currentProfileID(),
		"date_of_birth": dob,
		"conditions":    conditions,
		"rules": []map[string]any{
			{
				"rule_id":             "rule_sodium",
				"category":            category,
				"directive":           "Limit sodium intake",
				"severity":            "strong_guidance",
				"rationale_condition": conditions[0],
			},
		},
		"model_name": "fake-live",
	})
}

func (f *fakeLiveSession) handleAuthenticMatch() {
	f.mu.Lock()
	dish := ""
	for _, c := range f.candidates {
		if c.Role == "authentic_match" {
			dish = c.DishName
			break
		}
	}
	if dish != "" {
		f.lastAnchorDish = dish
	}
	profileID := f.profileID
	f.mu.Unlock()

	if dish == "" {
		f.enqueueText("Please tell me a dish you enjoy first, and I'll offer some options.")
		return
	}

	f.enqueueToolCall("record_palate_anchor", map[string]any{
		"profile_id":           profileID,
		"dish_name":            dish,
		"role":                 "authentic_match",
		"extracted_affinities": []string{"fake affinity"},
	})
}

func parseFakeRemoveDish(text string) string {
	lower := strings.ToLower(text)
	idx := strings.Index(lower, "remove the ")
	if idx < 0 {
		return ""
	}

	rest := strings.TrimSpace(text[idx+len("remove the "):])
	rest = strings.TrimSuffix(rest, " anchor")
	rest = strings.TrimSuffix(rest, "anchor")

	return strings.TrimSpace(rest)
}

func (f *fakeLiveSession) handleToolResponse(fr *genai.FunctionResponse) {
	resp := fr.Response
	if resp == nil {
		resp = map[string]any{}
	}

	switch fr.Name {
	case "search_contrasting_examples":
		f.captureCandidates(resp)
		f.enqueueText(f.optionsText())
	case "set_health_baseline":
		f.enqueueText("Thank you — I've saved your health baseline and tailored your nutrition guardrails.")
	case "get_user_profile":
		f.enqueueText("Welcome. I have your profile ready — how can I help today?")
	case "record_palate_anchor":
		f.mu.Lock()
		dish := f.lastAnchorDish
		f.mu.Unlock()

		f.enqueueText(fmt.Sprintf("Saved %s as your palate anchor.", dish))
	case "remove_palate_anchor":
		f.enqueueText("I've removed that palate anchor from your profile.")
	case "tavily_search":
		f.enqueueText(fakeTavilyText(resp))
	default:
		f.enqueueText("Done.")
	}
}

func (f *fakeLiveSession) captureCandidates(resp map[string]any) {
	candidates := parseFakeCandidates(resp["candidates"])
	if len(candidates) == 0 {
		return
	}

	f.mu.Lock()
	f.candidates = candidates
	f.mu.Unlock()
}

func parseFakeCandidates(raw any) []fakeCandidate {
	switch v := raw.(type) {
	case []map[string]any:
		candidates := make([]fakeCandidate, 0, len(v))
		for _, c := range v {
			candidates = append(candidates, fakeCandidate{
				Role:     fakeString(c["role"]),
				DishName: fakeString(c["dish_name"]),
			})
		}

		return candidates
	case []any:
		candidates := make([]fakeCandidate, 0, len(v))
		for _, item := range v {
			m, ok := item.(map[string]any)
			if !ok {
				continue
			}
			candidates = append(candidates, fakeCandidate{
				Role:     fakeString(m["role"]),
				DishName: fakeString(m["dish_name"]),
			})
		}

		return candidates
	default:
		return nil
	}
}

func fakeString(v any) string {
	s, _ := v.(string)

	return s
}

func (f *fakeLiveSession) optionsText() string {
	f.mu.Lock()
	defer f.mu.Unlock()

	if len(f.candidates) == 0 {
		return "I found 3 options for you: authentic_match, nutritionist_hybrid, and adjacent_contrast. Which appeals most?"
	}

	parts := make([]string, 0, len(f.candidates))
	for _, c := range f.candidates {
		parts = append(parts, fmt.Sprintf("%s — %s", c.Role, c.DishName))
	}

	return fmt.Sprintf("I found 3 options for you: %s. Which appeals most?", strings.Join(parts, "; "))
}

func fakeTavilyText(resp map[string]any) string {
	if answer := fakeString(resp["answer"]); answer != "" {
		return answer
	}

	if titles := parseFakeResultTitles(resp["results"]); len(titles) > 0 {
		return "Here's what I found: " + strings.Join(titles, "; ")
	}

	return "Steamed fish is a nutritious choice rich in lean protein and omega-3 fatty acids."
}

func parseFakeResultTitles(raw any) []string {
	switch v := raw.(type) {
	case []map[string]any:
		titles := make([]string, 0, len(v))
		for _, r := range v {
			if t := fakeString(r["title"]); t != "" {
				titles = append(titles, t)
			}
		}

		return titles
	case []any:
		titles := make([]string, 0, len(v))
		for _, item := range v {
			m, ok := item.(map[string]any)
			if !ok {
				continue
			}
			if t := fakeString(m["title"]); t != "" {
				titles = append(titles, t)
			}
		}

		return titles
	default:
		return nil
	}
}
