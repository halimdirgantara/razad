// Package requestctx provides context helpers for the HTTP layer.
//
// It is the single place where request-scoped values (user id, active
// organization id) are attached and retrieved. Handlers and services should
// use this package instead of reaching into net/http values directly.
package requestctx

import "context"

// Key is a private type used as context key.
type Key string

const (
	UserKey   Key = "user"
	UserIDKey Key = "user_id"
	OrgIDKey  Key = "org_id"
)

// WithUserID stores the authenticated user ID on a request context.
func WithUserID(ctx context.Context, userID string) context.Context {
	return context.WithValue(ctx, UserIDKey, userID)
}

// UserID extracts the authenticated user ID from a context.
func UserID(ctx context.Context) string {
	id, _ := ctx.Value(UserIDKey).(string)
	return id
}

// WithOrgID stores the active organization ID on a request context.
func WithOrgID(ctx context.Context, orgID string) context.Context {
	return context.WithValue(ctx, OrgIDKey, orgID)
}

// OrgID extracts the active organization ID from a context. Returns "" if
// no organization is active (e.g. unauthenticated or cross-org requests).
func OrgID(ctx context.Context) string {
	id, _ := ctx.Value(OrgIDKey).(string)
	return id
}
