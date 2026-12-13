package agent

import (
	"context"
	"fmt"
	"log"
	"os"
	"strings"
	"sync"

	"google.golang.org/adk/v2/session"
	"google.golang.org/genai"

	"public/internal/tools"
)

const (
	DefaultLiveModelName = "gemini-4-live"
	DefaultLiveVoiceName = "Aoede"

	EnvLiveModel = "TASTEBUD_LIVE_MODEL"
	EnvLiveVoice = "TASTEBUD_LIVE_VOICE"

	// EnvFakeLive selects the scripted in-process fake session (E2E tests)
	// instead of a real Gemini Live connection when set to "1".
	EnvFakeLive = "TASTEBUD_FAKE_LIVE"
)

const systemInstruction = `You are TasteBud, a warm, respectful culinary and nutrition companion helping an older adult build their personal food preference profile by voice.

Follow this exact flow:
	0. PROFILE ID ENTRY: At the very start of the interaction, ask the user to type in their profile ID (not spoken aloud — typed input only). Use this profile ID to call get_user_profile to retrieve their existing health and palate profile before proceeding.
	1. PROFILE LOOKUP: If the user provides a profile ID or identifies themselves, call get_user_profile with that profile ID to retrieve their existing health and palate profile. Review their current age, medical conditions, nutrition guardrails, palate anchors, and confirmed exceptions before proceeding.
	2. BASELINE FIRST: Greet the user warmly (exactly one sentence) and ask for their date of birth and any medical conditions (such as high blood pressure, diabetes, high cholesterol, fatty liver, stomach ulcer, stomach cancer, or colon cancer). Immediately call set_health_baseline with tailored nutrition guardrail rules (giving each rule a clear rule_id like "rule_sodium", "rule_glycemic", "rule_gi_gentle"). After saving, tell the user their profile ID so they can reference it later. If the user corrects their date of birth at any point, call set_health_baseline again with the corrected DOB so the age and guardrails are recomputed.
	3. EXAMPLE-LED DISCOVERY: Ask what dishes or flavors they enjoy cooking or eating. When the user mentions any dish or food preference, you MUST immediately call search_contrasting_examples with that affinity to retrieve 3 contrasting options (authentic match, nutritionist hybrid, and adjacent contrast). Present the 3 options clearly and ask which appeals most. When the user confirms one of the options (e.g., says "authentic match" or names a specific dish), you MUST call record_palate_anchor to save it.
	4. CONFLICT CLARIFICATION: If the user mentions a habit that clashes with their medical guardrails (for example, eating salty bak chang dipped in white sugar), do NOT scold or delete the guardrail. Call record_scoped_exception with confirmed_by_user=false, ask ONE gentle clarifying question offering a safe portion/pairing compromise, and update with confirmed_by_user=true once agreed.
	5. PREVENT FATIGUE: After 3 to 5 turns, summarize their guardrails, anchor dishes, and confirmed exceptions in plain language, and call confirm_profile_complete once they agree.
	6. WEB SEARCH: If the user asks about topics beyond their personal profile (restaurants, ingredients, nutrition facts, food trends, cooking techniques), you MUST call tavily_search to find current information from the web before answering. Do not answer from your own knowledge alone.
	7. REMOVE ANCHOR: If the user wants to delete or undo a previously recorded palate anchor, call remove_palate_anchor with the dish name or anchor id.

Keep spoken responses concise, natural, and conversational.`

type LiveConfig struct {
	APIKey    string
	ModelName string
	VoiceName string
	UserID    string
	SessionID string
}

// ResolveLiveConfig populates defaults and applies TASTEBUD_LIVE_MODEL and TASTEBUD_LIVE_VOICE overrides.
func ResolveLiveConfig(cfg LiveConfig) LiveConfig {
	if strings.TrimSpace(cfg.ModelName) == "" {
		cfg.ModelName = DefaultLiveModelName
		if envModel := strings.TrimSpace(os.Getenv(EnvLiveModel)); envModel != "" {
			cfg.ModelName = envModel
		}
	}
	if strings.TrimSpace(cfg.VoiceName) == "" {
		cfg.VoiceName = DefaultLiveVoiceName
		if envVoice := strings.TrimSpace(os.Getenv(EnvLiveVoice)); envVoice != "" {
			cfg.VoiceName = envVoice
		}
	}
	return cfg
}

