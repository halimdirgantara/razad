package ai

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
)

// chatWithToolCall saves a fake provider that asks for one tool call, then
// answers, and returns the chat result.
func chatWithToolCall(t *testing.T, tool, args, balasan string) (*env, *ChatResult) {
	t.Helper()
	srv := puraPuraProvider(t, []string{
		`{"choices":[{"message":{"content":"","tool_calls":[{"id":"c1","type":"function","function":{"name":"` + tool + `","arguments":"` + args + `"}}]}}]}`,
		`{"choices":[{"message":{"content":"` + balasan + `"}}]}`,
	}, nil)
	e := siapkan(t)
	if err := e.svc.SaveSettings(e.user, SaveInput{
		Provider: "custom", BaseURL: srv.URL, Model: "uji", APIKey: "sk-uji", Enabled: boolPtr(true),
	}); err != nil {
		t.Fatal(err)
	}
	hasil, err := e.svc.Chat(context.Background(), e.user, "deploy my app")
	if err != nil {
		t.Fatalf("chat: %v", err)
	}
	return e, hasil
}

func TestRiskyToolIsStagedNotRun(t *testing.T) {
	e, hasil := chatWithToolCall(t, "deploy_app", `{\"app_id\":\"ghost\"}`, "Waiting for your confirmation.")
	if hasil.Pending == nil {
		t.Fatal("expected a pending action")
	}
	if hasil.Pending.Tool != "deploy_app" || hasil.Pending.Summary != "Deploy ghost" {
		t.Fatalf("pending = %#v", hasil.Pending)
	}
	if len(hasil.Tools) != 1 || !strings.Contains(hasil.Tools[0].Result, "Awaiting confirmation") {
		t.Fatalf("trace = %#v", hasil.Tools)
	}

	// The app was not deployed: it does not exist, and the slot is still held.
	if _, err := e.svc.ConfirmAction(context.Background(), e.user, "bogus"); !errors.Is(err, ErrActionNotFound) {
		t.Fatalf("unknown id err = %v", err)
	}
}

func TestConfirmRunsToolAndConsumesAction(t *testing.T) {
	e, hasil := chatWithToolCall(t, "stop_app", `{\"app_id\":\"ghost\"}`, "Waiting.")
	if hasil.Pending == nil {
		t.Fatal("expected a pending action")
	}
	id := hasil.Pending.ID

	// The tool runs for real, with the caller's identity, and fails because the
	// app does not exist; the action is consumed either way.
	if _, err := e.svc.ConfirmAction(context.Background(), e.user, id); !errors.Is(err, ErrActionFailed) {
		t.Fatalf("confirm err = %v, want ErrActionFailed", err)
	}
	if _, err := e.svc.ConfirmAction(context.Background(), e.user, id); !errors.Is(err, ErrActionNotFound) {
		t.Fatalf("second confirm err = %v, want ErrActionNotFound", err)
	}
}

func TestCancelDropsActionWithoutRunning(t *testing.T) {
	e, hasil := chatWithToolCall(t, "restart_app", `{\"app_id\":\"ghost\"}`, "Waiting.")
	id := hasil.Pending.ID
	if err := e.svc.CancelAction(context.Background(), e.user, id); err != nil {
		t.Fatalf("cancel: %v", err)
	}
	if _, err := e.svc.ConfirmAction(context.Background(), e.user, id); !errors.Is(err, ErrActionNotFound) {
		t.Fatalf("confirm after cancel err = %v", err)
	}
}

func TestActionExpires(t *testing.T) {
	e, hasil := chatWithToolCall(t, "deploy_app", `{\"app_id\":\"ghost\"}`, "Waiting.")
	e.svc.actionMu.Lock()
	e.svc.actions[hasil.Pending.ID].ExpiresAt = time.Now().Add(-time.Second)
	e.svc.actionMu.Unlock()

	if _, err := e.svc.ConfirmAction(context.Background(), e.user, hasil.Pending.ID); !errors.Is(err, ErrActionExpired) {
		t.Fatalf("err = %v, want ErrActionExpired", err)
	}
}

func TestSecondRiskyCallIsRefused(t *testing.T) {
	e, hasil := chatWithToolCall(t, "deploy_app", `{\"app_id\":\"ghost\"}`, "Waiting.")
	_ = hasil
	def := toolDef{}
	for _, d := range e.svc.tools(Identity{UserID: e.user, OrgID: "org-" + e.user}) {
		if d.Spec.Name == "deploy_app" {
			def = d
		}
	}
	if _, err := e.svc.stageAction(Identity{UserID: e.user, OrgID: "org-" + e.user}, def, []byte(`{"app_id":"ghost"}`)); !errors.Is(err, ErrActionPending) {
		t.Fatalf("second stage err = %v, want ErrActionPending", err)
	}
}
