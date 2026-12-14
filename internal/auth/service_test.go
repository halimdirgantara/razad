package auth

import (
	"database/sql"
	"os"
	"testing"

	_ "github.com/mattn/go-sqlite3"
	"github.com/razad/razad/internal/database"
)

// setupTestDB creates an in-memory SQLite database with the auth schema.
func setupTestDB(t *testing.T) *sql.DB {
	t.Helper()

	tmpFile := "/tmp/razad-auth-test-" + t.Name() + ".db"
	os.Remove(tmpFile)

	db, err := sql.Open("sqlite3", tmpFile)
	if err != nil {
		t.Fatalf("failed to open test db: %v", err)
	}
	t.Cleanup(func() {
		db.Close()
		os.Remove(tmpFile)
	})

	if err := database.Migrate(db); err != nil {
		t.Fatalf("failed to migrate test db: %v", err)
	}

	return db
}

func newTestService(t *testing.T) *Service {
	t.Helper()
	db := setupTestDB(t)
	repo := NewRepository(db)
	return NewService(repo, 60) // 60 minute TTL
}

func TestRegister_Success(t *testing.T) {
	svc := newTestService(t)

	user, err := svc.Register("Test User", "test@example.com", "password123")
	if err != nil {
		t.Fatalf("Register failed: %v", err)
	}

	if user.Name != "Test User" {
		t.Errorf("expected name 'Test User', got %s", user.Name)
	}
	if user.Email != "test@example.com" {
		t.Errorf("expected email 'test@example.com', got %s", user.Email)
	}
	if user.ID == "" {
		t.Error("expected non-empty user ID")
	}
}

func TestRegister_WeakPassword(t *testing.T) {
	svc := newTestService(t)

	_, err := svc.Register("Test", "test@example.com", "short")
	if err != ErrWeakPassword {
		t.Errorf("expected ErrWeakPassword, got %v", err)
	}
}

func TestRegister_DuplicateEmail(t *testing.T) {
	svc := newTestService(t)

	_, err := svc.Register("User 1", "dup@example.com", "password123")
	if err != nil {
		t.Fatalf("first register failed: %v", err)
	}

	_, err = svc.Register("User 2", "dup@example.com", "password456")
	if err != ErrEmailTaken {
		t.Errorf("expected ErrEmailTaken, got %v", err)
	}
}

func TestLogin_Success(t *testing.T) {
	svc := newTestService(t)

	svc.Register("Test User", "login@example.com", "password123")

	resp, err := svc.Login("login@example.com", "password123", ClientInfo{IP: "127.0.0.1", UserAgent: "uji"})
	if err != nil {
		t.Fatalf("Login failed: %v", err)
	}

	if resp.Token == "" {
		t.Error("expected non-empty token")
	}
	if resp.User.Email != "login@example.com" {
		t.Errorf("expected email 'login@example.com', got %s", resp.User.Email)
	}
}

func TestLogin_WrongPassword(t *testing.T) {
	svc := newTestService(t)

	svc.Register("Test User", "wrongpw@example.com", "password123")

	_, err := svc.Login("wrongpw@example.com", "wrongpassword", ClientInfo{IP: "127.0.0.1", UserAgent: "uji"})
	if err != ErrInvalidCredentials {
		t.Errorf("expected ErrInvalidCredentials, got %v", err)
	}
}

func TestLogin_WrongEmail(t *testing.T) {
	svc := newTestService(t)

	_, err := svc.Login("nonexistent@example.com", "password123", ClientInfo{IP: "127.0.0.1", UserAgent: "uji"})
	if err != ErrInvalidCredentials {
		t.Errorf("expected ErrInvalidCredentials, got %v", err)
	}
}

func TestValidateSession_Success(t *testing.T) {
	svc := newTestService(t)

	svc.Register("Session User", "session@example.com", "password123")
	resp, _ := svc.Login("session@example.com", "password123", ClientInfo{IP: "127.0.0.1", UserAgent: "uji"})

	user, err := svc.ValidateSession(resp.Token)
	if err != nil {
		t.Fatalf("ValidateSession failed: %v", err)
	}

	if user.Email != "session@example.com" {
		t.Errorf("expected email 'session@example.com', got %s", user.Email)
	}
}

func TestValidateSession_InvalidToken(t *testing.T) {
	svc := newTestService(t)

	_, err := svc.ValidateSession("nonexistent-token")
	if err != ErrSessionNotFound {
		t.Errorf("expected ErrSessionNotFound, got %v", err)
	}
}