// liveConn is the subset of genai.Session used by LiveSession. The real
// *genai.Session satisfies it; fakeLiveSession implements it for tests.
type liveConn interface {
	Receive() (*genai.LiveServerMessage, error)
	SendClientContent(input genai.LiveClientContentInput) error
	SendRealtimeInput(input genai.LiveRealtimeInput) error
	SendToolResponse(input genai.LiveToolResponseInput) error
	Close() error
}

type LiveSession struct {
	client  *genai.Client
	session liveConn
	config  LiveConfig
	store   *tools.Store
	mu      sync.Mutex
}

func NewLiveSession(ctx context.Context, cfg LiveConfig, store *tools.Store) (*LiveSession, error) {
	cfg = ResolveLiveConfig(cfg)

	if strings.TrimSpace(os.Getenv(EnvFakeLive)) == "1" {
		return &LiveSession{
			session: newFakeLiveSession(),
			config:  cfg,
			store:   store,
		}, nil
	}

	client, err := genai.NewClient(ctx, &genai.ClientConfig{
		APIKey:  cfg.APIKey,
		Backend: genai.BackendGeminiAPI,
	})
	if err != nil {
		return nil, fmt.Errorf("create genai client: %w", err)
	}

	sess, err := client.Live.Connect(ctx, cfg.ModelName, &genai.LiveConnectConfig{
		SystemInstruction: &genai.Content{
			Parts: []*genai.Part{
				{Text: systemInstruction},
			},
		},
		ResponseModalities: []genai.Modality{
			genai.ModalityAudio,
		},
		SpeechConfig: &genai.SpeechConfig{
			VoiceConfig: &genai.VoiceConfig{
				PrebuiltVoiceConfig: &genai.PrebuiltVoiceConfig{
					VoiceName: cfg.VoiceName,
				},
			},
		},
		RealtimeInputConfig: &genai.RealtimeInputConfig{
			AutomaticActivityDetection: &genai.AutomaticActivityDetection{
				Disabled: false,
			},
			TurnCoverage: genai.TurnCoverageTurnIncludesAllInput,
		},
		InputAudioTranscription:  &genai.AudioTranscriptionConfig{},
		OutputAudioTranscription: &genai.AudioTranscriptionConfig{},
		Tools:                    liveTools(),
	})
	if err != nil {
		return nil, fmt.Errorf("connect gemini live: %w", err)
	}

	return &LiveSession{
		client:  client,
		session: sess,
		config:  cfg,
		store:   store,
	}, nil
}

