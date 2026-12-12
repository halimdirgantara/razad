package auth

import "testing"

func TestSessionsStoreTokenHashes(t *testing.T) {
	svc := newTestService(t)
	if _, err := svc.Register("Hash User", "hash@example.com", "password123"); err != nil {
		t.Fatalf("register: %v", err)
	}
	resp, err := svc.Login("hash@example.com", "password123", ClientInfo{IP: "127.0.0.1"})
	if err != nil {
		t.Fatalf("login: %v", err)
	}

	var stored string
	if err := svc.repo.db.QueryRow(`SELECT token_hash FROM sessions WHERE user_id = ?`, resp.User.ID).Scan(&stored); err != nil {
		t.Fatalf("read stored token: %v", err)
	}
	if stored == resp.Token {
		t.Fatal("the session token must not be stored verbatim")
	}
	if stored != hashToken(resp.Token) {
		t.Fatalf("stored value is not the token digest")
	}
	if _, err := svc.ValidateSession(resp.Token); err != nil {
		t.Fatalf("the raw token must still validate: %v", err)
	}
}
