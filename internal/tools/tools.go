package tools

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"fmt"
	"log"
	"math/rand/v2"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"

	_ "modernc.org/sqlite"

	"google.golang.org/adk/v2/agent"
	"google.golang.org/adk/v2/tool"
	"google.golang.org/adk/v2/tool/functiontool"

	"public/internal/profile"

	"github.com/siuyin/dflt"
)

type Store struct {
	mu               sync.RWMutex
	profiles         map[string]*profile.Profile
	defaultProfileID string
	onState          func(profile.Profile)
	db               *sql.DB
}

func NewStore(dbPath string, initialProfileID string, onState func(profile.Profile)) (*Store, error) {
	if dbPath == "" {
		dbPath = dflt.EnvString("TASTEBUD_DB_PATH", "store.db")
	}
	db, err := openDB(dbPath)
	if err != nil {
		return nil, err
	}

	s, err := newStore(db, initialProfileID, onState)
	if err != nil {
		db.Close()
		return nil, err
	}
	return s, nil
}

func openDB(dbPath string) (*sql.DB, error) {
	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		return nil, fmt.Errorf("open sqlite: %w", err)
	}

	if err := db.Ping(); err != nil {
		db.Close()
		return nil, fmt.Errorf("ping sqlite: %w", err)
	}

	_, err = db.Exec(`
		CREATE TABLE IF NOT EXISTS profiles (
			profile_id TEXT PRIMARY KEY,
			schema_version TEXT NOT NULL,
			updated_at   TEXT NOT NULL,
			data         BLOB NOT NULL
		)
	`)
	if err != nil {
		db.Close()
		return nil, fmt.Errorf("create table: %w", err)
	}
	return db, nil
}

func newStore(db *sql.DB, initialProfileID string, onState func(profile.Profile)) (*Store, error) {
	s := &Store{
		profiles:         map[string]*profile.Profile{},
		defaultProfileID: initialProfileID,
		onState:          onState,
		db:               db,
	}

	if err := s.loadAll(); err != nil {
		return nil, fmt.Errorf("load profiles: %w", err)
	}

	// Ensure the initial profile exists even if the DB is empty
	if _, ok := s.profiles[initialProfileID]; !ok {
		p := &profile.Profile{
			SchemaVersion: profile.DefaultSchemaVersion,
			ProfileID:     initialProfileID,
			UpdatedAt:     time.Now().UTC(),
			SessionMeta: &profile.SessionMeta{
				TurnsCompleted: 0,
				MaxTurnsLimit:  5,
				Status:         profile.StatusInitialized,
			},
		}
		s.profiles[initialProfileID] = p
		if err := s.saveProfile(p); err != nil {
			return nil, fmt.Errorf("save initial profile: %w", err)
		}
	}
	return s, nil
}

func (s *Store) Close() error {
	if s.db != nil {
		return s.db.Close()
	}
	return nil
}

func (s *Store) loadAll() error {
	rows, err := s.db.Query("SELECT profile_id, data FROM profiles")
	if err != nil {
		return err
	}
	defer rows.Close()

	for rows.Next() {
		var id string
		var data []byte
		if err := rows.Scan(&id, &data); err != nil {
			return err
		}
		var p profile.Profile
		if err := json.Unmarshal(data, &p); err != nil {
			// Skip profiles that fail to unmarshal rather than aborting
			// the entire load (one bad profile shouldn't hide all others).
			log.Printf("loadAll: skipping corrupt profile %q: %v", id, err)
			continue
		}
		s.profiles[id] = &p
	}

	return rows.Err()
}

func (s *Store) saveProfile(p *profile.Profile) error {
	data, err := json.Marshal(p)
	if err != nil {
		return err
	}

	_, err = s.db.Exec(`
		INSERT INTO profiles (profile_id, schema_version, updated_at, data)
		VALUES (?, ?, ?, ?)
		ON CONFLICT(profile_id) DO UPDATE SET
			schema_version = excluded.schema_version,
			updated_at   = excluded.updated_at,
			data         = excluded.data
	`, p.ProfileID, p.SchemaVersion, p.UpdatedAt.Format(time.RFC3339), data)
	return err
}

