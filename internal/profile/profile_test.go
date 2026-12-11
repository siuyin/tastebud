package profile

import (
	"strings"
	"testing"
	"time"
)

func TestComputeAge(t *testing.T) {
	tests := []struct {
		name      string
		dob       string
		refDate   time.Time
		wantAge   int
		wantErr   bool
		errSubstr string
	}{
		{
			name:    "1962-06-28 on 2026-12-11 -> 64",
			dob:     "1962-06-28",
			refDate: time.Date(2026, 12, 11, 0, 0, 0, 0, time.UTC),
			wantAge: 64,
		},
		{
			name:    "1958-11-15 on 2026-12-11 -> 68",
			dob:     "1958-11-15",
			refDate: time.Date(2026, 12, 11, 0, 0, 0, 0, time.UTC),
			wantAge: 68,
		},
		{
			name:    "1965-03-10 on 2026-12-11 -> 61",
			dob:     "1965-03-10",
			refDate: time.Date(2026, 12, 11, 0, 0, 0, 0, time.UTC),
			wantAge: 61,
		},
		{
			name:    "birthday not yet reached -> age minus 1",
			dob:     "1962-12-28",
			refDate: time.Date(2026, 12, 11, 0, 0, 0, 0, time.UTC),
			wantAge: 63,
		},
		{
			name:      "invalid date format",
			dob:       "not-a-date",
			refDate:   time.Date(2026, 12, 11, 0, 0, 0, 0, time.UTC),
			wantErr:   true,
			errSubstr: "invalid date_of_birth",
		},
		{
			name:      "age below 18",
			dob:       "2020-01-01",
			refDate:   time.Date(2026, 12, 11, 0, 0, 0, 0, time.UTC),
			wantAge:   0,
			wantErr:   true,
			errSubstr: "outside supported range",
		},
		{
			name:      "age above 130",
			dob:       "1890-01-01",
			refDate:   time.Date(2026, 12, 11, 0, 0, 0, 0, time.UTC),
			wantAge:   0,
			wantErr:   true,
			errSubstr: "outside supported range",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := ComputeAge(tt.dob, tt.refDate)
			if tt.wantErr {
				if err == nil {
					t.Fatalf("expected error, got nil")
				}
				if tt.errSubstr != "" && !strings.Contains(err.Error(), tt.errSubstr) {
					t.Errorf("expected error to contain %q, got %q", tt.errSubstr, err.Error())
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if got != tt.wantAge {
				t.Errorf("ComputeAge(%q) = %d, want %d", tt.dob, got, tt.wantAge)
			}
		})
	}
}

func newValidProfile() Profile {
	return Profile{
		SchemaVersion: DefaultSchemaVersion,
		ProfileID:     "p1",
		UpdatedAt:     time.Now(),
		Demographics: &Demographics{
			DateOfBirth:      "1962-06-28",
			ComputedAgeYears: 64,
		},
		MedicalHistory: &MedicalHistory{
			Conditions: []MedicalCondition{ConditionHighBloodPressure, ConditionHighCholesterol},
			Notes:      "hypertension and hyperlipidemia",
		},
		AINutritionGuardrails: &AINutritionGuardrails{
			GeneratedByModel: "gemini-2.5-flash",
			Rules: []GuardrailRule{
				{RuleID: "rule_sodium", Category: CategorySodium, Directive: "sodium <= 1500mg/day", Severity: SeverityHardLimit, RationaleCondition: ConditionHighBloodPressure},
			},
		},
		PalateAnchors: []PalateAnchor{
			{AnchorID: "a1", DishName: "Braised Pork Belly", Role: RoleAuthenticMatch, ExtractedAffinities: []string{"braised pork"}, SourceTurn: "turn_01"},
		},
		SessionMeta: &SessionMeta{TurnsCompleted: 4, MaxTurnsLimit: 10, Status: StatusConfirmedComplete, PlainLanguageSummary: "summary"},
	}
}

func TestValidate_Profile(t *testing.T) {
	mutNilPtr := func(p *Profile, field string) {
		switch field {
		case "demographics":
			p.Demographics = nil
		case "medicalhistory":
			p.MedicalHistory = nil
		case "guardrails":
			p.AINutritionGuardrails = nil
		case "summary":
			p.SessionMeta.PlainLanguageSummary = ""
		}
	}

	tests := []struct {
		name      string
		mutate    func(*Profile)
		wantErr   bool
		errSubstr string
	}{
		{
			name: "valid complete profile",
		},
		{
			name:      "empty schema version",
			mutate:    func(p *Profile) { p.SchemaVersion = "" },
			wantErr:   true,
			errSubstr: "unsupported schema_version",
		},
		{
			name:      "invalid schema version",
			mutate:    func(p *Profile) { p.SchemaVersion = "not-a-version" },
			wantErr:   true,
			errSubstr: "unsupported schema_version",
		},
		{
			name:      "empty profile id",
			mutate:    func(p *Profile) { p.ProfileID = "" },
			wantErr:   true,
			errSubstr: "profile_id is required",
		},
		{
			name:      "zero updated at",
			mutate:    func(p *Profile) { p.UpdatedAt = time.Time{} },
			wantErr:   true,
			errSubstr: "updated_at is required",
		},
		{
			name:      "age below 18",
			mutate:    func(p *Profile) { p.Demographics.ComputedAgeYears = 17 },
			wantErr:   true,
			errSubstr: "out of range",
		},
		{
			name:      "age above 130",
			mutate:    func(p *Profile) { p.Demographics.ComputedAgeYears = 131 },
			wantErr:   true,
			errSubstr: "out of range",
		},
		{
			name: "none combined with other conditions",
			mutate: func(p *Profile) {
				p.MedicalHistory.Conditions = []MedicalCondition{ConditionNone, ConditionHighBloodPressure}
			},
			wantErr:   true,
			errSubstr: `cannot combine "none"`,
		},
		{
			name:      "empty conditions list",
			mutate:    func(p *Profile) { p.MedicalHistory.Conditions = nil },
			wantErr:   true,
			errSubstr: "conditions cannot be empty",
		},
		{
			name:      "anchor bad source turn",
			mutate:    func(p *Profile) { p.PalateAnchors[0].SourceTurn = "bad_turn" },
			wantErr:   true,
			errSubstr: "invalid anchor source_turn",
		},
		{
			name: "exception references unknown rule",
			mutate: func(p *Profile) {
				p.ScopedExceptions = []ScopedException{
					{ExceptionID: "e1", ConflictsWithRuleID: "unknown_rule", SourceTurn: "turn_02"},
				}
			},
			wantErr:   true,
			errSubstr: "references unknown rule_id",
		},
		{
			name: "exception bad source turn",
			mutate: func(p *Profile) {
				p.ScopedExceptions = []ScopedException{
					{ExceptionID: "e1", ConflictsWithRuleID: "rule_sodium", SourceTurn: "bad_turn"},
				}
			},
			wantErr:   true,
			errSubstr: "invalid exception source_turn",
		},
		{
			name:      "confirmed complete missing baseline",
			mutate:    func(p *Profile) { mutNilPtr(p, "demographics") },
			wantErr:   true,
			errSubstr: "health baseline required before confirmed_complete",
		},
		{
			name:      "confirmed complete missing palate anchors",
			mutate:    func(p *Profile) { p.PalateAnchors = nil },
			wantErr:   true,
			errSubstr: "at least one palate_anchor required before confirmed_complete",
		},
		{
			name: "confirmed complete unconfirmed exception",
			mutate: func(p *Profile) {
				p.ScopedExceptions = []ScopedException{
					{ExceptionID: "e1", ConflictsWithRuleID: "rule_sodium", SourceTurn: "turn_02", ConfirmedByUser: false},
				}
			},
			wantErr:   true,
			errSubstr: "unconfirmed exception",
		},
		{
			name:      "confirmed complete missing summary",
			mutate:    func(p *Profile) { mutNilPtr(p, "summary") },
			wantErr:   true,
			errSubstr: "plain_language_summary required before confirmed_complete",
		},
		{
			name: "not complete status skips completion checks",
			mutate: func(p *Profile) {
				p.SessionMeta.Status = StatusInProgress
				p.SessionMeta.PlainLanguageSummary = ""
				p.PalateAnchors = nil
				p.Demographics = nil
				p.MedicalHistory = nil
				p.AINutritionGuardrails = nil
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			p := newValidProfile()
			if tt.mutate != nil {
				tt.mutate(&p)
			}
			err := p.Validate()
			if tt.wantErr {
				if err == nil {
					t.Fatalf("expected error, got nil")
				}
				if tt.errSubstr != "" && !strings.Contains(err.Error(), tt.errSubstr) {
					t.Errorf("expected error to contain %q, got %q", tt.errSubstr, err.Error())
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
		})
	}
}

func TestMedicalCondition_IsGastrointestinal(t *testing.T) {
	tests := []struct {
		c    MedicalCondition
		want bool
	}{
		{ConditionStomachUlcer, true},
		{ConditionStomachCancer, true},
		{ConditionColonCancer, true},
		{ConditionGastrointestinalOther, true},
		{ConditionNone, false},
		{ConditionHighBloodPressure, false},
		{ConditionType2Diabetes, false},
	}
	for _, tt := range tests {
		if got := tt.c.IsGastrointestinal(); got != tt.want {
			t.Errorf("IsGastrointestinal(%q) = %v, want %v", tt.c, got, tt.want)
		}
	}
}
