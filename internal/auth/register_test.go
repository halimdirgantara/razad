package auth

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestRegisterHandlerStoresPostedName(t *testing.T) {
	svc := newTestService(t)
	h := NewHandler(svc)

	body := strings.NewReader(`{"name":"  Halim  ","email":"nama@example.com","password":"password123"}`)
	req := httptest.NewRequest(http.MethodPost, "/api/v1/auth/register", body)
	rr := httptest.NewRecorder()

	h.Register(rr, req)

	if rr.Code != http.StatusCreated {
		t.Fatalf("status = %d, body = %s", rr.Code, rr.Body.String())
	}
	user, err := svc.repo.FindByEmail("nama@example.com")
	if err != nil {
		t.Fatalf("FindByEmail: %v", err)
	}
	if user.Name != "Halim" {
		t.Errorf("name = %q, want Halim", user.Name)
	}
}

func TestRegisterHandlerFallsBackToEmail(t *testing.T) {
	svc := newTestService(t)
	h := NewHandler(svc)

	body := strings.NewReader(`{"email":"tanpa-nama@example.com","password":"password123"}`)
	req := httptest.NewRequest(http.MethodPost, "/api/v1/auth/register", body)
	rr := httptest.NewRecorder()

	h.Register(rr, req)

	if rr.Code != http.StatusCreated {
		t.Fatalf("status = %d, body = %s", rr.Code, rr.Body.String())
	}
	user, err := svc.repo.FindByEmail("tanpa-nama@example.com")
	if err != nil {
		t.Fatalf("FindByEmail: %v", err)
	}
	if user.Name != "tanpa-nama@example.com" {
		t.Errorf("name = %q, want the email", user.Name)
	}
}