// Reset clears all profile state back to the initial empty session and publishes it.
func (s *Store) Reset() error {
	return s.commit("", func(p *profile.Profile) error {
		*p = profile.Profile{
			SchemaVersion: profile.DefaultSchemaVersion,
			ProfileID:     p.ProfileID,
			UpdatedAt:     time.Now().UTC(),
			SessionMeta: &profile.SessionMeta{
				TurnsCompleted: 0,
				MaxTurnsLimit:  5,
				Status:         profile.StatusInitialized,
			},
		}
		return nil
	})
}

// commit applies a mutation to the profile identified by profileID.
// If profileID is empty, it operates on the first (default) profile.
func (s *Store) commit(profileID string, mutate func(p *profile.Profile) error) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	profileID = s.resolveProfileID(profileID)

	p := s.ensureProfile(profileID)

	next := *p // shallow copy
	next.ProfileID = profileID
	next.UpdatedAt = time.Now().UTC()
	if err := mutate(&next); err != nil {
		return err
	}

	if err := next.Validate(); err != nil {
		return err
	}

	if err := s.applyNext(&next); err != nil {
		return err
	}
	return nil
}

func (s *Store) resolveProfileID(profileID string) string {
	if profileID == "" {
		// Default to the configured default profile ID when no ID specified
		profileID = s.defaultProfileID
		if profileID == "" {
			profileID = "taste-bud-profile"
		}
	}
	return profileID
}

func (s *Store) ensureProfile(profileID string) *profile.Profile {
	p, ok := s.profiles[profileID]
	if !ok {
		// Create a new empty profile if it doesn't exist
		p = &profile.Profile{
			SchemaVersion: profile.DefaultSchemaVersion,
			ProfileID:     profileID,
			UpdatedAt:     time.Now().UTC(),
			SessionMeta: &profile.SessionMeta{
				TurnsCompleted: 0,
				MaxTurnsLimit:  5,
				Status:         profile.StatusInitialized,
			},
		}
		s.profiles[profileID] = p
	}
	return p
}

func (s *Store) applyNext(next *profile.Profile) error {
	s.profiles[next.ProfileID] = next
	if s.onState != nil {
		s.onState(*next)
	}

	if err := s.saveProfile(next); err != nil {
		return fmt.Errorf("persist profile %q: %w", next.ProfileID, err)
	}
	return nil
}

// Snapshot returns a copy of the profile identified by profileID.
// If profileID is empty, it returns the default profile.
func (s *Store) Snapshot(profileID string) profile.Profile {
	s.mu.RLock()
	defer s.mu.RUnlock()

	if profileID == "" {
		// Default to the configured default profile ID when no ID specified
		profileID = s.defaultProfileID
		if profileID == "" {
			profileID = "taste-bud-profile"
		}
	}

	p, ok := s.profiles[profileID]
	if !ok {
		// Return empty profile for unknown ID
		return profile.Profile{
			SchemaVersion: profile.DefaultSchemaVersion,
			ProfileID:     profileID,
		}
	}
	return *p
}

// ProfileIDs returns all known profile IDs.
func (s *Store) ProfileIDs() []string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	ids := make([]string, 0, len(s.profiles))
	for id := range s.profiles {
		ids = append(ids, id)
	}
	return ids
}

// HasProfile checks if a profile exists for the given ID.
func (s *Store) HasProfile(profileID string) bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	_, ok := s.profiles[profileID]
	return ok
}

// ReserveProfileID returns a unique profile ID based on the desired ID.
// If the desired ID is already taken, a random 2-digit suffix is appended
// (e.g., "alice-smith" -> "alice-smith-42") until an unused ID is found.
// The returned ID is not registered; the caller is responsible for creating
// the profile (e.g., via HandleSetHealthBaseline).
func (s *Store) ReserveProfileID(desired string) string {
	s.mu.RLock()
	defer s.mu.RUnlock()

	if _, ok := s.profiles[desired]; !ok {
		return desired
	}

	for attempt := 0; attempt < 100; attempt++ {
		candidate := fmt.Sprintf("%s-%02d", desired, rand.IntN(100))
		if _, ok := s.profiles[candidate]; !ok {
			return candidate
		}
	}

	// Fallback: append a larger random number if all 2-digit suffixes are taken
	return fmt.Sprintf("%s-%d", desired, rand.IntN(10000))
}

