package agent

import (
	"os"
	"path/filepath"
	"testing"

	"google.golang.org/genai"

	"public/internal/tools"
)

func TestResolveLiveConfigDefaults(t *testing.T) {
	// Ensure env vars are not set so defaults apply
	os.Unsetenv(EnvLiveModel)
	os.Unsetenv(EnvLiveVoice)

	cfg := LiveConfig{APIKey: "test-key"}
	resolved := ResolveLiveConfig(cfg)

	if resolved.ModelName != DefaultLiveModelName {
		t.Errorf("ModelName = %q, want %q", resolved.ModelName, DefaultLiveModelName)
	}
	if resolved.VoiceName != DefaultLiveVoiceName {
		t.Errorf("VoiceName = %q, want %q", resolved.VoiceName, DefaultLiveVoiceName)
	}
	if resolved.APIKey != "test-key" {
		t.Errorf("APIKey = %q, want %q", resolved.APIKey, "test-key")
	}
	if resolved.UserID != "" {
		t.Errorf("UserID = %q, want empty", resolved.UserID)
	}
	if resolved.SessionID != "" {
		t.Errorf("SessionID = %q, want empty", resolved.SessionID)
	}
}

func TestResolveLiveConfigEnvOverride(t *testing.T) {
	// Set env vars
	os.Setenv(EnvLiveModel, "gemini-2.0-flash")
	os.Setenv(EnvLiveVoice, "Puck")
	defer func() {
		os.Unsetenv(EnvLiveModel)
		os.Unsetenv(EnvLiveVoice)
	}()

	cfg := LiveConfig{APIKey: "test-key"}
	resolved := ResolveLiveConfig(cfg)

	if resolved.ModelName != "gemini-2.0-flash" {
		t.Errorf("ModelName = %q, want %q", resolved.ModelName, "gemini-2.0-flash")
	}
	if resolved.VoiceName != "Puck" {
		t.Errorf("VoiceName = %q, want %q", resolved.VoiceName, "Puck")
	}
}

func TestResolveLiveConfigExplicitOverridesEnv(t *testing.T) {
	os.Setenv(EnvLiveModel, "env-model")
	os.Setenv(EnvLiveVoice, "env-voice")
	defer func() {
		os.Unsetenv(EnvLiveModel)
		os.Unsetenv(EnvLiveVoice)
	}()

	cfg := LiveConfig{APIKey: "test-key", ModelName: "explicit-model", VoiceName: "explicit-voice"}
	resolved := ResolveLiveConfig(cfg)

	if resolved.ModelName != "explicit-model" {
		t.Errorf("ModelName = %q, want %q", resolved.ModelName, "explicit-model")
	}
	if resolved.VoiceName != "explicit-voice" {
		t.Errorf("VoiceName = %q, want %q", resolved.VoiceName, "explicit-voice")
	}
}

func TestResolveLiveConfigEmptyStringUsesEnv(t *testing.T) {
	os.Setenv(EnvLiveModel, "env-model")
	defer func() {
		os.Unsetenv(EnvLiveModel)
		os.Unsetenv(EnvLiveVoice)
	}()

	// Explicit empty string should fall back to env
	cfg := LiveConfig{APIKey: "test-key", ModelName: ""}
	resolved := ResolveLiveConfig(cfg)

	if resolved.ModelName != "env-model" {
		t.Errorf("ModelName = %q, want %q", resolved.ModelName, "env-model")
	}
}

func TestResolveLiveConfigWhitespaceUsesEnv(t *testing.T) {
	os.Setenv(EnvLiveModel, "env-model")
	defer func() {
		os.Unsetenv(EnvLiveModel)
		os.Unsetenv(EnvLiveVoice)
	}()

	cfg := LiveConfig{APIKey: "test-key", ModelName: "   "}
	resolved := ResolveLiveConfig(cfg)

	if resolved.ModelName != "env-model" {
		t.Errorf("ModelName = %q, want %q", resolved.ModelName, "env-model")
	}
}

func TestLiveToolsDeclaresSevenTools(t *testing.T) {
	tools := liveTools()

	if len(tools) != 1 {
		t.Errorf("liveTools returned %d tool groups, want 1", len(tools))
	}

	funcDecls := tools[0].FunctionDeclarations
	expectedNames := []string{
		"set_health_baseline",
		"search_contrasting_examples",
		"record_palate_anchor",
		"record_scoped_exception",
		"confirm_profile_complete",
		"tavily_search",
		"remove_palate_anchor",
		"get_user_profile",
	}

	if len(funcDecls) != len(expectedNames) {
		t.Fatalf("liveTools declared %d functions, want %d", len(funcDecls), len(expectedNames))
	}

	found := make(map[string]bool)
	for _, fd := range funcDecls {
		found[fd.Name] = true
	}

	for _, name := range expectedNames {
		if !found[name] {
			t.Errorf("missing function declaration: %s", name)
		}
	}
}

