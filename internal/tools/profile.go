package tools

import (
	"google.golang.org/adk/v2/agent"
	"google.golang.org/adk/v2/tool"
	"google.golang.org/adk/v2/tool/functiontool"

	"public/internal/profile"
)

// --- Tool 7: GetUserProfile ---

type GetProfileArgs struct {
	ProfileID string `json:"profile_id" jsonschema:"The user's profile ID to look up"`
}

type GetProfileResult struct {
	Found          bool                       `json:"found"`
	ProfileID      string                     `json:"profile_id,omitempty"`
	DateOfBirth    string                     `json:"date_of_birth,omitempty"`
	ComputedAge    int                        `json:"computed_age,omitempty"`
	Conditions     []profile.MedicalCondition `json:"conditions,omitempty"`
	Notes          string                     `json:"notes,omitempty"`
	Rules          []profile.GuardrailRule    `json:"rules,omitempty"`
	PalateAnchors  []profile.PalateAnchor     `json:"palate_anchors,omitempty"`
	Exceptions     []profile.ScopedException  `json:"exceptions,omitempty"`
	Status         string                     `json:"status,omitempty"`
	TurnsCompleted int                        `json:"turns_completed,omitempty"`
}

func (s *Store) HandleGetProfile(args GetProfileArgs) (GetProfileResult, error) {
	result := GetProfileResult{Found: false}

	profileID := args.ProfileID
	if profileID == "" {
		// Default to first existing profile when no ID specified (matches Snapshot/commit)
		s.mu.RLock()
		for id := range s.profiles {
			profileID = id
			break
		}
		s.mu.RUnlock()
		if profileID == "" {
			return result, nil
		}
	}

	if !s.HasProfile(profileID) {
		return result, nil
	}

	p := s.Snapshot(profileID)
	result.Found = true
	result.ProfileID = p.ProfileID
	if p.Demographics != nil {
		result.DateOfBirth = p.Demographics.DateOfBirth
		result.ComputedAge = p.Demographics.ComputedAgeYears
	}
	if p.MedicalHistory != nil {
		result.Conditions = p.MedicalHistory.Conditions
		result.Notes = p.MedicalHistory.Notes
	}
	if p.AINutritionGuardrails != nil {
		result.Rules = p.AINutritionGuardrails.Rules
	}
	result.PalateAnchors = p.PalateAnchors
	result.Exceptions = p.ScopedExceptions
	if p.SessionMeta != nil {
		result.Status = string(p.SessionMeta.Status)
		result.TurnsCompleted = p.SessionMeta.TurnsCompleted
	}
	return result, nil
}

func (s *Store) GetProfileTool() (tool.Tool, error) {
	return functiontool.New(functiontool.Config{
		Name:        "get_user_profile",
		Description: "Retrieves an existing user health and palate profile by profile ID. Use this when the user identifies themselves or when you need to review their current profile data, such as age, medical conditions, nutrition guardrails, palate anchors, or confirmed exceptions.",
	}, func(ctx agent.Context, args GetProfileArgs) (GetProfileResult, error) {
		return s.HandleGetProfile(args)
	})
}