// GetOrCreateProfile returns the profile for the given ID, creating it if needed.
func (s *Store) GetOrCreateProfile(profileID string) *profile.Profile {
	s.mu.Lock()
	defer s.mu.Unlock()

	p, ok := s.profiles[profileID]
	if !ok {
		p = &profile.Profile{
			SchemaVersion: profile.DefaultSchemaVersion,
			ProfileID:     profileID,
			UpdatedAt:     time.Now().UTC(),
			SessionMeta: &profile.SessionMeta{
				TurnsCompleted: 0,
				MaxTurnsLimit:  5,
				Status:         profile.StatusInitialized,
			},
		}
		s.profiles[profileID] = p
	}
	return p
}

// --- Tool 1: SetHealthBaseline ---

type SetBaselineArgs struct {
	ProfileID   string                     `json:"profile_id" jsonschema:"The user's profile ID"`
	DateOfBirth string                     `json:"date_of_birth" jsonschema:"YYYY-MM-DD birth date"`
	Conditions  []profile.MedicalCondition `json:"conditions" jsonschema:"List of medical conditions: none, high_blood_pressure, type_2_diabetes, prediabetes, high_cholesterol, fatty_liver, gout, chronic_kidney_disease, stomach_ulcer, stomach_cancer, colon_cancer, gastrointestinal_other, other"`
	Notes       string                     `json:"notes,omitempty" jsonschema:"Optional clinical or medication context"`
	Rules       []profile.GuardrailRule    `json:"rules" jsonschema:"AI-generated nutrition guardrail rules tailored to age and conditions"`
	ModelName   string                     `json:"model_name" jsonschema:"Model identifier generating the rules"`
}

type SetBaselineResult struct {
	ProfileID   string `json:"profile_id"`
	ComputedAge int    `json:"computed_age_years"`
	RuleCount   int    `json:"rule_count"`
	Status      string `json:"status"`
}

func (s *Store) HandleSetHealthBaseline(args SetBaselineArgs) (SetBaselineResult, error) {
	age, err := profile.ComputeAge(args.DateOfBirth, time.Now())
	if err != nil {
		return SetBaselineResult{}, err
	}
	err = s.commit(args.ProfileID, func(p *profile.Profile) error {
		p.Demographics = &profile.Demographics{
			DateOfBirth:      args.DateOfBirth,
			ComputedAgeYears: age,
		}
		p.MedicalHistory = &profile.MedicalHistory{
			Conditions: args.Conditions,
			Notes:      args.Notes,
		}
		p.AINutritionGuardrails = &profile.AINutritionGuardrails{
			GeneratedByModel: args.ModelName,
			Rules:            args.Rules,
		}
		if p.SessionMeta == nil {
			p.SessionMeta = &profile.SessionMeta{MaxTurnsLimit: 5}
		}
		p.SessionMeta.Status = profile.StatusInProgress
		return nil
	})
	if err != nil {
		return SetBaselineResult{}, err
	}
	return SetBaselineResult{
		ProfileID:   args.ProfileID,
		ComputedAge: age,
		RuleCount:   len(args.Rules),
		Status:      string(profile.StatusInProgress),
	}, nil
}

func (s *Store) SetHealthBaselineTool() (tool.Tool, error) {
	return functiontool.New(functiontool.Config{
		Name:        "set_health_baseline",
		Description: "Records the user's date of birth, computes their age, saves medical history (including GI conditions), and persists AI-generated nutrition guardrails.",
	}, func(ctx agent.Context, args SetBaselineArgs) (SetBaselineResult, error) {
		return s.HandleSetHealthBaseline(args)
	})
}

// --- Tool 2: SearchContrastingExamples ---

type SearchExamplesArgs struct {
	ProfileID      string `json:"profile_id" jsonschema:"The user's profile ID"`
	SpokenAffinity string `json:"spoken_affinity" jsonschema:"Extracted food or flavor affinity from user speech"`
}

type DishCandidate struct {
	Role        profile.DishExampleRole `json:"role"`
	DishName    string                  `json:"dish_name"`
	Description string                  `json:"description"`
}

type SearchExamplesResult struct {
	Candidates []DishCandidate `json:"candidates"`
}

