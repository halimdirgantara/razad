package ai

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestHandlerActionConfirmAndCancel(t *testing.T) {
	e := siapkan(t)
	h := NewHandler(e.svc)

	var deploy toolDef
	var stop toolDef
	for _, d := range e.svc.tools(Identity{UserID: e.user, OrgID: "org-" + e.user}) {
		switch d.Spec.Name {
		case "deploy_app":
			deploy = d
		case "stop_app":
			stop = d
		}
	}

	// Deploy is async: confirm accepts it, the pipeline runs in the background.
	act, err := e.svc.stageAction(Identity{UserID: e.user, OrgID: "org-" + e.user}, deploy, []byte(`{"app_id":"ghost"}`))
	if err != nil {
		t.Fatalf("stage deploy: %v", err)
	}
	rec := httptest.NewRecorder()
	h.Action(rec, mintaAI(http.MethodPost, "/api/v1/ai/actions/"+act.ID+"/confirm", "", e.user))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "Started in the background") {
		t.Fatalf("confirm status = %d, body = %s", rec.Code, rec.Body.String())
	}

	// A handled action cannot be confirmed twice.
	rec = httptest.NewRecorder()
	h.Action(rec, mintaAI(http.MethodPost, "/api/v1/ai/actions/"+act.ID+"/confirm", "", e.user))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("second confirm status = %d, want 404", rec.Code)
	}

	// Cancel answers 204 and drops the action.
	act2, err := e.svc.stageAction(Identity{UserID: e.user, OrgID: "org-" + e.user}, stop, []byte(`{"app_id":"ghost"}`))
	if err != nil {
		t.Fatalf("stage stop: %v", err)
	}
	rec = httptest.NewRecorder()
	h.Action(rec, mintaAI(http.MethodPost, "/api/v1/ai/actions/"+act2.ID+"/cancel", "", e.user))
	if rec.Code != http.StatusNoContent {
		t.Fatalf("cancel status = %d, body = %s", rec.Code, rec.Body.String())
	}
	rec = httptest.NewRecorder()
	h.Action(rec, mintaAI(http.MethodPost, "/api/v1/ai/actions/"+act2.ID+"/confirm", "", e.user))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("confirm after cancel = %d, want 404", rec.Code)
	}

	// Another user cannot confirm someone else's action.
	act3, err := e.svc.stageAction(Identity{UserID: e.user, OrgID: "org-" + e.user}, deploy, []byte(`{"app_id":"ghost"}`))
	if err != nil {
		t.Fatalf("stage third: %v", err)
	}
	rec = httptest.NewRecorder()
	h.Action(rec, mintaAI(http.MethodPost, "/api/v1/ai/actions/"+act3.ID+"/confirm", "", "someone-else"))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("foreign confirm = %d, want 404", rec.Code)
	}
}
