package agent

import (
	"context"
	"fmt"
	"log"

	"google.golang.org/adk/v2/session"
	"google.golang.org/genai"

	"public/internal/tools"
)

// LiveSession bridges browser PCM audio with ADK v2 Gemini Live.
type LiveSession struct {
	ctx    context.Context
	apiKey string
	userID string
	sessID string
	store  *tools.Store
}

// NewLiveSession creates a Gemini Live session bound to the given profile store.
func NewLiveSession(ctx context.Context, apiKey, userID, sessID string, store *tools.Store) (*LiveSession, error) {
	if apiKey == "" {
		return nil, fmt.Errorf("api key is required")
	}
	return &LiveSession{
		ctx:    ctx,
		apiKey: apiKey,
		userID: userID,
		sessID: sessID,
		store:  store,
	}, nil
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

// RunLive connects to Gemini Live, forwards realtime audio from the request queue,
// and invokes the handler for each incoming session event.
func (s *LiveSession) RunLive(ctx context.Context, reqQ *LiveRequestQueue, handler func(ev *session.Event)) error {
	log.Printf("LiveSession.RunLive: user=%s session=%s (stub; wire up genai client)", s.userID, s.sessID)
	<-ctx.Done()
	return ctx.Err()
}