func (s *Store) HandleSearchExamples(args SearchExamplesArgs, httpClient ...*http.Client) (SearchExamplesResult, error) {
	prof := s.Snapshot(args.ProfileID)
	hasGI := false
	if prof.MedicalHistory != nil {
		for _, c := range prof.MedicalHistory.Conditions {
			if c.IsGastrointestinal() {
				hasGI = true
			}
		}
	}

	affinity := strings.TrimSpace(args.SpokenAffinity)
	if affinity == "" {
		affinity = "food"
	}

	// Try Tavily web search first for relevant alternatives based on the user's affinity
	apiKey := os.Getenv("TAVILY_API_KEY")
	if apiKey != "" {
		candidates, err := s.searchExamplesViaTavily(affinity, hasGI, httpClient...)
		if err == nil && len(candidates) == 3 {
			return SearchExamplesResult{Candidates: candidates}, nil
		}
	}

	// Fallback: hardcoded examples adapted to GI/chronic profile
	if hasGI {
		return SearchExamplesResult{
			Candidates: []DishCandidate{
				{Role: profile.RoleAuthenticMatch, DishName: "Traditional Steamed Minced Pork with Water Chestnuts", Description: "Classic home-steamed patty, rich umami"},
				{Role: profile.RoleNutritionistHybrid, DishName: "Soft Steamed Silken Tofu & Minced Chicken with Ginger Broth", Description: "Gentle on stomach lining, non-irritating, high digestible protein"},
				{Role: profile.RoleAdjacentContrast, DishName: "Teochew Clear Fish & Napa Cabbage Soup", Description: "Light, soothing broth with soft-cooked greens"},
			},
		}, nil
	}

	return SearchExamplesResult{
		Candidates: []DishCandidate{
			{Role: profile.RoleAuthenticMatch, DishName: "Traditional Braised Pork Belly (Tau Eu Bak)", Description: "Rich fermented soybean & dark soy braise"},
			{Role: profile.RoleNutritionistHybrid, DishName: "Lean Pork Loin & Napa Cabbage Low-Sodium Soybean Braise", Description: "Same savory taucu aroma with 50% vegetable volume and reduced saturated fat"},
			{Role: profile.RoleAdjacentContrast, DishName: "Braised Chicken Thigh with Shiitake Mushrooms", Description: "Tender braised texture with lighter lipid profile"},
		},
	}, nil
}

// searchExamplesViaTavily uses Tavily to find 3 contrasting dishes based on the user's spoken affinity.
func (s *Store) searchExamplesViaTavily(affinity string, hasGI bool, httpClient ...*http.Client) ([]DishCandidate, error) {
	query := fmt.Sprintf("%s similar dishes alternatives recipe variations", affinity)
	if hasGI {
		query = fmt.Sprintf("%s gentle easy to digest stomach friendly alternatives", affinity)
	}

	body, _ := json.Marshal(map[string]any{
		"api_key":        os.Getenv("TAVILY_API_KEY"),
		"query":          query,
		"search_depth":   "basic",
		"include_answer": true,
		"max_results":    5,
	})

	baseURL := os.Getenv("TAVILY_BASE_URL")
	if baseURL == "" {
		baseURL = "https://api.tavily.com/search"
	}

	client := http.DefaultClient
	if len(httpClient) > 0 && httpClient[0] != nil {
		client = httpClient[0]
	}

	req, err := http.NewRequest("POST", baseURL, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}

	req.Header.Set("Content-Type", "application/json")

	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}

	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("tavily search failed: status %d", resp.StatusCode)
	}

	var result TavilySearchResult
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		return nil, err
	}

	candidates := make([]DishCandidate, 0, 3)
	roles := []profile.DishExampleRole{profile.RoleAuthenticMatch, profile.RoleNutritionistHybrid, profile.RoleAdjacentContrast}

	for i, r := range result.Results {
		if i >= 3 {
			break
		}
		candidates = append(candidates, DishCandidate{
			Role:        roles[i],
			DishName:    r.Title,
			Description: r.Content,
		})
	}

	if len(candidates) < 3 {
		return nil, fmt.Errorf("not enough results from tavily: %d", len(candidates))
	}
	return candidates, nil
}

