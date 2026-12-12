package tools

import (
	"google.golang.org/adk/v2/agent"
	"google.golang.org/adk/v2/tool"
	"google.golang.org/adk/v2/tool/functiontool"

	"public/internal/profile"
)

// --- Tool 5: ConfirmProfileComplete ---

type ConfirmCompleteArgs struct {
	ProfileID            string `json:"profile_id" jsonschema:"The user's profile ID"`
	PlainLanguageSummary string `json:"plain_language_summary" jsonschema:"Warm, concise plain-language summary of guardrails, anchor dishes, and confirmed exceptions"`
}

func (s *Store) HandleConfirmProfileComplete(args ConfirmCompleteArgs) (profile.Profile, error) {
	err := s.commit(args.ProfileID, func(p *profile.Profile) error {
		if p.SessionMeta == nil {
			p.SessionMeta = &profile.SessionMeta{MaxTurnsLimit: 5}
		}
		p.SessionMeta.Status = profile.StatusConfirmedComplete
		p.SessionMeta.PlainLanguageSummary = args.PlainLanguageSummary
		return nil
	})
	if err != nil {
		return profile.Profile{}, err
	}
	return s.Snapshot(args.ProfileID), nil
}

func (s *Store) ConfirmProfileCompleteTool() (tool.Tool, error) {
	return functiontool.New(functiontool.Config{
		Name:        "confirm_profile_complete",
		Description: "Finalizes the TasteBud profile after 3 to 5 turns once the user confirms the plain-language summary.",
	}, func(ctx agent.Context, args ConfirmCompleteArgs) (profile.Profile, error) {
		return s.HandleConfirmProfileComplete(args)
	})
}
