package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"html/template"
	"log"
	"mime"
	"net/http"
	"os"
	"path"
	"strings"
	"sync"
	"time"

	"github.com/gorilla/websocket"
	"github.com/siuyin/dflt"
	"github.com/starfederation/datastar-go/datastar"
	"google.golang.org/adk/v2/session"
	"google.golang.org/genai"

	"public/content"
	tbAgent "public/internal/agent"
	"public/internal/profile"
	"public/internal/tools"
)

var upgrader = websocket.Upgrader{
	CheckOrigin: func(r *http.Request) bool { return true },
}

type sseBroadcaster struct {
	mu      sync.Mutex
	clients map[chan profile.Profile]struct{}
}

func newBroadcaster() *sseBroadcaster {
	return &sseBroadcaster{clients: make(map[chan profile.Profile]struct{})}
}

func (b *sseBroadcaster) publish(p profile.Profile) {
	b.mu.Lock()
	defer b.mu.Unlock()
	for ch := range b.clients {
		select {
		case ch <- p:
		default:
		}
	}
}

func (b *sseBroadcaster) subscribe() (chan profile.Profile, func()) {
	ch := make(chan profile.Profile, 8)
	b.mu.Lock()
	b.clients[ch] = struct{}{}
	b.mu.Unlock()
	return ch, func() {
		b.mu.Lock()
		delete(b.clients, ch)
		b.mu.Unlock()
	}
}

var profileFragmentTmpl = template.Must(template.New("frag").Parse(`
<main class="grid" id="profile-view">
  <article class="card" id="health-card">
    <h2>Health Baseline &amp; AI Guardrails</h2>
    {{if .Demographics}}
      <p><strong>Age:</strong> {{.Demographics.ComputedAgeYears}} (DOB: {{.Demographics.DateOfBirth}})</p>
    {{end}}
    {{if .MedicalHistory}}
      <p>{{range .MedicalHistory.Conditions}}<span class="badge">{{.}}</span>{{end}}</p>
    {{end}}
    {{if .AINutritionGuardrails}}
      <ul>
        {{range .AINutritionGuardrails.Rules}}
          <li><strong>[{{.RuleID}}]</strong> {{.Directive}} <em>({{.Severity}})</em></li>
        {{end}}
      </ul>
    {{else}}
      <p style="color: var(--text-2);">Share your date of birth and medical history by voice to generate guardrails.</p>
    {{end}}
  </article>

  <article class="card" id="anchors-card">
    <h2>Confirmed Palate Anchors ({{len .PalateAnchors}})</h2>
    {{if .PalateAnchors}}
      <ul>
        {{range .PalateAnchors}}
          <li><strong>{{.DishName}}</strong> ({{.Role}}) — {{.SourceTurn}}</li>
        {{end}}
      </ul>
    {{else}}
      <p style="color: var(--text-2);">Dishes selected during example-led turns will appear here.</p>
    {{end}}
  </article>

  <article class="card" id="exceptions-card">
    <h2>Scoped Exceptions ({{len .ScopedExceptions}})</h2>
    {{if .ScopedExceptions}}
      <ul>
        {{range .ScopedExceptions}}
          <li><strong>{{.TriggerDishOrContext}}:</strong> {{.AllowedBehavior}} (Pair: {{.MitigationPairing}}) [Confirmed: {{.ConfirmedByUser}}]</li>
        {{end}}
      </ul>
    {{else}}
      <p style="color: var(--text-2);">Personal habits preserved with safe pairing rules will appear here.</p>
    {{end}}
  </article>

  <article class="card">
    <h2>Live Profile JSON (v1 Schema)</h2>
    <pre id="raw-json">{{.RawJSON}}</pre>
  </article>
</main>`))

