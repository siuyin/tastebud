package main

import (
	"bytes"
	"context"
	"encoding/json"
	"html/template"
	"io/fs"
	"log"
	"net/http"
	"sync"

	"github.com/gorilla/websocket"
	"github.com/starfederation/datastar-go/datastar"
	"github.com/siuyin/dflt"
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
	_ = apiKey

	bcast := newBroadcaster()
	store := tools.NewStore("tb_user_01", bcast.publish)

	webSub, err := fs.Sub(content.Web, "web")
	if err != nil {
		log.Fatal(err)
	}

	mux := http.NewServeMux()
	mux.Handle("/", http.FileServer(http.FS(webSub)))

	// Datastar SSE endpoint pushing live HTML fragments whenever ADK tools mutate profile state
	mux.HandleFunc("/events", func(w http.ResponseWriter, r *http.Request) {
		sse := datastar.NewSSE(w, r)
		ch, unsub := bcast.subscribe()
		defer unsub()

		render := func(p profile.Profile) {
			raw, _ := json.MarshalIndent(p, "", "  ")
			var buf bytes.Buffer
			_ = profileFragmentTmpl.Execute(&buf, struct {
				profile.Profile
				RawJSON string
			}{Profile: p, RawJSON: string(raw)})
			_ = sse.PatchElements(buf.String())
		}

		render(store.Snapshot())
		for {
			select {
			case <-r.Context().Done():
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

		liveSess, err := tbAgent.NewLiveSession(ctx, apiKey, "user_01", "sess_01", store)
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
						_ = conn.WriteMessage(websocket.BinaryMessage, part.InlineData.Data)
					}
				}
			})
			if err != nil {
				log.Printf("RunLive ended: %v", err)
				cancel()
			}
		}()

		// Pump inbound browser PCM16 audio or text fallback into ADK LiveRequestQueue
		for {
			msgType, payload, err := conn.ReadMessage()
			if err != nil {
				break
			}
			switch msgType {
			case websocket.BinaryMessage:
				reqQ.SendRealtime(&genai.Blob{
					Data:     payload,
					MIMEType: "audio/pcm;rate=16000",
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
	log.Printf("TasteBud listening on http://localhost%s", addr)
	log.Fatal(http.ListenAndServe(addr, mux))
}