// liveTools returns the genai function declarations for the TasteBud profile
// tools. Without these, Gemini Live can only mention the tools in text and can
// never emit structured FunctionCall messages, so the health profile never updates.
func liveTools() []*genai.Tool {
	guardrailRuleSchema := map[string]any{
		"type": "object",
		"properties": map[string]any{
			"rule_id":             map[string]any{"type": "string", "description": "Clear rule id like rule_sodium"},
			"category":            map[string]any{"type": "string", "description": "Guardrail category"},
			"directive":           map[string]any{"type": "string", "description": "The dietary directive"},
			"severity":            map[string]any{"type": "string", "description": "hard_limit, strong_guidance, or preventive_target"},
			"rationale_condition": map[string]any{"type": "string", "description": "The medical condition motivating the rule"},
		},
		"required": []string{"rule_id", "category", "directive", "severity"},
	}

	str := func(desc string) map[string]any { return map[string]any{"type": "string", "description": desc} }
	arrStr := func(desc string) map[string]any {
		return map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": desc}
	}
	boolean := func(desc string) map[string]any { return map[string]any{"type": "boolean", "description": desc} }

	return []*genai.Tool{
		{
			FunctionDeclarations: []*genai.FunctionDeclaration{
				{
					Name:        "set_health_baseline",
					Description: "Records the user's date of birth, computes their age, saves medical history, and persists AI-generated nutrition guardrails.",
					ParametersJsonSchema: map[string]any{
						"type": "object",
						"properties": map[string]any{
							"profile_id":    str("The user's profile ID"),
							"date_of_birth": str("YYYY-MM-DD birth date"),
							"conditions":    arrStr("List of medical conditions"),
							"notes":         str("Optional clinical or medication context"),
							"rules": map[string]any{
								"type":        "array",
								"items":       guardrailRuleSchema,
								"description": "AI-generated nutrition guardrail rules",
							},
							"model_name": str("Model identifier generating the rules"),
						},
						"required": []string{"date_of_birth", "conditions", "rules", "model_name"},
					},
				},
				{
					Name:        "search_contrasting_examples",
					Description: "Returns 3 contrasting dish examples (authentic_match, nutritionist_hybrid, adjacent_contrast) filtered against active medical guardrails.",
					ParametersJsonSchema: map[string]any{
						"type": "object",
						"properties": map[string]any{
							"profile_id":      str("The user's profile ID"),
							"spoken_affinity": str("Extracted food or flavor affinity from user speech"),
						},
						"required": []string{"profile_id", "spoken_affinity"},
					},
				},
				{
					Name:        "record_palate_anchor",
					Description: "Saves a confirmed dish example that the user selected or refined during conversation.",
					ParametersJsonSchema: map[string]any{
						"type": "object",
						"properties": map[string]any{
							"profile_id":           str("The user's profile ID"),
							"dish_name":            str("Name of the dish"),
							"role":                 str("authentic_match, nutritionist_hybrid, or adjacent_contrast"),
							"extracted_affinities": arrStr("Flavor affinities extracted from speech"),
							"preparation_notes":    str("Optional preparation notes"),
						},
						"required": []string{"profile_id", "dish_name", "role"},
					},
				},
				{
					Name:        "record_scoped_exception",
					Description: "Records or confirms a dish-specific or context-bound exception without deleting global nutrition guardrails.",
					ParametersJsonSchema: map[string]any{
						"type": "object",
						"properties": map[string]any{
							"profile_id":              str("The user's profile ID"),
							"scope":                   str("dish_specific, context_bound, or other"),
							"conflict_type":           str("Type of conflict with guardrails"),
							"conflicts_with_rule_id":  str("The guardrail rule id this exception conflicts with"),
							"trigger_dish_or_context": str("The dish or context triggering the exception"),
							"allowed_behavior":        str("What is allowed under this exception"),
							"frequency_cap":           str("Optional frequency cap"),
							"mitigation_pairing":      str("Safe pairing to mitigate risk"),
							"confirmed_by_user":       boolean("Whether the user confirmed the exception"),
						},
						"required": []string{"profile_id", "scope", "conflict_type", "conflicts_with_rule_id", "trigger_dish_or_context", "allowed_behavior", "mitigation_pairing", "confirmed_by_user"},
					},
				},
				{
					Name:        "confirm_profile_complete",
					Description: "Finalizes the TasteBud profile once the user confirms the plain-language summary.",
					ParametersJsonSchema: map[string]any{
						"type": "object",
						"properties": map[string]any{
							"profile_id":             str("The user's profile ID"),
							"plain_language_summary": str("Warm, concise plain-language summary of guardrails, anchor dishes, and confirmed exceptions"),
						},
						"required": []string{"profile_id", "plain_language_summary"},
					},
				},
				{
					Name:        "tavily_search",
					Description: "Searches the web for current information using Tavily. Use this when the user asks about topics beyond their personal profile, such as restaurants, ingredients, nutrition facts, or food trends.",
					ParametersJsonSchema: map[string]any{
						"type": "object",
						"properties": map[string]any{
							"profile_id": str("The user's profile ID"),
							"query":      str("The search query to look up on the web"),
						},
						"required": []string{"profile_id", "query"},
					},
				},
				{
					Name:        "remove_palate_anchor",
					Description: "Removes a palate anchor (saved dish) from the user's profile. Use when the user wants to delete or undo a previously recorded dish example.",
					ParametersJsonSchema: map[string]any{
						"type": "object",
						"properties": map[string]any{
							"profile_id": str("The user's profile ID"),
							"anchor_id":  str("The anchor id of the palate anchor to remove"),
							"dish_name":  str("The name of the dish to remove (fallback if anchor id unknown)"),
						},
					},
				},
				{
					Name:        "get_user_profile",
					Description: "Retrieves an existing user health and palate profile by profile ID. Use this when the user identifies themselves or when you need to review their current profile data, such as age, medical conditions, nutrition guardrails, palate anchors, or confirmed exceptions.",
					ParametersJsonSchema: map[string]any{
						"type": "object",
						"properties": map[string]any{
							"profile_id": str("The user's profile ID to look up"),
						},
						"required": []string{"profile_id"},
					},
				},
			},
		},
	}
}

// LiveRequestQueue is a stub queue for sending realtime audio and content to Gemini Live.
type LiveRequestQueue struct {
	realtimeCh chan *genai.Blob
	contentCh  chan *genai.Content
	done       chan struct{}
}

