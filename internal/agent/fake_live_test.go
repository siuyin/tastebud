package agent

import (
	"context"
	"strings"
	"testing"
	"time"

	"google.golang.org/genai"
)

func fakeSendText(t *testing.T, f *fakeLiveSession, text string) {
	t.Helper()

	err := f.SendClientContent(genai.LiveClientContentInput{
		Turns: []*genai.Content{genai.NewContentFromText(text, genai.RoleUser)},
	})
	if err != nil {
		t.Fatalf("SendClientContent(%q): %v", text, err)
	}
}

func fakeRecv(t *testing.T, f *fakeLiveSession) *genai.LiveServerMessage {
	t.Helper()

	type result struct {
		msg *genai.LiveServerMessage
		err error
	}
	ch := make(chan result, 1)
	go func() {
		msg, err := f.Receive()
		ch <- result{msg: msg, err: err}
	}()

	select {
	case r := <-ch:
		if r.err != nil {
			t.Fatalf("Receive: %v", r.err)
		}

		return r.msg
	case <-time.After(2 * time.Second):
		t.Fatal("Receive timed out waiting for fake message")

		return nil
	}
}

func fakeRecvText(t *testing.T, f *fakeLiveSession) string {
	t.Helper()

	msg := fakeRecv(t, f)
	if msg.ServerContent == nil || msg.ServerContent.OutputTranscription == nil {
		t.Fatalf("expected text message, got %+v", msg)
	}

	return msg.ServerContent.OutputTranscription.Text
}

func fakeRecvToolCall(t *testing.T, f *fakeLiveSession, wantName string) *genai.FunctionCall {
	t.Helper()

	msg := fakeRecv(t, f)
	if msg.ToolCall == nil || len(msg.ToolCall.FunctionCalls) != 1 {
		t.Fatalf("expected tool call %q, got %+v", wantName, msg)
	}

	fc := msg.ToolCall.FunctionCalls[0]
	if fc.Name != wantName {
		t.Fatalf("tool call name = %q, want %q", fc.Name, wantName)
	}

	return fc
}

func fakeRespond(t *testing.T, f *fakeLiveSession, fc *genai.FunctionCall, response map[string]any) {
	t.Helper()

	err := f.SendToolResponse(genai.LiveToolResponseInput{
		FunctionResponses: []*genai.FunctionResponse{
			{ID: fc.ID, Name: fc.Name, Response: response},
		},
	})
	if err != nil {
		t.Fatalf("SendToolResponse(%s): %v", fc.Name, err)
	}
}

// fakeIdentify drives the fake through the profile-ID step and returns the
// get_user_profile call for the caller to respond to.
func fakeIdentify(t *testing.T, f *fakeLiveSession, profileID string) *genai.FunctionCall {
	t.Helper()

	fakeSendText(t, f, "My profile ID is "+profileID)
	fc := fakeRecvToolCall(t, f, "get_user_profile")
	if got := fc.Args["profile_id"]; got != profileID {
		t.Fatalf("get_user_profile profile_id = %v, want %q", got, profileID)
	}

	return fc
}

func TestFakeLiveGreeting(t *testing.T) {
	f := newFakeLiveSession()
	defer f.Close()

	fakeSendText(t, f, "Please introduce yourself.")
	text := fakeRecvText(t, f)
	if !strings.Contains(text, "profile ID") {
		t.Fatalf("greeting = %q, want it to ask for a profile ID", text)
	}
}

func TestFakeLiveProfileLookupFlow(t *testing.T) {
	f := newFakeLiveSession()
	defer f.Close()

	fc := fakeIdentify(t, f, "taste-bud-profile")
	fakeRespond(t, f, fc, map[string]any{"found": false})

	text := fakeRecvText(t, f)
	if text == "" {
		t.Fatal("expected a welcome reply after get_user_profile response")
	}
}

func TestFakeLiveBaselineFlow(t *testing.T) {
	tests := []struct {
		name     string
		message  string
		wantDOB  string
		wantCond string
	}{
		{
			name:     "with high blood pressure",
			message:  "My date of birth is 1962-06-28 and I have high blood pressure",
			wantDOB:  "1962-06-28",
			wantCond: "high_blood_pressure",
		},
		{
			name:     "date of birth only",
			message:  "My date of birth is 1962-06-28",
			wantDOB:  "1962-06-28",
			wantCond: "none",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := newFakeLiveSession()
			defer f.Close()

			fc := fakeIdentify(t, f, "taste-bud-profile")
			fakeRespond(t, f, fc, map[string]any{"found": false})
			_ = fakeRecvText(t, f)

			fakeSendText(t, f, tt.message)
			call := fakeRecvToolCall(t, f, "set_health_baseline")

			if got := call.Args["date_of_birth"]; got != tt.wantDOB {
				t.Fatalf("date_of_birth = %v, want %q", got, tt.wantDOB)
			}
			if got := call.Args["profile_id"]; got != "taste-bud-profile" {
				t.Fatalf("profile_id = %v, want taste-bud-profile", got)
			}
			conds, _ := call.Args["conditions"].([]string)
			if len(conds) != 1 || conds[0] != tt.wantCond {
				t.Fatalf("conditions = %v, want [%s]", conds, tt.wantCond)
			}

			fakeRespond(t, f, call, map[string]any{"status": "in_progress"})
			if text := fakeRecvText(t, f); !strings.Contains(text, "saved your health baseline") {
				t.Fatalf("baseline ack = %q", text)
			}
		})
	}
}

