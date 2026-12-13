package tools

import (
	"fmt"

	"google.golang.org/adk/v2/agent"
	"google.golang.org/adk/v2/tool"
	"google.golang.org/adk/v2/tool/functiontool"

	"public/internal/profile"
)

// --- Tool 3: RecordPalateAnchor ---

type RecordAnchorArgs struct {
	ProfileID           string                  `json:"profile_id" jsonschema:"The user's profile ID"`
	DishName            string                  `json:"dish_name"`
	Role                profile.DishExampleRole `json:"role"`
	ExtractedAffinities []string                `json:"extracted_affinities"`
	PreparationNotes    string                  `json:"preparation_notes,omitempty"`
}

func (s *Store) HandleRecordPalateAnchor(args RecordAnchorArgs) (map[string]any, error) {
	var turnID string
	err := s.commit(args.ProfileID, func(p *profile.Profile) error {
		ensureSessionMeta(p)
		turnID = nextTurnID(p)
		reconcileAnchorCounter(p)
		anchorID := nextAnchorID(p)
		p.PalateAnchors = append(p.PalateAnchors, newPalateAnchor(args, anchorID, turnID))
		return nil
	})
	if err != nil {
		return nil, err
	}
	return map[string]any{"recorded": true, "source_turn": turnID}, nil
}

func ensureSessionMeta(p *profile.Profile) {
	if p.SessionMeta == nil {
		p.SessionMeta = &profile.SessionMeta{MaxTurnsLimit: 5}
	}
}

func nextTurnID(p *profile.Profile) string {
	p.SessionMeta.TurnsCompleted++
	return fmt.Sprintf("turn_%02d", p.SessionMeta.TurnsCompleted)
}

func reconcileAnchorCounter(p *profile.Profile) {
	if p.SessionMeta.AnchorCounter != 0 {
		return
	}
	for _, a := range p.PalateAnchors {
		var n int
		fmt.Sscanf(a.AnchorID, "anc_%d", &n)
		if n > p.SessionMeta.AnchorCounter {
			p.SessionMeta.AnchorCounter = n
		}
	}
}

func nextAnchorID(p *profile.Profile) string {
	p.SessionMeta.AnchorCounter++
	return fmt.Sprintf("anc_%02d", p.SessionMeta.AnchorCounter)
}

func newPalateAnchor(args RecordAnchorArgs, anchorID, turnID string) profile.PalateAnchor {
	return profile.PalateAnchor{
		AnchorID:            anchorID,
		DishName:            args.DishName,
		Role:                args.Role,
		ExtractedAffinities: args.ExtractedAffinities,
		PreparationNotes:    args.PreparationNotes,
		SourceTurn:          turnID,
	}
}

func (s *Store) RecordPalateAnchorTool() (tool.Tool, error) {
	return functiontool.New(functiontool.Config{
		Name:        "record_palate_anchor",
		Description: "Saves a confirmed dish example that the user selected or refined during conversation.",
	}, func(ctx agent.Context, args RecordAnchorArgs) (map[string]any, error) {
		return s.HandleRecordPalateAnchor(args)
	})
}

// --- Tool 3b: RemovePalateAnchor ---

type RemoveAnchorArgs struct {
	ProfileID string `json:"profile_id" jsonschema:"The user's profile ID"`
	AnchorID  string `json:"anchor_id" jsonschema:"The anchor id of the palate anchor to remove"`
	DishName  string `json:"dish_name" jsonschema:"The name of the dish to remove (fallback if anchor id unknown)"`
}

type RemoveAnchorResult struct {
	Removed   bool   `json:"removed"`
	AnchorID  string `json:"anchor_id"`
	DishName  string `json:"dish_name"`
	Remaining int    `json:"remaining_anchors"`
}

func (s *Store) HandleRemovePalateAnchor(args RemoveAnchorArgs) (RemoveAnchorResult, error) {
	result := RemoveAnchorResult{Removed: false, AnchorID: args.AnchorID, DishName: args.DishName}
	err := s.commit(args.ProfileID, func(p *profile.Profile) error {
		if p.PalateAnchors == nil {
			return nil
		}

		kept := filterPalateAnchors(p.PalateAnchors, args, &result)
		p.PalateAnchors = kept
		result.Remaining = len(p.PalateAnchors)

		return nil
	})
	if err != nil {
		return result, err
	}

	return result, nil
}

func matchAnchor(a profile.PalateAnchor, args RemoveAnchorArgs) bool {
	if args.AnchorID != "" && a.AnchorID == args.AnchorID {
		return true
	}
	if args.DishName != "" && a.DishName == args.DishName {
		return true
	}

	return false
}

func filterPalateAnchors(anchors []profile.PalateAnchor, args RemoveAnchorArgs, result *RemoveAnchorResult) []profile.PalateAnchor {
	kept := anchors[:0]
	for _, a := range anchors {
		if matchAnchor(a, args) {
			result.Removed = true
			result.AnchorID = a.AnchorID
			result.DishName = a.DishName
			continue
		}
		kept = append(kept, a)
	}
	return kept
}

func (s *Store) RemovePalateAnchorTool() (tool.Tool, error) {
	return functiontool.New(functiontool.Config{
		Name:        "remove_palate_anchor",
		Description: "Removes a palate anchor (saved dish) from the user's profile. Use when the user wants to delete or undo a previously recorded dish example.",
	}, func(ctx agent.Context, args RemoveAnchorArgs) (RemoveAnchorResult, error) {
		return s.HandleRemovePalateAnchor(args)
	})
}
