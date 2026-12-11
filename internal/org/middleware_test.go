package org

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/razad/razad/internal/requestctx"
)

type fakeLookup struct {
	orgs    []Organization
	members map[string]bool
}

func (f *fakeLookup) List(userID string) ([]Organization, error) { return f.orgs, nil }

func (f *fakeLookup) IsMember(orgID, userID string) (bool, error) {
	return f.members[orgID+"/"+userID], nil
}

// jalankan menembak satu request lewat middleware dan mengembalikan org id
// yang terpasang di context, apa adanya (boleh kosong).
func jalankan(t *testing.T, lookup OrgLookup, userID, header string) string {
	t.Helper()
	var dapat string
	h := Middleware(lookup)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		dapat = requestctx.OrgID(r.Context())
	}))
	req := httptest.NewRequest(http.MethodGet, "/api/v1/projects", nil)
	if userID != "" {
		req = req.WithContext(requestctx.WithUserID(req.Context(), userID))
	}
	if header != "" {
		req.Header.Set(HeaderOrgID, header)
	}
	h.ServeHTTP(httptest.NewRecorder(), req)
	return dapat
}

func TestMiddlewarePakaiHeaderBilaAnggota(t *testing.T) {
	lookup := &fakeLookup{
		orgs:    []Organization{{ID: "org-awal"}},
		members: map[string]bool{"org-lain/u-1": true},
	}
	if got := jalankan(t, lookup, "u-1", "org-lain"); got != "org-lain" {
		t.Errorf("org id: %q, mau %q", got, "org-lain")
	}
}

func TestMiddlewareAbaikanHeaderBukanAnggota(t *testing.T) {
	lookup := &fakeLookup{
		orgs:    []Organization{{ID: "org-awal"}},
		members: map[string]bool{},
	}
	if got := jalankan(t, lookup, "u-1", "org-orang-lain"); got != "org-awal" {
		t.Errorf("org id: %q, mau fallback %q", got, "org-awal")
	}
}

func TestMiddlewareFallbackKeOrganisasiPertama(t *testing.T) {
	lookup := &fakeLookup{orgs: []Organization{{ID: "org-awal"}, {ID: "org-kedua"}}}
	if got := jalankan(t, lookup, "u-1", ""); got != "org-awal" {
		t.Errorf("org id: %q, mau %q", got, "org-awal")
	}
}

func TestMiddlewareTanpaOrganisasi(t *testing.T) {
	lookup := &fakeLookup{}
	if got := jalankan(t, lookup, "u-1", ""); got != "" {
		t.Errorf("org id: %q, mau kosong", got)
	}
}

func TestMiddlewareTanpaPengguna(t *testing.T) {
	lookup := &fakeLookup{orgs: []Organization{{ID: "org-awal"}}}
	if got := jalankan(t, lookup, "", ""); got != "" {
		t.Errorf("org id: %q, mau kosong", got)
	}
}
