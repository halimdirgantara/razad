package org

import (
	"net/http"

	"github.com/razad/razad/internal/requestctx"
)

// OrgLookup is the slice of the org repository the middleware needs.
type OrgLookup interface {
	List(userID string) ([]Organization, error)
	IsMember(orgID, userID string) (bool, error)
}

// HeaderOrgID is the request header that selects the active organization.
const HeaderOrgID = "X-Org-Id"

// Middleware attaches the active organization to the request context so
// handlers can scope their queries without each one re-deriving it.
//
// Order of resolution:
//  1. X-Org-Id header, if the user really belongs to that organization.
//  2. The user's first organization, so a freshly registered account works
//     without an explicit switch.
//
// Requests without a resolvable organization keep an empty org id; handlers
// answer with their own "missing_org" error instead of this middleware
// guessing on their behalf.
func Middleware(lookup OrgLookup) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			userID := requestctx.UserID(r.Context())
			if userID == "" {
				next.ServeHTTP(w, r)
				return
			}

			orgID := ""
			if dari := r.Header.Get(HeaderOrgID); dari != "" {
				if anggota, err := lookup.IsMember(dari, userID); err == nil && anggota {
					orgID = dari
				}
			}
			if orgID == "" {
				if daftar, err := lookup.List(userID); err == nil && len(daftar) > 0 {
					orgID = daftar[0].ID
				}
			}

			if orgID != "" {
				r = r.WithContext(requestctx.WithOrgID(r.Context(), orgID))
			}
			next.ServeHTTP(w, r)
		})
	}
}
