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
	log.Printf("[SSE] publish: %d subscribers", len(b.clients))
	for ch := range b.clients {
		select {
		case ch <- p:
			log.Printf("[SSE] publish: sent to client")
		default:
			log.Printf("[SSE] publish: channel full, dropping")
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
	store := tools.NewStore("tb_user_01", bcast.publish)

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
		log.Printf("[SSE] client connected: %s", r.RemoteAddr)
		sse := datastar.NewSSE(w, r)
		ch, unsub := bcast.subscribe()
		defer unsub()
		log.Printf("[SSE] client subscribed")

		render := func(p profile.Profile) {
			raw, _ := json.MarshalIndent(p, "", "  ")
			log.Printf("[SSE] render: profile updated (age=%d, conditions=%d, rules=%d, anchors=%d, exceptions=%d)",
				len(p.Demographics.DateOfBirth), len(p.MedicalHistory.Conditions),
				len(p.AINutritionGuardrails.Rules), len(p.PalateAnchors), len(p.ScopedExceptions))
			var buf bytes.Buffer
			_ = profileFragmentTmpl.Execute(&buf, struct {
				profile.Profile
				RawJSON string
			}{Profile: p, RawJSON: string(raw)})
			log.Printf("[SSE] render: %d bytes of HTML", buf.Len())
			_ = sse.PatchElements(buf.String())
			log.Printf("[SSE] render: sent to client")
		}

		render(store.Snapshot())
		for {
			select {
			case <-r.Context().Done():
				log.Printf("[SSE] client disconnected: %s", r.RemoteAddr)
				return
			case p := <-ch:
				render(p)
			}
		}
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
		log.Printf("[WS] LiveSession created (model=%s voice=%s)", baseLiveCfg.ModelName, baseLiveCfg.VoiceName)

		reqQ := tbAgent.NewLiveRequestQueue()
		defer reqQ.Close()

		// Pump outbound Gemini Live audio chunks to browser WebSocket
		go func() {
			err := liveSess.RunLive(ctx, reqQ, func(ev *session.Event) {
				if ev.Content == nil {
					log.Printf("[WS] RunLive callback: event has nil Content, skipping")
					return
				}
				log.Printf("[WS] RunLive callback: event with %d part(s)", len(ev.Content.Parts))
				for i, part := range ev.Content.Parts {
					if part.InlineData != nil && len(part.InlineData.Data) > 0 {
						log.Printf("[WS] RunLive callback: sending %d bytes audio to browser", len(part.InlineData.Data))
						if err := conn.WriteMessage(websocket.BinaryMessage, part.InlineData.Data); err != nil {
							log.Printf("[WS] RunLive callback: WriteMessage error: %v", err)
							return
						}
					} else if part.Text != "" {
						log.Printf("[WS] RunLive callback: part %d text=%q", i, part.Text)
					} else if part.FunctionCall != nil {
						fc := part.FunctionCall
						log.Printf("[WS] RunLive callback: part %d functionCall=%s args=%v", i, fc.Name, fc.Args)

						// Execute the tool function to mutate the profile
						argsJSON, _ := json.Marshal(fc.Args)
						switch fc.Name {
						case "set_health_baseline":
							var args tools.SetBaselineArgs
							if json.Unmarshal(argsJSON, &args) == nil {
								log.Printf("[WS] dispatching set_health_baseline: dob=%s conditions=%v rules=%d model=%s",
									args.DateOfBirth, args.Conditions, len(args.Rules), args.ModelName)
								if _, err := store.HandleSetHealthBaseline(args); err != nil {
									log.Printf("[WS] handleSetHealthBaseline error: %v", err)
								}
							}
						case "search_contrasting_examples":
							var args tools.SearchExamplesArgs
							if json.Unmarshal(argsJSON, &args) == nil {
								log.Printf("[WS] dispatching search_contrasting_examples: affinity=%q", args.SpokenAffinity)
								if _, err := store.HandleSearchExamples(args); err != nil {
									log.Printf("[WS] handleSearchExamples error: %v", err)
								}
							}
						case "record_palate_anchor":
							var args tools.RecordAnchorArgs
							if json.Unmarshal(argsJSON, &args) == nil {
								log.Printf("[WS] dispatching record_palate_anchor: dish=%s role=%s affinities=%v",
									args.DishName, args.Role, args.ExtractedAffinities)
								if _, err := store.HandleRecordPalateAnchor(args); err != nil {
									log.Printf("[WS] handleRecordPalateAnchor error: %v", err)
								}
							}
						case "record_scoped_exception":
							var args tools.RecordExceptionArgs
							if json.Unmarshal(argsJSON, &args) == nil {
								log.Printf("[WS] dispatching record_scoped_exception: trigger=%s rule=%s confirmed=%v",
									args.TriggerDishOrContext, args.ConflictsWithRuleID, args.ConfirmedByUser)
								if _, err := store.HandleRecordScopedException(args); err != nil {
									log.Printf("[WS] handleRecordScopedException error: %v", err)
								}
							}
						case "confirm_profile_complete":
							var args tools.ConfirmCompleteArgs
							if json.Unmarshal(argsJSON, &args) == nil {
								log.Printf("[WS] dispatching confirm_profile_complete: summary=%q", args.PlainLanguageSummary)
								if _, err := store.HandleConfirmProfileComplete(args); err != nil {
									log.Printf("[WS] handleConfirmProfileComplete error: %v", err)
								}
							}
						default:
							log.Printf("[WS] RunLive callback: unknown function call: %s", fc.Name)
						}
					}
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
				log.Printf("[WS] BinaryMessage received: %d bytes", len(payload))
				reqQ.SendRealtime(&genai.Blob{
					Data:     payload,
					MIMEType: "audio/l16;rate=16000",
				})
			case websocket.TextMessage:
				var msg struct {
					Text string `json:"text"`
				}
				if json.Unmarshal(payload, &msg) == nil && msg.Text != "" {
					log.Printf("[WS] TextMessage received: %q", msg.Text)
					reqQ.SendContent(genai.NewContentFromText(msg.Text, genai.RoleUser))
				}
			}
		}
	})

	port := dflt.EnvString("PORT", "8080")
	addr := ":" + port
	log.Printf("TasteBud listening on http://localhost%s (model=%s, voice=%s)", addr, baseLiveCfg.ModelName, baseLiveCfg.VoiceName)
	log.Fatal(http.ListenAndServe(addr, mux))
}