func requiredFields(fd *genai.FunctionDeclaration) []string {
	schema, ok := fd.ParametersJsonSchema.(map[string]any)
	if !ok {
		return nil
	}
	req, ok := schema["required"].([]string)
	if !ok {
		return nil
	}
	return req
}

func TestLiveToolsSchemasHaveRequiredFields(t *testing.T) {
	tools := liveTools()
	funcDecls := tools[0].FunctionDeclarations

	// Build a map by name for easy lookup
	decls := make(map[string]*genai.FunctionDeclaration)
	for _, fd := range funcDecls {
		decls[fd.Name] = fd
	}

	// set_health_baseline requires date_of_birth, conditions, rules, model_name
	fd := decls["set_health_baseline"]
	if fd == nil {
		t.Fatal("set_health_baseline declaration not found")
	}
	req := requiredFields(fd)
	if len(req) != 4 {
		t.Errorf("set_health_baseline required fields = %v, want 4", req)
	}

	// search_contrasting_examples requires profile_id, spoken_affinity
	fd = decls["search_contrasting_examples"]
	if fd == nil {
		t.Fatal("search_contrasting_examples declaration not found")
	}
	req = requiredFields(fd)
	if len(req) != 2 || req[0] != "profile_id" || req[1] != "spoken_affinity" {
		t.Errorf("search_contrasting_examples required = %v, want [profile_id spoken_affinity]", req)
	}

	// record_palate_anchor requires profile_id, dish_name, role
	fd = decls["record_palate_anchor"]
	if fd == nil {
		t.Fatal("record_palate_anchor declaration not found")
	}
	req = requiredFields(fd)
	if len(req) != 3 {
		t.Errorf("record_palate_anchor required fields = %v, want 3", req)
	}

	// record_scoped_exception requires profile_id + 7 fields
	fd = decls["record_scoped_exception"]
	if fd == nil {
		t.Fatal("record_scoped_exception declaration not found")
	}
	req = requiredFields(fd)
	expectedRequired := []string{"profile_id", "scope", "conflict_type", "conflicts_with_rule_id", "trigger_dish_or_context", "allowed_behavior", "mitigation_pairing", "confirmed_by_user"}
	if len(req) != len(expectedRequired) {
		t.Errorf("record_scoped_exception required fields = %v, want %v", req, expectedRequired)
	}

	// confirm_profile_complete requires profile_id, plain_language_summary
	fd = decls["confirm_profile_complete"]
	if fd == nil {
		t.Fatal("confirm_profile_complete declaration not found")
	}
	req = requiredFields(fd)
	if len(req) != 2 || req[0] != "profile_id" || req[1] != "plain_language_summary" {
		t.Errorf("confirm_profile_complete required = %v, want [profile_id plain_language_summary]", req)
	}

	// tavily_search requires profile_id, query
	fd = decls["tavily_search"]
	if fd == nil {
		t.Fatal("tavily_search declaration not found")
	}
	req = requiredFields(fd)
	if len(req) != 2 || req[0] != "profile_id" || req[1] != "query" {
		t.Errorf("tavily_search required = %v, want [profile_id query]", req)
	}

	// remove_palate_anchor has no required fields
	fd = decls["remove_palate_anchor"]
	if fd == nil {
		t.Fatal("remove_palate_anchor declaration not found")
	}
	req = requiredFields(fd)
	if len(req) != 0 {
		t.Errorf("remove_palate_anchor required fields = %v, want empty", req)
	}
}

func TestLiveRequestQueueSendRealtime(t *testing.T) {
	q := NewLiveRequestQueue()

	blob := &genai.Blob{Data: []byte("audio-data"), MIMEType: "audio/l16;rate=16000"}
	q.SendRealtime(blob)

	q.Close()
}

func TestLiveRequestQueueSendContent(t *testing.T) {
	q := NewLiveRequestQueue()

	content := &genai.Content{
		Parts: []*genai.Part{{Text: "hello"}},
	}
	q.SendContent(content)

	q.Close()
}

func TestLiveSessionConfigStored(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "test.db")
	store, err := tools.NewStore(dbPath, "tb_user_01", nil)
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}
	t.Cleanup(func() {
		if err := store.Close(); err != nil {
			t.Logf("store close: %v", err)
		}
	})
	sess := &LiveSession{
		config: LiveConfig{
			APIKey:    "test-key",
			ModelName: "gemini-4-live",
			VoiceName: "Aoede",
			UserID:    "user_01",
			SessionID: "sess_01",
		},
		store: store,
	}

	if sess.config.APIKey != "test-key" {
		t.Errorf("config.APIKey = %q, want %q", sess.config.APIKey, "test-key")
	}
	if sess.config.ModelName != "gemini-4-live" {
		t.Errorf("config.ModelName = %q, want %q", sess.config.ModelName, "gemini-4-live")
	}
	if sess.config.VoiceName != "Aoede" {
		t.Errorf("config.VoiceName = %q, want %q", sess.config.VoiceName, "Aoede")
	}
	if sess.store == nil {
		t.Error("store should not be nil")
	}
}
