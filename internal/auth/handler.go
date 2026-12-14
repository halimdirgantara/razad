package auth

import (
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// Handler exposes auth-related HTTP endpoints.
type Handler struct {
	svc                  *Service
	limiter              *Limiter
	ipLimiter            *Limiter
	registrationOpen     bool
	registrationApproval bool
	registrationLimiter  *Limiter
	inviteToken          string
}

// NewHandler creates an auth HTTP handler. Login attempts are throttled per
// client address and account: five wrong passwords in five minutes.
func NewHandler(svc *Service) *Handler {
	return &Handler{
		svc:                 svc,
		limiter:             NewLimiter(DefaultMaxAttempts, DefaultWindow),
		ipLimiter:           NewLimiter(30, DefaultWindow),
		registrationOpen:    true,
		registrationLimiter: NewLimiter(5, time.Hour),
	}
}

// SetLimiter replaces the throttle, used by tests to keep windows short.
func (h *Handler) SetLimiter(l *Limiter) { h.limiter = l }

// SetIPLimiter replaces the per-IP login throttle.
func (h *Handler) SetIPLimiter(l *Limiter) { h.ipLimiter = l }

// SetRegistrationLimiter replaces the registration throttle.
func (h *Handler) SetRegistrationLimiter(l *Limiter) { h.registrationLimiter = l }

// SetRegistrationOpen controls public signup. A closed instance still allows
// existing accounts; it only refuses this route.
func (h *Handler) SetRegistrationOpen(open bool) { h.registrationOpen = open }

// SetRegistrationApproval creates pending accounts instead of active ones.
func (h *Handler) SetRegistrationApproval(approval bool) { h.registrationApproval = approval }

// SetInviteToken requires a matching invite value when set.
func (h *Handler) SetInviteToken(token string) { h.inviteToken = strings.TrimSpace(token) }

// RegistrationMode interprets RAZAD_REGISTRATION. "approval" requires an
// operator to activate the account; only "open" (or unset) is unrestricted and
// unknown values fail closed.
func RegistrationMode(value string) string {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "", "open":
		return "open"
	case "approval":
		return "approval"
	default:
		return "closed"
	}
}

// RegistrationOpen reports whether signup is allowed at all.
func RegistrationOpen(value string) bool { return RegistrationMode(value) != "closed" }

// kunciLimiter memakai alamat klien, bukan X-Forwarded-For: header itu bisa
// dipalsukan sehingga batasnya justru mudah dilewati.
func kunciLimiter(r *http.Request, email string) string {
	ip, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		ip = r.RemoteAddr
	}
	return strings.ToLower(ip + "|" + email)
}

// Login handles POST /api/v1/auth/login.
func (h *Handler) Login(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "method_not_allowed", "use POST")
		return
	}

	var req LoginRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", "invalid JSON body")
		return
	}

	if req.Email == "" || req.Password == "" {
		writeError(w, http.StatusBadRequest, "validation_error", "email and password are required")
		return
	}

	kunci := kunciLimiter(r, req.Email)
	ip, _, errIP := net.SplitHostPort(r.RemoteAddr)
	if errIP != nil {
		ip = r.RemoteAddr
	}
	kunciIP := "ip|" + strings.ToLower(ip)
	if boleh, tunggu := h.ipLimiter.Allow(kunciIP); !boleh {
		detik := int(tunggu.Seconds())
		if detik < 1 {
			detik = 1
		}
		w.Header().Set("Retry-After", strconv.Itoa(detik))
		writeError(w, http.StatusTooManyRequests, "too_many_attempts",
			fmt.Sprintf("too many failed attempts from this address, try again in %d seconds", detik))
		return
	}
	if boleh, tunggu := h.limiter.Allow(kunci); !boleh {
		detik := int(tunggu.Seconds())
		if detik < 1 {
			detik = 1
		}
		w.Header().Set("Retry-After", strconv.Itoa(detik))
		writeError(w, http.StatusTooManyRequests, "too_many_attempts",
			fmt.Sprintf("too many failed attempts, try again in %d seconds", detik))
		return
	}

	agentStandar := r.UserAgent()
	if len(agentStandar) > 255 {
		agentStandar = agentStandar[:255]
	}
	resp, err := h.svc.Login(req.Email, req.Password, ClientInfo{IP: ip, UserAgent: agentStandar})
	if err != nil {
		if err == ErrAccountPending {
			writeError(w, http.StatusForbidden, "account_pending", "account is waiting for operator approval")
			return
		}
		if err == ErrAccountInactive {
			writeError(w, http.StatusForbidden, "account_inactive", "account is not active")
			return
		}
		h.limiter.Fail(kunci)
		h.ipLimiter.Fail(kunciIP)
		writeError(w, http.StatusUnauthorized, "auth_failed", "invalid email or password")
		return
	}
	h.limiter.Reset(kunci)

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(resp)
}