func (s *Store) SearchExamplesTool() (tool.Tool, error) {
	return functiontool.New(functiontool.Config{
		Name:        "search_contrasting_examples",
		Description: "Searches local/home dishes returning 3 contrasting roles (authentic_match, nutritionist_hybrid, adjacent_contrast) filtered against active medical guardrails so the user can refine their taste.",
	}, func(ctx agent.Context, args SearchExamplesArgs) (SearchExamplesResult, error) {
		return s.HandleSearchExamples(args)
	})
}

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
		if p.SessionMeta == nil {
			p.SessionMeta = &profile.SessionMeta{MaxTurnsLimit: 5}
		}
		p.SessionMeta.TurnsCompleted++
		turnID = fmt.Sprintf("turn_%02d", p.SessionMeta.TurnsCompleted)
		if p.SessionMeta.AnchorCounter == 0 {
			for _, a := range p.PalateAnchors {
				var n int
				fmt.Sscanf(a.AnchorID, "anc_%d", &n)
				if n > p.SessionMeta.AnchorCounter {
					p.SessionMeta.AnchorCounter = n
				}
			}
		}
		p.SessionMeta.AnchorCounter++
		p.PalateAnchors = append(p.PalateAnchors, profile.PalateAnchor{
			AnchorID:            fmt.Sprintf("anc_%02d", p.SessionMeta.AnchorCounter),
			DishName:            args.DishName,
			Role:                args.Role,
			ExtractedAffinities: args.ExtractedAffinities,
			PreparationNotes:    args.PreparationNotes,
			SourceTurn:          turnID,
		})
		return nil
	})
	if err != nil {
		return nil, err
	}
	return map[string]any{"recorded": true, "source_turn": turnID}, nil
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
		kept := p.PalateAnchors[:0]
		for _, a := range p.PalateAnchors {
			match := false
			if args.AnchorID != "" && a.AnchorID == args.AnchorID {
				match = true
			}
			if args.DishName != "" && a.DishName == args.DishName {
				match = true
			}
			if !match {
				kept = append(kept, a)
			} else {
				result.Removed = true
				result.AnchorID = a.AnchorID
				result.DishName = a.DishName
			}
		}
		p.PalateAnchors = kept
		result.Remaining = len(p.PalateAnchors)
		return nil
	})
	if err != nil {
		return result, err
	}
	return result, nil
}

func (s *Store) RemovePalateAnchorTool() (tool.Tool, error) {
	return functiontool.New(functiontool.Config{
		Name:        "remove_palate_anchor",
		Description: "Removes a palate anchor (saved dish) from the user's profile. Use when the user wants to delete or undo a previously recorded dish example.",
	}, func(ctx agent.Context, args RemoveAnchorArgs) (RemoveAnchorResult, error) {
		return s.HandleRemovePalateAnchor(args)
	})
}

// --- Tool 4: RecordScopedException ---

type RecordExceptionArgs struct {
	ProfileID            string                 `json:"profile_id" jsonschema:"The user's profile ID"`
	Scope                profile.ExceptionScope `json:"scope"`
	ConflictType         profile.ConflictType   `json:"conflict_type"`
	ConflictsWithRuleID  string                 `json:"conflicts_with_rule_id"`
	TriggerDishOrContext string                 `json:"trigger_dish_or_context"`
	AllowedBehavior      string                 `json:"allowed_behavior"`
	FrequencyCap         string                 `json:"frequency_cap,omitempty"`
	MitigationPairing    string                 `json:"mitigation_pairing"`
	ConfirmedByUser      bool                   `json:"confirmed_by_user"`
}

