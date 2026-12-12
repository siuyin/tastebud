package tools

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"log"
	"sync"
	"time"

	_ "modernc.org/sqlite"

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
