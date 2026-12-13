package tools

import (
	"fmt"

	"public/internal/profile"
)

// --- Shared Session Helpers ---

func ensureSessionMeta(p *profile.Profile) {
	if p.SessionMeta == nil {
		p.SessionMeta = &profile.SessionMeta{MaxTurnsLimit: 5}
	}
}

func nextTurnID(p *profile.Profile) string {
	p.SessionMeta.TurnsCompleted++
	return fmt.Sprintf("turn_%02d", p.SessionMeta.TurnsCompleted)
}

func setSessionStatus(p *profile.Profile, confirmed bool) {
	p.SessionMeta.Status = profile.StatusAwaitingClarification
	if confirmed {
		p.SessionMeta.Status = profile.StatusInProgress
	}
}