func TestLogout(t *testing.T) {
	svc := newTestService(t)

	svc.Register("Logout User", "logout@example.com", "password123")
	resp, _ := svc.Login("logout@example.com", "password123", ClientInfo{IP: "127.0.0.1", UserAgent: "uji"})

	// Logout should succeed
	if err := svc.Logout(resp.Token); err != nil {
		t.Fatalf("Logout failed: %v", err)
	}

	// Session should be invalid after logout
	_, err := svc.ValidateSession(resp.Token)
	if err != ErrSessionNotFound {
		t.Errorf("expected ErrSessionNotFound after logout, got %v", err)
	}
}

func daftarDanLogin(t *testing.T, svc *Service, email, agent string) string {
	t.Helper()
	if _, err := svc.Register("Uji", email, "password123"); err != nil {
		t.Fatalf("register: %v", err)
	}
	resp, err := svc.Login(email, "password123", ClientInfo{IP: "10.0.0.1", UserAgent: agent})
	if err != nil {
		t.Fatalf("login: %v", err)
	}
	return resp.Token
}

func TestSessionsMencatatPerangkat(t *testing.T) {
	svc := newTestService(t)
	tokenA := daftarDanLogin(t, svc, "perangkat@example.com", "Panel/1.0")
	tokenB, err := svc.Login("perangkat@example.com", "password123", ClientInfo{IP: "10.0.0.2", UserAgent: "Ponsel/2.0"})
	if err != nil {
		t.Fatalf("login kedua: %v", err)
	}

	user, err := svc.repo.FindByEmail("perangkat@example.com")
	if err != nil {
		t.Fatal(err)
	}
	sesi, err := svc.Sessions(user.ID, tokenB.Token)
	if err != nil {
		t.Fatalf("sessions: %v", err)
	}
	if len(sesi) != 2 {
		t.Fatalf("mau 2 sesi, dapat %d", len(sesi))
	}
	if !sesi[0].Current || sesi[0].UserAgent != "Ponsel/2.0" || sesi[0].IP != "10.0.0.2" {
		t.Errorf("sesi terbaru harus yang sedang dipakai: %#v", sesi[0])
	}
	if sesi[1].Current || sesi[1].UserAgent != "Panel/1.0" {
		t.Errorf("sesi lama tidak boleh ditandai current: %#v", sesi[1])
	}

	// Penanda current mengikuti token yang dipakai, bukan urutan.
	sesiA, _ := svc.Sessions(user.ID, tokenA)
	if !sesiA[1].Current || sesiA[0].Current {
		t.Errorf("dengan token lama, sesi lama yang current: %#v", sesiA)
	}

	// Sesi pengguna lain tidak boleh terlihat.
	lain := daftarDanLogin(t, svc, "lain@example.com", "Panel/1.0")
	userLain, _ := svc.repo.FindByEmail("lain@example.com")
	sesiLain, _ := svc.Sessions(userLain.ID, lain)
	if len(sesiLain) != 1 {
		t.Errorf("pengguna lain harus punya 1 sesi, dapat %d", len(sesiLain))
	}
	if err := svc.RevokeSession(userLain.ID, sesi[0].ID, lain); err != ErrSessionNotFound {
		t.Errorf("mencabut sesi milik orang lain harus ErrSessionNotFound, dapat %v", err)
	}
}

func TestChangePasswordMencabutSesiLain(t *testing.T) {
	svc := newTestService(t)
	tokenA := daftarDanLogin(t, svc, "ganti@example.com", "Panel/1.0")
	loginB, _ := svc.Login("ganti@example.com", "password123", ClientInfo{IP: "10.0.0.9"})
	user, _ := svc.repo.FindByEmail("ganti@example.com")

	if err := svc.ChangePassword(user.ID, "salah-total", "passwordbaru", tokenA); err != ErrWrongPassword {
		t.Errorf("kata sandi lama salah: dapat %v", err)
	}
	if err := svc.ChangePassword(user.ID, "password123", "pendek", tokenA); err != ErrWeakPassword {
		t.Errorf("kata sandi baru terlalu pendek: dapat %v", err)
	}
	if err := svc.ChangePassword(user.ID, "password123", "password123", tokenA); err != ErrWeakPassword {
		t.Errorf("kata sandi sama: dapat %v", err)
	}

	if err := svc.ChangePassword(user.ID, "password123", "passwordbaru", tokenA); err != nil {
		t.Fatalf("ganti kata sandi: %v", err)
	}
	if _, err := svc.ValidateSession(tokenA); err != nil {
		t.Errorf("sesi yang mengganti harus tetap hidup: %v", err)
	}
	if _, err := svc.ValidateSession(loginB.Token); err != ErrSessionNotFound {
		t.Errorf("sesi lain harus dicabut: %v", err)
	}
	if _, err := svc.Login("ganti@example.com", "password123", ClientInfo{}); err != ErrInvalidCredentials {
		t.Errorf("kata sandi lama harus ditolak: %v", err)
	}
	if _, err := svc.Login("ganti@example.com", "passwordbaru", ClientInfo{}); err != nil {
		t.Errorf("kata sandi baru harus diterima: %v", err)
	}
}