func main() {
	apiKey := dflt.EnvString("GEMINI_API_KEY", "your-key")
	baseLiveCfg := tbAgent.ResolveLiveConfig(tbAgent.LiveConfig{
		APIKey:    apiKey,
		UserID:    "user_01",
		SessionID: "sess_01",
	})

	bcast := newBroadcaster()
	dbPath := os.Getenv("TASTEBUD_DB_PATH")
	if dbPath == "" {
		dbPath = "store.db"
	}
	store, err := tools.NewStore(dbPath, "taste-bud-profile", bcast.publish)
	if err != nil {
		log.Fatalf("init store: %v", err)
	}
	defer store.Close()

	mux := http.NewServeMux()
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		reqPath := r.URL.Path
		if reqPath == "/" || reqPath == "" {
			reqPath = "web/index.html"
		} else {
			reqPath = strings.TrimPrefix(reqPath, "/")
			if !strings.HasPrefix(reqPath, "web/") {
				reqPath = "web/" + reqPath
			}
			// Serve index.html for directory-style paths
			if strings.HasSuffix(reqPath, "/") {
				reqPath += "index.html"
			}
		}
		// Suppress noisy devtools/probe probes
		if strings.HasPrefix(reqPath, "web/.well-known/") || strings.HasSuffix(reqPath, "favicon.ico") {
			http.NotFound(w, r)
			return
		}
		data, err := content.Web.ReadFile(reqPath)
		if err != nil {
			log.Printf("ReadFile %q failed: %v", reqPath, err)
			http.NotFound(w, r)
			return
		}
		ext := path.Ext(reqPath)
		if ct := mime.TypeByExtension(ext); ct != "" {
			w.Header().Set("Content-Type", ct)
		} else {
			w.Header().Set("Content-Type", http.DetectContentType(data))
		}
		w.Header().Set("Cache-Control", "no-cache")
		http.ServeContent(w, r, reqPath, time.Time{}, bytes.NewReader(data))
	})

	// Datastar SSE endpoint pushing live HTML fragments whenever ADK tools mutate profile state
	mux.HandleFunc("/events", func(w http.ResponseWriter, r *http.Request) {
		// Disable QUIC/HTTP3 for SSE (Chrome ERR_QUIC_PROTOCOL_ERROR) and prevent proxy buffering
		w.Header().Set("Alt-Svc", "clear")
		w.Header().Set("Cache-Control", "no-cache, no-transform")
		w.Header().Set("Connection", "keep-alive")
		w.Header().Set("X-Accel-Buffering", "no")
		w.Header().Set("Content-Type", "text/event-stream")
		sse := datastar.NewSSE(w, r)
		ch, unsub := bcast.subscribe()
		defer unsub()

		render := func(p profile.Profile) {
			raw, _ := json.MarshalIndent(p, "", "  ")
			condLen, ruleLen := 0, 0
			age := 0
			if p.Demographics != nil {
				age = p.Demographics.ComputedAgeYears
			}
			if p.MedicalHistory != nil {
				condLen = len(p.MedicalHistory.Conditions)
			}
			if p.AINutritionGuardrails != nil {
				ruleLen = len(p.AINutritionGuardrails.Rules)
			}
			log.Printf("[SSE] render: profile updated (age=%d, conditions=%d, rules=%d, anchors=%d, exceptions=%d)",
				age, condLen, ruleLen, len(p.PalateAnchors), len(p.ScopedExceptions))
			var buf bytes.Buffer
			_ = profileFragmentTmpl.Execute(&buf, struct {
				profile.Profile
				RawJSON string
			}{Profile: p, RawJSON: string(raw)})
			_ = sse.PatchElements(buf.String())
		}

		// Push current profile snapshot immediately so new SSE connections
		// display existing profile data (e.g. after a page refresh or server restart).
		render(store.Snapshot("taste-bud-profile"))

		for {
			select {
			case <-r.Context().Done():
				return
			case p := <-ch:
				render(p)
			}
		}
	})

	// POST /profile/reset — clears the default profile store and publishes the empty state
	// via SSE so all connected clients reset their UI (e.g. when a voice session starts).
	mux.HandleFunc("POST /profile/reset", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		if err := store.Reset(); err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		// Reset() already publishes via onState -> bcast.publish, but re-publish
		// explicitly to guarantee all SSE subscribers receive the empty snapshot.
		bcast.publish(store.Snapshot("taste-bud-profile"))
		w.WriteHeader(http.StatusOK)
	})

	// Bidirectional WebSocket bridging browser PCM audio <-> ADK v2 Gemini Live
	mux.HandleFunc("/ws/live", func(w http.ResponseWriter, r *http.Request) {
		conn, err := upgrader.Upgrade(w, r, nil)
		if err != nil {
			log.Printf("websocket upgrade: %v", err)
			return
		}
		defer conn.Close()

		ctx, cancel := context.WithCancel(r.Context())
		defer cancel()

		liveSess, err := tbAgent.NewLiveSession(ctx, baseLiveCfg, store)
		if err != nil {
			log.Printf("init live session: %v", err)
			return
		}

		reqQ := tbAgent.NewLiveRequestQueue()
		defer reqQ.Close()

		// Pump outbound Gemini Live audio chunks to browser WebSocket
		go func() {
			err := liveSess.RunLive(ctx, reqQ, func(ev *session.Event) {
				if ev.Content == nil {
					return
				}
				for _, part := range ev.Content.Parts {
					if part.InlineData != nil && len(part.InlineData.Data) > 0 {
						if err := conn.WriteMessage(websocket.BinaryMessage, part.InlineData.Data); err != nil {
							log.Printf("[WS] RunLive callback: WriteMessage error: %v", err)
							return
						}
					} else if part.Text != "" {
					} else if part.FunctionCall != nil {
						fc := part.FunctionCall

						// Execute the tool function to mutate the profile
						argsJSON, _ := json.Marshal(fc.Args)
						var resp map[string]any
						switch fc.Name {
						case "set_health_baseline":
							var args tools.SetBaselineArgs
							if json.Unmarshal(argsJSON, &args) != nil {
								log.Printf("[WS] set_health_baseline: unmarshal error: %s", string(argsJSON))
								resp = map[string]any{"error": "invalid arguments", "date_of_birth": ""}
							} else {
								log.Printf("[WS] dispatching set_health_baseline: dob=%s conditions=%v rules=%d model=%s",
									args.DateOfBirth, args.Conditions, len(args.Rules), args.ModelName)
								result, err := store.HandleSetHealthBaseline(args)
								if err != nil {
									log.Printf("[WS] handleSetHealthBaseline error: %v", err)
									resp = map[string]any{"error": err.Error(), "date_of_birth": args.DateOfBirth}
								} else {
									resp = map[string]any{"profile_id": result.ProfileID, "computed_age_years": result.ComputedAge, "rule_count": result.RuleCount, "status": result.Status, "date_of_birth": args.DateOfBirth}
								}
							}
						case "search_contrasting_examples":
							var args tools.SearchExamplesArgs
							if json.Unmarshal(argsJSON, &args) == nil {
								result, err := store.HandleSearchExamples(args)
								if err != nil {
									log.Printf("[WS] handleSearchExamples error: %v", err)
								} else {
									cands := make([]map[string]any, 0, len(result.Candidates))
									for _, c := range result.Candidates {
										cands = append(cands, map[string]any{"role": string(c.Role), "dish_name": c.DishName, "description": c.Description})
									}
									resp = map[string]any{"candidates": cands}
								}
							}
						case "record_palate_anchor":
							var args tools.RecordAnchorArgs
							if json.Unmarshal(argsJSON, &args) == nil {
								result, err := store.HandleRecordPalateAnchor(args)
								if err != nil {
									log.Printf("[WS] handleRecordPalateAnchor error: %v", err)
								} else {
									resp = result
								}
							}
						case "record_scoped_exception":
							var args tools.RecordExceptionArgs
							if json.Unmarshal(argsJSON, &args) == nil {
								result, err := store.HandleRecordScopedException(args)
								if err != nil {
									log.Printf("[WS] handleRecordScopedException error: %v", err)
								} else {
									resp = result
								}
							}
						case "confirm_profile_complete":
							var args tools.ConfirmCompleteArgs
							if json.Unmarshal(argsJSON, &args) == nil {
								result, err := store.HandleConfirmProfileComplete(args)
								if err != nil {
									log.Printf("[WS] handleConfirmProfileComplete error: %v", err)
								} else {
									raw, _ := json.Marshal(result)
									resp = map[string]any{"plain_language_summary": result.SessionMeta.PlainLanguageSummary, "raw": string(raw)}
								}
							}
						case "tavily_search":
							var args tools.TavilySearchArgs
							if json.Unmarshal(argsJSON, &args) == nil {
								result, err := store.HandleTavilySearch(args)
								if err != nil {
									log.Printf("[WS] handleTavilySearch error: %v", err)
									resp = map[string]any{"error": err.Error()}
								} else {
									results := make([]map[string]any, 0, len(result.Results))
									for _, r := range result.Results {
										results = append(results, map[string]any{"title": r.Title, "url": r.URL, "content": r.Content, "score": r.Score})
									}
									resp = map[string]any{"answer": result.Answer, "results": results}
								}
							}
						case "remove_palate_anchor":
							var args tools.RemoveAnchorArgs
							if json.Unmarshal(argsJSON, &args) == nil {
								result, err := store.HandleRemovePalateAnchor(args)
								if err != nil {
									log.Printf("[WS] handleRemovePalateAnchor error: %v", err)
									resp = map[string]any{"error": err.Error()}
								} else {
									resp = map[string]any{"removed": result.Removed, "anchor_id": result.AnchorID, "dish_name": result.DishName, "remaining_anchors": result.Remaining}
								}
							}
						case "get_user_profile":
							var args tools.GetProfileArgs
							if json.Unmarshal(argsJSON, &args) == nil {
								result, err := store.HandleGetProfile(args)
								if err != nil {
									log.Printf("[WS] handleGetProfile error: %v", err)
									resp = map[string]any{"error": err.Error()}
								} else {
									resp = map[string]any{
										"found":           result.Found,
										"profile_id":      result.ProfileID,
										"date_of_birth":   result.DateOfBirth,
										"computed_age":    result.ComputedAge,
										"conditions":      result.Conditions,
										"notes":           result.Notes,
										"rules":           result.Rules,
										"palate_anchors":  result.PalateAnchors,
										"exceptions":      result.Exceptions,
										"status":          result.Status,
										"turns_completed": result.TurnsCompleted,
									}
									// Push retrieved profile to SSE so the UI card updates on profile lookup
									if result.Found {
										bcast.publish(store.Snapshot(args.ProfileID))
									}
								}
							}
						}
						if resp != nil {
							if err := liveSess.SendToolResponse(fc.ID, fc.Name, resp); err != nil {
								log.Printf("[WS] SendToolResponse error for %s: %v", fc.Name, err)
							}
						}
					}
				}
			}, func(role, text string, interim bool) {
				msg := map[string]any{
					"type": func() string {
						if role == "user" {
							return "input_transcription"
						}
						return "output_transcription"
					}(),
					"text":    text,
					"interim": interim,
				}
				data, _ := json.Marshal(msg)
				if err := conn.WriteMessage(websocket.TextMessage, data); err != nil {
					log.Printf("[WS] transcription WriteMessage error: %v", err)
				}
			})
			if err != nil {
				if !errors.Is(err, context.Canceled) {
					log.Printf("RunLive ended: %v", err)
				}
				cancel()
			}
		}()

		// Pump inbound browser PCM16 audio or text fallback into ADK LiveRequestQueue
		for {
			msgType, payload, err := conn.ReadMessage()
			if err != nil {
				log.Printf("[WS] ReadMessage error: %v", err)
				break
			}
			switch msgType {
			case websocket.BinaryMessage:
				reqQ.SendRealtime(&genai.Blob{
					Data:     payload,
					MIMEType: "audio/l16;rate=16000",
				})
			case websocket.TextMessage:
				var msg struct {
					Text string `json:"text"`
				}
				if json.Unmarshal(payload, &msg) == nil && msg.Text != "" {
					reqQ.SendContent(genai.NewContentFromText(msg.Text, genai.RoleUser))
				}
			}
		}
	})

	port := dflt.EnvString("PORT", "8080")
	addr := ":" + port
	log.Printf("TasteBud listening on http://0.0.0.0%s (model=%s, voice=%s)", addr, baseLiveCfg.ModelName, baseLiveCfg.VoiceName)
	log.Fatal(http.ListenAndServe(addr, mux))
}