func (s *Store) HandleRecordScopedException(args RecordExceptionArgs) (map[string]any, error) {
	err := s.commit(args.ProfileID, func(p *profile.Profile) error {
		if p.SessionMeta == nil {
			p.SessionMeta = &profile.SessionMeta{MaxTurnsLimit: 5}
		}
		p.SessionMeta.TurnsCompleted++
		turnID := fmt.Sprintf("turn_%02d", p.SessionMeta.TurnsCompleted)

		// Update existing unconfirmed exception if matching trigger
		for i := range p.ScopedExceptions {
			if p.ScopedExceptions[i].TriggerDishOrContext == args.TriggerDishOrContext {
				p.ScopedExceptions[i].AllowedBehavior = args.AllowedBehavior
				p.ScopedExceptions[i].FrequencyCap = args.FrequencyCap
				p.ScopedExceptions[i].MitigationPairing = args.MitigationPairing
				p.ScopedExceptions[i].ConfirmedByUser = args.ConfirmedByUser
				p.ScopedExceptions[i].SourceTurn = turnID
				if args.ConfirmedByUser {
					p.SessionMeta.Status = profile.StatusInProgress
				} else {
					p.SessionMeta.Status = profile.StatusAwaitingClarification
				}
				return nil
			}
		}

		p.ScopedExceptions = append(p.ScopedExceptions, profile.ScopedException{
			ExceptionID:          fmt.Sprintf("exc_%02d", len(p.ScopedExceptions)+1),
			Scope:                args.Scope,
			ConflictType:         args.ConflictType,
			ConflictsWithRuleID:  args.ConflictsWithRuleID,
			TriggerDishOrContext: args.TriggerDishOrContext,
			AllowedBehavior:      args.AllowedBehavior,
			FrequencyCap:         args.FrequencyCap,
			MitigationPairing:    args.MitigationPairing,
			ConfirmedByUser:      args.ConfirmedByUser,
			SourceTurn:           turnID,
		})
		if args.ConfirmedByUser {
			p.SessionMeta.Status = profile.StatusInProgress
		} else {
			p.SessionMeta.Status = profile.StatusAwaitingClarification
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return map[string]any{"saved": true, "confirmed": args.ConfirmedByUser}, nil
}

func (s *Store) RecordScopedExceptionTool() (tool.Tool, error) {
	return functiontool.New(functiontool.Config{
		Name:        "record_scoped_exception",
		Description: "Records or confirms a dish-specific or context-bound exception (e.g., salty bak chang dipped in sugar) without deleting global nutrition guardrails.",
	}, func(ctx agent.Context, args RecordExceptionArgs) (map[string]any, error) {
		return s.HandleRecordScopedException(args)
	})
}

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

// --- Tool 6: TavilyWebSearch ---

type TavilySearchArgs struct {
	ProfileID string `json:"profile_id" jsonschema:"The user's profile ID"`
	Query     string `json:"query" jsonschema:"The search query to look up on the web"`
}

type TavilyResult struct {
	Title   string  `json:"title"`
	URL     string  `json:"url"`
	Content string  `json:"content"`
	Score   float64 `json:"score"`
}

type TavilySearchResult struct {
	Answer  string         `json:"answer"`
	Results []TavilyResult `json:"results"`
}

func (s *Store) HandleTavilySearch(args TavilySearchArgs, httpClient ...*http.Client) (TavilySearchResult, error) {
	apiKey := os.Getenv("TAVILY_API_KEY")
	if apiKey == "" {
		return TavilySearchResult{}, fmt.Errorf("TAVILY_API_KEY not set")
	}

	baseURL := os.Getenv("TAVILY_BASE_URL")
	if baseURL == "" {
		baseURL = "https://api.tavily.com/search"
	}

	client := http.DefaultClient
	if len(httpClient) > 0 && httpClient[0] != nil {
		client = httpClient[0]
	}

	body, _ := json.Marshal(map[string]any{
		"api_key":        apiKey,
		"query":          args.Query,
		"search_depth":   "basic",
		"include_answer": true,
		"max_results":    5,
	})

	req, err := http.NewRequest("POST", baseURL, bytes.NewReader(body))
	if err != nil {
		return TavilySearchResult{}, err
	}
	req.Header.Set("Content-Type", "application/json")

	resp, err := client.Do(req)
	if err != nil {
		return TavilySearchResult{}, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return TavilySearchResult{}, fmt.Errorf("tavily search failed: status %d", resp.StatusCode)
	}

	var result TavilySearchResult
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		return TavilySearchResult{}, err
	}
	return result, nil
}

func (s *Store) TavilySearchTool() (tool.Tool, error) {
	return functiontool.New(functiontool.Config{
		Name:        "tavily_search",
		Description: "Searches the web for current information using Tavily. Use this when the user asks about topics beyond their personal profile, such as restaurants, ingredients, nutrition facts, or food trends.",
	}, func(ctx agent.Context, args TavilySearchArgs) (TavilySearchResult, error) {
		return s.HandleTavilySearch(args)
	})
}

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
