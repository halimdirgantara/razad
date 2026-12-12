package domains

import (
	"context"
	"errors"
	"testing"
)

func TestCrossOrgItemAccessIsNotFound(t *testing.T) {
	db := setupTestDB(t)
	svc := NewService(NewRepository(db))

	ctx := context.Background()
	d, err := svc.Create(ctx, testUserID, testOrgID, "cross.example.com", 3000, false)
	if err != nil {
		t.Fatalf("create: %v", err)
	}

	otherOrg := "org-dom-2"
	otherUser := "user-dom-2"
	if _, err := db.Exec(`INSERT INTO organizations (id, name, slug, owner_user_id) VALUES (?, 'Other', 'other-dom', ?)`, otherOrg, otherUser); err != nil {
		t.Fatalf("seed org: %v", err)
	}
	if _, err := db.Exec(`INSERT INTO organization_members (id, organization_id, user_id, role) VALUES ('member-dom-2', ?, ?, 'admin')`, otherOrg, otherUser); err != nil {
		t.Fatalf("seed member: %v", err)
	}

	if _, err := svc.Get(otherUser, otherOrg, d.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("foreign Get must be not found, got %v", err)
	}
	if _, err := svc.Update(ctx, otherUser, otherOrg, d.ID, nil, nil); !errors.Is(err, ErrNotFound) {
		t.Fatalf("foreign Update must be not found, got %v", err)
	}
	if err := svc.Delete(ctx, otherUser, otherOrg, d.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("foreign Delete must be not found, got %v", err)
	}
	if _, err := svc.Get(testUserID, testOrgID, d.ID); err != nil {
		t.Fatalf("owner must still read the domain: %v", err)
	}
}
