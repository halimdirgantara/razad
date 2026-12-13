package ai

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
)

func toolByName(t *testing.T, svc *Service, id Identity, name string) toolDef {
	t.Helper()
	for _, d := range svc.tools(id) {
		if d.Spec.Name == name {
			return d
		}
	}
	t.Fatalf("tool %q not offered", name)
	return toolDef{}
}

func TestMemberDoesNotSeeOperatorTools(t *testing.T) {
	svc := &Service{}
	for _, d := range svc.tools(Identity{UserID: "u1", OrgID: "org-u1"}) {
		if d.OperatorOnly {
			t.Fatalf("member was offered operator tool %q", d.Spec.Name)
		}
	}
	op := svc.tools(Identity{UserID: "u1", OrgID: "org-u1", Operator: true})
	found := false
	for _, d := range op {
		if d.Spec.Name == "list_jobs" {
			found = true
		}
	}
	if !found {
		t.Fatal("operator lost list_jobs")
	}
}

func TestRunJobIsRiskyAndOperatorOnly(t *testing.T) {
	svc := &Service{}
	job := toolByName(t, svc, Identity{UserID: "u1", OrgID: "org-u1", Operator: true}, "run_job")
	if !job.Risky || !job.OperatorOnly {
		t.Fatalf("run_job must be risky and operator-only: %+v", job)
	}
}

func TestChatStoresHistory(t *testing.T) {
	e := siapkan(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"choices":[{"message":{"content":"Halo juga."}}]}`)
	}))
	defer srv.Close()
	if err := e.svc.SaveSettings(e.user, SaveInput{Provider: "custom", BaseURL: srv.URL, Model: "uji", APIKey: "k", Enabled: boolPtr(true)}); err != nil {
		t.Fatal(err)
	}
	ctx := t.Context()
	if _, err := e.svc.Chat(ctx, e.user, "halo"); err != nil {
		t.Fatalf("chat: %v", err)
	}
	turns, err := e.svc.History(e.user, "org-"+e.user, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(turns) != 2 || turns[0].Role != "user" || turns[1].Role != "assistant" {
		t.Fatalf("history not recorded: %+v", turns)
	}
	if turns[1].Text != "Halo juga." {
		t.Fatalf("assistant text not stored: %q", turns[1].Text)
	}
	if err := e.svc.ClearHistory(e.user, "org-"+e.user); err != nil {
		t.Fatal(err)
	}
	if turns, _ := e.svc.History(e.user, "org-"+e.user, 10); len(turns) != 0 {
		t.Fatalf("history not cleared: %+v", turns)
	}
}