func TestFakeLiveDishToAnchorFlow(t *testing.T) {
	f := newFakeLiveSession()
	defer f.Close()

	fc := fakeIdentify(t, f, "taste-bud-profile")
	fakeRespond(t, f, fc, map[string]any{"found": true})
	_ = fakeRecvText(t, f)

	fakeSendText(t, f, "I like lamb biriyani")
	searchCall := fakeRecvToolCall(t, f, "search_contrasting_examples")
	if got := searchCall.Args["spoken_affinity"]; got != "lamb biriyani" {
		t.Fatalf("spoken_affinity = %v, want lamb biriyani", got)
	}

	fakeRespond(t, f, searchCall, map[string]any{
		"candidates": []map[string]any{
			{"role": "authentic_match", "dish_name": "Hyderabadi Lamb Biriyani", "description": "classic"},
			{"role": "nutritionist_hybrid", "dish_name": "Lamb & Cauliflower Rice", "description": "lighter"},
			{"role": "adjacent_contrast", "dish_name": "Chicken Biriyani", "description": "adjacent"},
		},
	})

	options := fakeRecvText(t, f)
	if !strings.Contains(options, "authentic_match") || !strings.Contains(options, "Hyderabadi Lamb Biriyani") {
		t.Fatalf("options text = %q, want authentic_match dish listed", options)
	}

	fakeSendText(t, f, "The authentic match please — please save it as my palate anchor")
	recordCall := fakeRecvToolCall(t, f, "record_palate_anchor")
	if got := recordCall.Args["dish_name"]; got != "Hyderabadi Lamb Biriyani" {
		t.Fatalf("record dish_name = %v, want Hyderabadi Lamb Biriyani", got)
	}
	if got := recordCall.Args["role"]; got != "authentic_match" {
		t.Fatalf("record role = %v, want authentic_match", got)
	}

	fakeRespond(t, f, recordCall, map[string]any{"recorded": true})
	if text := fakeRecvText(t, f); !strings.Contains(text, "Hyderabadi Lamb Biriyani") {
		t.Fatalf("record ack = %q, want dish name mentioned", text)
	}
}

func TestFakeLiveRemoveAnchorParsesDish(t *testing.T) {
	f := newFakeLiveSession()
	defer f.Close()

	fakeSendText(t, f, "Remove the Stub Dish One anchor")
	call := fakeRecvToolCall(t, f, "remove_palate_anchor")
	if got := call.Args["dish_name"]; got != "Stub Dish One" {
		t.Fatalf("remove dish_name = %v, want Stub Dish One", got)
	}
}

func TestFakeLiveTavilyFlow(t *testing.T) {
	f := newFakeLiveSession()
	defer f.Close()

	fakeSendText(t, f, "What are the health benefits of steamed fish?")
	call := fakeRecvToolCall(t, f, "tavily_search")

	fakeRespond(t, f, call, map[string]any{"answer": "Steamed fish is rich in omega-3."})
	if text := fakeRecvText(t, f); text != "Steamed fish is rich in omega-3." {
		t.Fatalf("tavily reply = %q", text)
	}
}

func TestFakeLiveGenericTextReplies(t *testing.T) {
	f := newFakeLiveSession()
	defer f.Close()

	fakeSendText(t, f, "Hello")
	if text := fakeRecvText(t, f); text == "" {
		t.Fatal("expected a non-empty generic reply")
	}
}

func TestFakeLiveCloseUnblocksReceive(t *testing.T) {
	f := newFakeLiveSession()
	if err := f.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}

	_, err := f.Receive()
	if err == nil {
		t.Fatal("Receive after Close: expected error, got nil")
	}
	if err != context.Canceled {
		t.Fatalf("Receive after Close error = %v, want context.Canceled", err)
	}
}

func TestNewLiveSessionFakeEnv(t *testing.T) {
	t.Setenv(EnvFakeLive, "1")

	ls, err := NewLiveSession(context.Background(), LiveConfig{APIKey: "unused"}, nil)
	if err != nil {
		t.Fatalf("NewLiveSession: %v", err)
	}
	if _, ok := ls.session.(*fakeLiveSession); !ok {
		t.Fatalf("session type = %T, want *fakeLiveSession", ls.session)
	}
}