// PendingUsers handles GET /api/v1/admin/users (operator only).
func (h *Handler) PendingUsers(w http.ResponseWriter, r *http.Request) {
	if !IsOperator(r) {
		writeError(w, http.StatusForbidden, "operator_required", "operator access required")
		return
	}
	if r.Method != http.MethodGet {
		writeError(w, http.StatusMethodNotAllowed, "method_not_allowed", "use GET")
		return
	}
	users, err := h.svc.PendingUsers()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "list_failed", "could not list pending users")
		return
	}
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]any{"users": users})
}

// ReviewUser handles POST /api/v1/admin/users/{id}/approve|reject.
func (h *Handler) ReviewUser(w http.ResponseWriter, r *http.Request) {
	if !IsOperator(r) {
		writeError(w, http.StatusForbidden, "operator_required", "operator access required")
		return
	}
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "method_not_allowed", "use POST")
		return
	}
	path := strings.TrimPrefix(r.URL.Path, "/api/v1/admin/users/")
	parts := strings.Split(strings.Trim(path, "/"), "/")
	if len(parts) != 2 || parts[0] == "" {
		writeError(w, http.StatusBadRequest, "invalid_path", "missing user id or action")
		return
	}
	var err error
	switch parts[1] {
	case "approve":
		err = h.svc.ApproveUser(parts[0])
	case "reject":
		err = h.svc.RejectUser(parts[0])
	default:
		writeError(w, http.StatusNotFound, "not_found", "unknown action")
		return
	}
	if err != nil {
		writeError(w, http.StatusNotFound, "not_found", "user not found")
		return
	}
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]string{"status": parts[1] + "d"})
}

// Logout handles POST /api/v1/auth/logout.
func (h *Handler) Logout(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "method_not_allowed", "use POST")
		return
	}

	token := extractToken(r)
	if token != "" {
		h.svc.Logout(token)
	}

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	json.NewEncoder(w).Encode(map[string]string{"status": "logged_out"})
}

// Me handles GET /api/v1/auth/me.
func (h *Handler) Me(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeError(w, http.StatusMethodNotAllowed, "method_not_allowed", "use GET")
		return
	}

	user := GetUser(r)
	if user == nil {
		writeError(w, http.StatusUnauthorized, "unauthorized", "not authenticated")
		return
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(user)
}

// Register handles POST /api/v1/auth/register.
func (h *Handler) Register(w http.ResponseWriter, r *http.Request) {
	if !h.registrationOpen {
		writeError(w, http.StatusForbidden, "registration_closed", "registration is disabled on this instance")
		return
	}
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "method_not_allowed", "use POST")
		return
	}
	ip, _, _ := net.SplitHostPort(r.RemoteAddr)
	if ip == "" {
		ip = r.RemoteAddr
	}
	key := "register|" + strings.ToLower(ip)
	if allowed, wait := h.registrationLimiter.Allow(key); !allowed {
		w.Header().Set("Retry-After", strconv.Itoa(max(1, int(wait.Seconds()))))
		writeError(w, http.StatusTooManyRequests, "too_many_registrations", "too many registration attempts")
		return
	}
	h.registrationLimiter.Fail(key)

	var req struct {
		Name     string `json:"name"`
		Email    string `json:"email"`
		Password string `json:"password"`
		Invite   string `json:"invite"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", "invalid JSON body")
		return
	}
	if h.inviteToken != "" && req.Invite != h.inviteToken {
		writeError(w, http.StatusForbidden, "invite_required", "a valid invite is required")
		return
	}
	nama := strings.TrimSpace(req.Name)
	if nama == "" {
		nama = req.Email
	}

	status := "active"
	if h.registrationApproval {
		status = "pending"
	}
	user, err := h.svc.RegisterWithStatus(nama, req.Email, req.Password, status)
	if err != nil {
		code := "registration_failed"
		msg := err.Error()
		if err == ErrEmailTaken {
			code = "email_taken"
			msg = "email already registered"
		}
		writeError(w, http.StatusConflict, code, msg)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	if status == "pending" {
		w.WriteHeader(http.StatusAccepted)
		json.NewEncoder(w).Encode(map[string]string{"status": "pending", "message": "waiting for operator approval"})
		return
	}
	w.WriteHeader(http.StatusCreated)
	json.NewEncoder(w).Encode(user)
}

// writeError sends a JSON error response.
func writeError(w http.ResponseWriter, status int, code, message string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(map[string]interface{}{
		"error": map[string]string{
			"code":    code,
			"message": message,
		},
	})
}
