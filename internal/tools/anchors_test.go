package tools

import (
	"testing"

	"public/internal/profile"
)

func TestRecordPalateAnchor(t *testing.T) {
	s := testStore(t)
	out, err := s.HandleRecordPalateAnchor(RecordAnchorArgs{
		DishName:            "Traditional Braised Pork Belly",
		Role:                profile.RoleAuthenticMatch,
		ExtractedAffinities: []string{"braised pork", "fermented soy beans"},
		PreparationNotes:    "slow-braised with dark soy",
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if out["recorded"] != true {
		t.Errorf("expected recorded=true, got %v", out["recorded"])
	}
	turnID, _ := out["source_turn"].(string)
	if turnID != "turn_01" {
		t.Errorf("source_turn = %q, want turn_01", turnID)
	}

	p := s.Snapshot("p1")
	if len(p.PalateAnchors) != 1 {
		t.Fatalf("expected 1 anchor, got %d", len(p.PalateAnchors))
	}
	a := p.PalateAnchors[0]
	if a.DishName != "Traditional Braised Pork Belly" {
		t.Errorf("anchor dish = %q", a.DishName)
	}
	if a.Role != profile.RoleAuthenticMatch {
		t.Errorf("anchor role = %q", a.Role)
	}
	if a.SourceTurn != "turn_01" {
		t.Errorf("anchor source_turn = %q, want turn_01", a.SourceTurn)
	}
	if p.SessionMeta.TurnsCompleted != 1 {
		t.Errorf("turns_completed = %d, want 1", p.SessionMeta.TurnsCompleted)
	}

	// Second anchor increments turn
	out2, err := s.HandleRecordPalateAnchor(RecordAnchorArgs{
		DishName: "Lean Pork Loin",
		Role:     profile.RoleNutritionistHybrid,
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	turnID2, _ := out2["source_turn"].(string)
	if turnID2 != "turn_02" {
		t.Errorf("second source_turn = %q, want turn_02", turnID2)
	}
	p2 := s.Snapshot("p1")
	if len(p2.PalateAnchors) != 2 {
		t.Errorf("expected 2 anchors, got %d", len(p2.PalateAnchors))
	}
	if p2.SessionMeta.TurnsCompleted != 2 {
		t.Errorf("turns_completed = %d, want 2", p2.SessionMeta.TurnsCompleted)
	}
}

func TestRemovePalateAnchorByID(t *testing.T) {
	s := testStore(t)
	s.HandleRecordPalateAnchor(RecordAnchorArgs{DishName: "Dish A", Role: profile.RoleAuthenticMatch})
	s.HandleRecordPalateAnchor(RecordAnchorArgs{DishName: "Dish B", Role: profile.RoleAuthenticMatch})
	s.HandleRecordPalateAnchor(RecordAnchorArgs{DishName: "Dish C", Role: profile.RoleAuthenticMatch})

	p := s.Snapshot("p1")
	if len(p.PalateAnchors) != 3 {
		t.Fatalf("expected 3 anchors, got %d", len(p.PalateAnchors))
	}
	if p.PalateAnchors[0].AnchorID == p.PalateAnchors[1].AnchorID || p.PalateAnchors[1].AnchorID == p.PalateAnchors[2].AnchorID {
		t.Error("anchor IDs must be unique")
	}

	// Remove middle anchor by ID
	out, err := s.HandleRemovePalateAnchor(RemoveAnchorArgs{AnchorID: p.PalateAnchors[1].AnchorID})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !out.Removed {
		t.Error("expected removed=true")
	}
	if out.Remaining != 2 {
		t.Errorf("expected 2 remaining anchors, got %d", out.Remaining)
	}

	p2 := s.Snapshot("p1")
	if len(p2.PalateAnchors) != 2 {
		t.Fatalf("expected 2 anchors after removal, got %d", len(p2.PalateAnchors))
	}
	if p2.PalateAnchors[0].DishName != "Dish A" || p2.PalateAnchors[1].DishName != "Dish C" {
		t.Errorf("unexpected anchors after removal: %v", p2.PalateAnchors)
	}

	// New anchor must not reuse a deleted ID
	s.HandleRecordPalateAnchor(RecordAnchorArgs{DishName: "Dish D", Role: profile.RoleAuthenticMatch})
	p3 := s.Snapshot("p1")
	if len(p3.PalateAnchors) != 3 {
		t.Fatalf("expected 3 anchors after re-add, got %d", len(p3.PalateAnchors))
	}
	ids := map[string]bool{}
	for _, a := range p3.PalateAnchors {
		if ids[a.AnchorID] {
			t.Errorf("duplicate anchor_id %q after deletion/re-add", a.AnchorID)
		}
		ids[a.AnchorID] = true
	}
}

func TestRemovePalateAnchorByDishName(t *testing.T) {
	s := testStore(t)
	s.HandleRecordPalateAnchor(RecordAnchorArgs{DishName: "Dim Sum Yam Fritters", Role: profile.RoleAuthenticMatch})

	out, err := s.HandleRemovePalateAnchor(RemoveAnchorArgs{DishName: "Dim Sum Yam Fritters"})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !out.Removed {
		t.Error("expected removed=true")
	}
	if out.DishName != "Dim Sum Yam Fritters" {
		t.Errorf("removed dish_name = %q", out.DishName)
	}

	p := s.Snapshot("p1")
	if len(p.PalateAnchors) != 0 {
		t.Errorf("expected 0 anchors after removal, got %d", len(p.PalateAnchors))
	}
}

func TestRemovePalateAnchorNotFound(t *testing.T) {
	s := testStore(t)
	s.HandleRecordPalateAnchor(RecordAnchorArgs{DishName: "Only Dish", Role: profile.RoleAuthenticMatch})

	out, err := s.HandleRemovePalateAnchor(RemoveAnchorArgs{AnchorID: "anc_99"})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if out.Removed {
		t.Error("expected removed=false for unknown anchor_id")
	}

	out2, err := s.HandleRemovePalateAnchor(RemoveAnchorArgs{DishName: "Non Existent"})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if out2.Removed {
		t.Error("expected removed=false for unknown dish_name")
	}

	p := s.Snapshot("p1")
	if len(p.PalateAnchors) != 1 {
		t.Errorf("expected 1 anchor unchanged, got %d", len(p.PalateAnchors))
	}
}

func TestRemovePalateAnchorEmpty(t *testing.T) {
	s := testStore(t)
	out, err := s.HandleRemovePalateAnchor(RemoveAnchorArgs{AnchorID: "anc_01"})
	if err != nil {
		t.Fatalf("unexpected error on empty store: %v", err)
	}
	if out.Removed {
		t.Error("expected removed=false on empty store")
	}
}
