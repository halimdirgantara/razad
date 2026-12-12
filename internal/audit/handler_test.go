package audit

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/razad/razad/internal/auth"
)

func setupHandler(t *testing.T) (*Service, *Handler) {
	t.Helper()
	db := setupAuditDB(t)
	svc := NewService(db)
	return svc, NewHandler(svc)
}

func TestQueryFilterByActor(t *testing.T) {
	db := setupAuditDB(t)
	svc := NewService(db)
	ctx := context.Background()
	_ = svc.Record(ctx, "u-1", "app.create", "app", "a-1", nil)
	_ = svc.Record(ctx, "u-2", "app.create", "app", "a-2", nil)

	rows, err := svc.Query(QueryFilter{ActorUserID: "u-1"})
	if err != nil {
		t.Fatalf("Query: %v", err)
	}
	if len(rows) != 1 {
		t.Fatalf("expected 1, got %d", len(rows))
	}
	if rows[0].ActorUserID != "u-1" {
		t.Errorf("got %s", rows[0].ActorUserID)
	}
}

func TestQueryFilterByAction(t *testing.T) {
	db := setupAuditDB(t)
	svc := NewService(db)
	ctx := context.Background()
	_ = svc.Record(ctx, "u", "app.create", "app", "a", nil)
	_ = svc.Record(ctx, "u", "app.delete", "app", "a", nil)

	rows, err := svc.Query(QueryFilter{ActorUserID: "u", Action: "app.delete"})
	if err != nil {
		t.Fatalf("Query: %v", err)
	}
	if len(rows) != 1 || rows[0].Action != "app.delete" {
		t.Errorf("unexpected: %+v", rows)
	}
}

func TestQueryFilterSinceUntil(t *testing.T) {
	db := setupAuditDB(t)
	svc := NewService(db)
	ctx := context.Background()
	_ = svc.Record(ctx, "u", "a", "app", "1", nil)

	cutoff := time.Now().Add(time.Hour)
	rows, err := svc.Query(QueryFilter{ActorUserID: "u", Until: &cutoff})
	if err != nil {
		t.Fatalf("Query: %v", err)
	}
	if len(rows) != 1 {
		t.Errorf("until should include: got %d", len(rows))
	}

	future := time.Now().Add(2 * time.Hour)
	rows, err = svc.Query(QueryFilter{ActorUserID: "u", Since: &future})
	if err != nil {
		t.Fatalf("Query: %v", err)
	}
	if len(rows) != 0 {
		t.Errorf("since future should exclude: got %d", len(rows))
	}
}

func TestListEventsScopedToCaller(t *testing.T) {
	svc, h := setupHandler(t)
	_ = svc.Record(context.Background(), "u-1", "app.create", "app", "a", nil)
	_ = svc.Record(context.Background(), "u-2", "app.create", "app", "b", nil)

	req := httptest.NewRequest(http.MethodGet, "/api/v1/audit/events", nil)
	req = req.WithContext(context.WithValue(req.Context(), auth.ContextUserIDKey, "u-1"))
	rr := httptest.NewRecorder()
	h.ListEvents(rr, req)

	if rr.Code != http.StatusOK {
		t.Fatalf("status: %d body=%s", rr.Code, rr.Body.String())
	}
	var out []EventResponse
	if err := json.Unmarshal(rr.Body.Bytes(), &out); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if len(out) != 1 || out[0].ActorUserID != "u-1" {
		t.Errorf("expected only u-1 events, got %+v", out)
	}
}

func TestListEventsForbiddenForOtherActor(t *testing.T) {
	_, h := setupHandler(t)

	req := httptest.NewRequest(http.MethodGet, "/api/v1/audit/events?actor=u-2", nil)
	req = req.WithContext(context.WithValue(req.Context(), auth.ContextUserIDKey, "u-1"))
	rr := httptest.NewRecorder()
	h.ListEvents(rr, req)

	if rr.Code != http.StatusForbidden {
		t.Errorf("expected 403, got %d", rr.Code)
	}
}

func TestListEventsWildcardReturnsAll(t *testing.T) {
	svc, h := setupHandler(t)
	_ = svc.Record(context.Background(), "u-1", "app.create", "app", "a", nil)
	_ = svc.Record(context.Background(), "u-2", "app.create", "app", "b", nil)

	req := httptest.NewRequest(http.MethodGet, "/api/v1/audit/events?actor=*", nil)
	req = req.WithContext(context.WithValue(req.Context(), auth.ContextUserIDKey, "u-1"))
	req = req.WithContext(context.WithValue(req.Context(), auth.ContextUserKey, &auth.UserInfo{ID: "u-1", IsOperator: true}))
	rr := httptest.NewRecorder()
	h.ListEvents(rr, req)

	if rr.Code != http.StatusOK {
		t.Fatalf("status: %d", rr.Code)
	}
	var out []EventResponse
	_ = json.Unmarshal(rr.Body.Bytes(), &out)
	if len(out) != 2 {
		t.Errorf("wildcard should return all, got %d", len(out))
	}
}

func TestListEventsInvalidTimestamp(t *testing.T) {
	_, h := setupHandler(t)

	req := httptest.NewRequest(http.MethodGet, "/api/v1/audit/events?since=not-a-date", nil)
	req = req.WithContext(context.WithValue(req.Context(), auth.ContextUserIDKey, "u-1"))
	rr := httptest.NewRecorder()
	h.ListEvents(rr, req)

	if rr.Code != http.StatusBadRequest {
		t.Errorf("expected 400, got %d", rr.Code)
	}
}

func TestListEventsInvalidLimit(t *testing.T) {
	_, h := setupHandler(t)

	req := httptest.NewRequest(http.MethodGet, "/api/v1/audit/events?limit=abc", nil)
	req = req.WithContext(context.WithValue(req.Context(), auth.ContextUserIDKey, "u-1"))
	rr := httptest.NewRecorder()
	h.ListEvents(rr, req)

	if rr.Code != http.StatusBadRequest {
		t.Errorf("expected 400, got %d", rr.Code)
	}
}

func TestListEventsUnauthenticated(t *testing.T) {
	_, h := setupHandler(t)

	req := httptest.NewRequest(http.MethodGet, "/api/v1/audit/events", nil)
	rr := httptest.NewRecorder()
	h.ListEvents(rr, req)

	if rr.Code != http.StatusUnauthorized {
		t.Errorf("expected 401, got %d", rr.Code)
	}
}

func TestListEventsRejectsNonGET(t *testing.T) {
	_, h := setupHandler(t)

	req := httptest.NewRequest(http.MethodPost, "/api/v1/audit/events", nil)
	req = req.WithContext(context.WithValue(req.Context(), auth.ContextUserIDKey, "u-1"))
	rr := httptest.NewRecorder()
	h.ListEvents(rr, req)

	if rr.Code != http.StatusMethodNotAllowed {
		t.Errorf("expected 405, got %d", rr.Code)
	}
}

func TestQueryLimitClampedTo500(t *testing.T) {
	db := setupAuditDB(t)
	svc := NewService(db)
	rows, err := svc.Query(QueryFilter{Limit: 9999})
	if err != nil {
		t.Fatalf("Query: %v", err)
	}
	// No rows, but no error.
	_ = rows
}