func TestRevokeSessionMenolakSesiSendiri(t *testing.T) {
	svc := newTestService(t)
	tokenA := daftarDanLogin(t, svc, "cabut@example.com", "Panel/1.0")
	loginB, _ := svc.Login("cabut@example.com", "password123", ClientInfo{})
	user, _ := svc.repo.FindByEmail("cabut@example.com")

	sesi, _ := svc.Sessions(user.ID, tokenA)
	var idSendiri, idLain string
	for _, s := range sesi {
		if s.Current {
			idSendiri = s.ID
		} else {
			idLain = s.ID
		}
	}
	if err := svc.RevokeSession(user.ID, idSendiri, tokenA); err != ErrCurrentSession {
		t.Errorf("mencabut sesi sendiri: dapat %v", err)
	}
	if err := svc.RevokeSession(user.ID, idLain, tokenA); err != nil {
		t.Fatalf("mencabut sesi lain: %v", err)
	}
	if _, err := svc.ValidateSession(loginB.Token); err != ErrSessionNotFound {
		t.Errorf("sesi yang dicabut harus mati: %v", err)
	}
	if err := svc.RevokeSession(user.ID, idLain, tokenA); err != ErrSessionNotFound {
		t.Errorf("mencabut dua kali: dapat %v", err)
	}

	n, err := svc.RevokeOtherSessions(user.ID, tokenA)
	if err != nil || n != 0 {
		t.Errorf("tidak ada sesi lain tersisa: n=%d err=%v", n, err)
	}
}

func TestUpdateProfileNama(t *testing.T) {
	svc := newTestService(t)
	token := daftarDanLogin(t, svc, "profil@example.com", "Panel/1.0")
	user, _ := svc.ValidateSession(token)

	if _, err := svc.UpdateProfile(user.ID, "   "); err != ErrEmptyName {
		t.Errorf("nama kosong: dapat %v", err)
	}
	hasil, err := svc.UpdateProfile(user.ID, "  Halim  ")
	if err != nil {
		t.Fatalf("ubah nama: %v", err)
	}
	if hasil.Name != "Halim" {
		t.Errorf("nama harus dipangkas, dapat %q", hasil.Name)
	}
	if hasil.Email != "profil@example.com" {
		t.Errorf("email tidak boleh berubah, dapat %q", hasil.Email)
	}
}

func TestPendingRegistrationRequiresApproval(t *testing.T) {
	svc := newTestService(t)
	u, err := svc.RegisterWithStatus("Pending", "pending@example.com", "password123", "pending")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Login("pending@example.com", "password123", ClientInfo{}); err != ErrAccountPending {
		t.Fatalf("login err = %v, want ErrAccountPending", err)
	}
	pending, err := svc.PendingUsers()
	if err != nil || len(pending) != 1 || pending[0].ID != u.ID {
		t.Fatalf("pending = %+v %v", pending, err)
	}
	if err := svc.ApproveUser(u.ID); err != nil {
		t.Fatal(err)
	}
	resp, err := svc.Login("pending@example.com", "password123", ClientInfo{})
	if err != nil {
		t.Fatalf("approved login: %v", err)
	}
	if err := svc.RejectUser(u.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Login("pending@example.com", "password123", ClientInfo{}); err != ErrAccountInactive {
		t.Fatalf("rejected login err = %v, want ErrAccountInactive", err)
	}
	if _, err := svc.ValidateSession(resp.Token); err != ErrSessionNotFound {
		t.Fatalf("old token err = %v, want ErrSessionNotFound", err)
	}
}
