package org

import (
	"testing"
)

func seedUser(t *testing.T, svc *Service, id, name, email string) {
	t.Helper()
	if _, err := svc.repo.db.Exec(
		`INSERT INTO users (id, name, email, password_hash) VALUES (?, ?, ?, 'hash')`,
		id, name, email,
	); err != nil {
		t.Fatalf("seed user %s: %v", email, err)
	}
}

// newMemberTestService creates an org owned by alice with bob and carol as
// known accounts that are not members yet.
func newMemberTestService(t *testing.T) (*Service, *Organization) {
	t.Helper()
	svc := newTestService(t)
	seedUser(t, svc, "user-alice", "Alice", "alice@example.com")
	seedUser(t, svc, "user-bob", "Bob", "bob@example.com")
	seedUser(t, svc, "user-carol", "Carol", "carol@example.com")

	orgObj, err := svc.Create("Members Org", "members-org", "user-alice")
	if err != nil {
		t.Fatalf("Create org: %v", err)
	}
	return svc, orgObj
}

func TestAddMemberByEmail(t *testing.T) {
	svc, orgObj := newMemberTestService(t)

	member, err := svc.AddMemberByEmail(orgObj.ID, "user-alice", " Bob@Example.com ", "")
	if err != nil {
		t.Fatalf("AddMemberByEmail: %v", err)
	}
	if member.UserID != "user-bob" || member.Role != RoleMember {
		t.Fatalf("unexpected member: %+v", member)
	}

	members, err := svc.Members(orgObj.ID, "user-bob")
	if err != nil {
		t.Fatalf("Members: %v", err)
	}
	if len(members) != 2 {
		t.Fatalf("expected 2 members, got %d", len(members))
	}
	if members[0].Email != "alice@example.com" || members[1].Email != "bob@example.com" {
		t.Fatalf("unexpected member order/content: %+v", members)
	}

	if _, err := svc.AddMemberByEmail(orgObj.ID, "user-alice", "bob@example.com", "member"); err != ErrAlreadyMember {
		t.Errorf("duplicate add err = %v, want ErrAlreadyMember", err)
	}
	if _, err := svc.AddMemberByEmail(orgObj.ID, "user-alice", "nobody@example.com", "member"); err != ErrUserNotFound {
		t.Errorf("unknown email err = %v, want ErrUserNotFound", err)
	}
	if _, err := svc.AddMemberByEmail(orgObj.ID, "user-alice", "carol@example.com", "superuser"); err != ErrInvalidRole {
		t.Errorf("invalid role err = %v, want ErrInvalidRole", err)
	}
}

func TestMemberManagementRequiresAdmin(t *testing.T) {
	svc, orgObj := newMemberTestService(t)
	if _, err := svc.AddMemberByEmail(orgObj.ID, "user-alice", "bob@example.com", "member"); err != nil {
		t.Fatalf("add bob: %v", err)
	}

	if _, err := svc.AddMemberByEmail(orgObj.ID, "user-bob", "carol@example.com", "member"); err != ErrForbidden {
		t.Errorf("member add err = %v, want ErrForbidden", err)
	}
	if err := svc.RemoveMemberByID(orgObj.ID, "user-bob", "user-alice"); err != ErrForbidden {
		t.Errorf("member remove err = %v, want ErrForbidden", err)
	}
	if err := svc.UpdateMemberRole(orgObj.ID, "user-bob", "user-alice", "member"); err != ErrForbidden {
		t.Errorf("member role err = %v, want ErrForbidden", err)
	}
	if _, err := svc.Members(orgObj.ID, "user-carol"); err != ErrNotFound {
		t.Errorf("outsider list err = %v, want ErrNotFound", err)
	}
}

func TestUpdateMemberRoleAndOwnerGuard(t *testing.T) {
	svc, orgObj := newMemberTestService(t)
	if _, err := svc.AddMemberByEmail(orgObj.ID, "user-alice", "bob@example.com", "member"); err != nil {
		t.Fatalf("add bob: %v", err)
	}

	if err := svc.UpdateMemberRole(orgObj.ID, "user-alice", "user-bob", "admin"); err != nil {
		t.Fatalf("promote bob: %v", err)
	}
	if err := svc.UpdateMemberRole(orgObj.ID, "user-bob", "user-alice", "member"); err != ErrOwnerProtected {
		t.Errorf("demote owner err = %v, want ErrOwnerProtected", err)
	}
	if err := svc.UpdateMemberRole(orgObj.ID, "user-bob", "user-bob", "owner"); err != ErrInvalidRole {
		t.Errorf("invalid role err = %v, want ErrInvalidRole", err)
	}

	members, err := svc.Members(orgObj.ID, "user-alice")
	if err != nil {
		t.Fatalf("Members: %v", err)
	}
	roles := map[string]string{}
	for _, m := range members {
		roles[m.UserID] = m.Role
	}
	if roles["user-bob"] != "admin" || roles["user-alice"] != "admin" {
		t.Fatalf("unexpected roles: %v", roles)
	}
}

func TestRemoveMember(t *testing.T) {
	svc, orgObj := newMemberTestService(t)
	if _, err := svc.AddMemberByEmail(orgObj.ID, "user-alice", "bob@example.com", "member"); err != nil {
		t.Fatalf("add bob: %v", err)
	}

	if err := svc.RemoveMemberByID(orgObj.ID, "user-alice", "user-alice"); err != ErrOwnerProtected {
		t.Errorf("remove owner err = %v, want ErrOwnerProtected", err)
	}
	if err := svc.RemoveMemberByID(orgObj.ID, "user-alice", "user-bob"); err != nil {
		t.Fatalf("remove bob: %v", err)
	}
	if err := svc.RemoveMemberByID(orgObj.ID, "user-alice", "user-bob"); err != ErrNotFound {
		t.Errorf("remove twice err = %v, want ErrNotFound", err)
	}
	if _, err := svc.Members(orgObj.ID, "user-bob"); err != ErrNotFound {
		t.Errorf("removed member access err = %v, want ErrNotFound", err)
	}
}