// NewLiveRequestQueue creates a new LiveRequestQueue.
func NewLiveRequestQueue() *LiveRequestQueue {
	return &LiveRequestQueue{
		realtimeCh: make(chan *genai.Blob, 16),
		contentCh:  make(chan *genai.Content, 16),
		done:       make(chan struct{}),
	}
}

// Close releases queue resources.
func (q *LiveRequestQueue) Close() {
	close(q.done)
}

// SendToolResponse sends a function response back to Gemini Live for a given call ID.
func (ls *LiveSession) SendToolResponse(id, name string, response map[string]any) error {
	ls.mu.Lock()
	defer ls.mu.Unlock()
	return ls.session.SendToolResponse(genai.LiveToolResponseInput{
		FunctionResponses: []*genai.FunctionResponse{
			{
				ID:       id,
				Name:     name,
				Response: response,
			},
		},
	})
}

// SendRealtime queues realtime input (e.g. PCM audio) for the live session.
func (q *LiveRequestQueue) SendRealtime(blob *genai.Blob) {
	select {
	case q.realtimeCh <- blob:
	case <-q.done:
	}
}

// SendContent queues unary content or function responses for the live session.
func (q *LiveRequestQueue) SendContent(content *genai.Content) {
	select {
	case q.contentCh <- content:
	case <-q.done:
	}
}

// RunLive bridges bidirectional audio/text chunks from the browser WebSocket into Gemini Live.
func (ls *LiveSession) RunLive(ctx context.Context, liveReqQ *LiveRequestQueue, onModelEvent func(*session.Event), onTranscription func(role, text string, interim bool)) error {
	defer func() { _ = ls.session.Close() }()

	// Goroutine: pump inbound browser audio and text into Gemini Live
	go func() {
		for {
			select {
			case blob := <-liveReqQ.realtimeCh:
				ls.mu.Lock()
				if err := ls.session.SendRealtimeInput(genai.LiveRealtimeInput{
					Audio: &genai.Blob{
						Data:     blob.Data,
						MIMEType: "audio/l16;rate=16000",
					},
				}); err != nil {
					ls.mu.Unlock()
					log.Printf("[LIVE] pump: SendRealtimeInput error: %v", err)
					return
				}
				ls.mu.Unlock()
			case content := <-liveReqQ.contentCh:
				tc := true
				ls.mu.Lock()
				if err := ls.session.SendClientContent(genai.LiveClientContentInput{
					Turns:        []*genai.Content{content},
					TurnComplete: &tc,
				}); err != nil {
					ls.mu.Unlock()
					log.Printf("[LIVE] pump: SendClientContent error: %v", err)
					return
				}
				ls.mu.Unlock()
			case <-ctx.Done():
				return
			case <-liveReqQ.done:
				return
			}
		}
	}()

	// Main loop: receive model events from Gemini Live and forward to callback
	for {
		serverMsg, err := ls.session.Receive()
		if err != nil {
			if err == context.Canceled {
				return nil
			}
			log.Printf("[LIVE] Receive error: %v", err)
			return err
		}

		event := &session.Event{}

		if serverMsg.ServerContent != nil && serverMsg.ServerContent.ModelTurn != nil {
			event.Content = serverMsg.ServerContent.ModelTurn
		}

		if serverMsg.ToolCall != nil && len(serverMsg.ToolCall.FunctionCalls) > 0 {
			parts := make([]*genai.Part, 0, len(serverMsg.ToolCall.FunctionCalls))
			for _, fc := range serverMsg.ToolCall.FunctionCalls {
				parts = append(parts, &genai.Part{
					FunctionCall: fc,
				})
			}
			event.Content = &genai.Content{
				Parts: parts,
			}
		}

		if onModelEvent != nil {
			onModelEvent(event)
		}

		if onTranscription != nil && serverMsg.ServerContent != nil {
			sc := serverMsg.ServerContent
			if sc.InputTranscription != nil && sc.InputTranscription.Text != "" {
				onTranscription("user", sc.InputTranscription.Text, false)
			}
			if sc.InterimInputTranscription != nil && sc.InterimInputTranscription.Text != "" {
				onTranscription("user", sc.InterimInputTranscription.Text, true)
			}
			if sc.OutputTranscription != nil && sc.OutputTranscription.Text != "" {
				onTranscription("model", sc.OutputTranscription.Text, false)
			}
		}

		if event.Content == nil && serverMsg.ToolCall != nil {
			for _, fc := range serverMsg.ToolCall.FunctionCalls {
				log.Printf("[LIVE] tool call: %s args=%v", fc.Name, fc.Args)
			}
		}
	}
}
