// Package websocket provides a real-time event hub for streaming logs
// and metrics to connected browser clients.
package websocket

import (
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	gws "github.com/gorilla/websocket"

	"github.com/razad/razad/internal/auth"
	"github.com/razad/razad/internal/requestctx"
)

// SessionValidator re-checks a bearer token while a socket is open.
type SessionValidator interface {
	ValidateSession(token string) (*auth.UserInfo, error)
}

// AppAuthorizer reports whether a user may subscribe to an app's stream.
type AppAuthorizer interface {
	AppVisibleToUser(userID, appID string) (bool, error)
}

// asalDiizinkan rejects cross-site WebSocket handshakes. Same-host requests and
// clients without an Origin header (curl, tests) pass; anything else must be
// listed in allowedOrigins, which is how a dev panel on another port works.
func asalDiizinkan(r *http.Request, allowedOrigins []string) bool {
	origin := r.Header.Get("Origin")
	if origin == "" {
		return true
	}
	for _, izin := range allowedOrigins {
		if strings.EqualFold(strings.TrimRight(izin, "/"), strings.TrimRight(origin, "/")) {
			return true
		}
	}
	u, err := url.Parse(origin)
	if err != nil {
		return false
	}
	skema := "http"
	if r.TLS != nil {
		skema = "https"
	}
	if maju := r.Header.Get("X-Forwarded-Proto"); maju != "" {
		skema = strings.ToLower(maju)
	}
	return strings.EqualFold(u.Host, r.Host) && strings.EqualFold(u.Scheme, skema)
}

func newUpgrader(allowedOrigins []string) gws.Upgrader {
	return gws.Upgrader{
		ReadBufferSize:  1024,
		WriteBufferSize: 1024,
		CheckOrigin:     func(r *http.Request) bool { return asalDiizinkan(r, allowedOrigins) },
		Error: func(w http.ResponseWriter, r *http.Request, status int, reason error) {
			http.Error(w, reason.Error(), status)
		},
	}
}

// Message is a generic WebSocket message.
type Message struct {
	Type    string      `json:"type"`
	Payload interface{} `json:"payload"`
}

// Client represents a single WebSocket connection.
type Client struct {
	hub   *Hub
	conn  *gws.Conn
	send  chan []byte
	appID string // empty = operator feed
	user  string
	token string
	done  chan struct{}
}

// Hub manages all active WebSocket connections and message routing.
type Hub struct {
	mu       sync.RWMutex
	clients  map[*Client]bool
	upgrader gws.Upgrader
	sessions SessionValidator
	apps     AppAuthorizer
}

// SetAuthorization wires session revalidation and app subscription checks.
func (h *Hub) SetAuthorization(s SessionValidator, a AppAuthorizer) {
	h.sessions = s
	h.apps = a
}

// NewHub creates a new WebSocket hub. Requests from another origin are only
// accepted when that origin is listed.
func NewHub(allowedOrigins ...string) *Hub {
	return &Hub{
		clients:  make(map[*Client]bool),
		upgrader: newUpgrader(allowedOrigins),
	}
}

// HandleConnection upgrades an HTTP connection to WebSocket.
func (h *Hub) HandleConnection(w http.ResponseWriter, r *http.Request) {
	hasHijacker := false
	if _, ok := w.(http.Hijacker); ok {
		hasHijacker = true
	}
	slog.Debug("websocket: handler entry", "path", r.URL.Path, "writer", fmt.Sprintf("%T", w), "hijacker", hasHijacker)

	appID := r.URL.Query().Get("app")
	userID := requestctx.UserID(r.Context())
	token := requestctx.Token(r.Context())
	if appID == "" && !auth.IsOperator(r) {
		http.Error(w, "the all-apps stream is operator-only", http.StatusForbidden)
		return
	}
	if appID != "" && h.apps != nil {
		ok, err := h.apps.AppVisibleToUser(userID, appID)
		if err != nil || !ok {
			http.Error(w, "app not found", http.StatusNotFound)
			return
		}
	}

	conn, err := h.upgrader.Upgrade(w, r, nil)
	if err != nil {
		slog.Warn("websocket: upgrade failed", "error", err)
		http.Error(w, "websocket upgrade failed: "+err.Error(), http.StatusInternalServerError)
		return
	}

	client := &Client{
		hub:   h,
		conn:  conn,
		send:  make(chan []byte, 256),
		appID: appID,
		user:  userID,
		token: token,
		done:  make(chan struct{}),
	}

	h.mu.Lock()
	h.clients[client] = true
	h.mu.Unlock()

	slog.Debug("websocket: client connected", "app", appID)

	go client.writePump()
	go client.readPump()
}

// Broadcast sends a message to all connected clients.
func (h *Hub) Broadcast(msg Message) {
	data, err := json.Marshal(msg)
	if err != nil {
		return
	}

	h.mu.RLock()
	defer h.mu.RUnlock()

	for client := range h.clients {
		select {
		case client.send <- data:
		default:
			// Client's send buffer is full — skip
		}
	}
}

// BroadcastToApp sends a message to clients subscribed to a specific app.
func (h *Hub) BroadcastToApp(appID string, msg Message) {
	data, err := json.Marshal(msg)
	if err != nil {
		return
	}

	h.mu.RLock()
	defer h.mu.RUnlock()

	for client := range h.clients {
		if client.appID != "" && client.appID != appID {
			continue
		}
		select {
		case client.send <- data:
		default:
		}
	}
}

// ClientCount returns the number of connected clients.
func (h *Hub) ClientCount() int {
	h.mu.RLock()
	defer h.mu.RUnlock()
	return len(h.clients)
}

// removeClient unregisters a client from the hub.
func (h *Hub) removeClient(client *Client) {
	h.mu.Lock()
	delete(h.clients, client)
	h.mu.Unlock()
	close(client.done)
	slog.Debug("websocket: client disconnected")
}

// readPump reads messages from the client (keep-alive handling).
func (c *Client) readPump() {
	defer func() {
		c.conn.Close()
		c.hub.removeClient(c)
	}()

	c.conn.SetReadLimit(4096)
	c.conn.SetReadDeadline(time.Now().Add(60 * time.Second))
	c.conn.SetPongHandler(func(string) error {
		c.conn.SetReadDeadline(time.Now().Add(60 * time.Second))
		return nil
	})

	for {
		_, _, err := c.conn.ReadMessage()
		if err != nil {
			break
		}
	}
}

// writePump sends messages to the client connection.
func (c *Client) writePump() {
	ticker := time.NewTicker(30 * time.Second) // ping interval
	defer func() {
		ticker.Stop()
		c.conn.Close()
	}()

	for {
		select {
		case message, ok := <-c.send:
			if !ok {
				c.conn.WriteMessage(gws.CloseMessage, []byte{})
				return
			}
			c.conn.SetWriteDeadline(time.Now().Add(10 * time.Second))
			if err := c.conn.WriteMessage(gws.TextMessage, message); err != nil {
				return
			}
		case <-ticker.C:
			// A revoked session must not keep receiving a live feed.
			if c.hub.sessions != nil && c.token != "" {
				if _, err := c.hub.sessions.ValidateSession(c.token); err != nil {
					c.conn.WriteMessage(gws.CloseMessage, gws.FormatCloseMessage(gws.ClosePolicyViolation, "session revoked"))
					return
				}
			}
			c.conn.SetWriteDeadline(time.Now().Add(10 * time.Second))
			if err := c.conn.WriteMessage(gws.PingMessage, nil); err != nil {
				return
			}
		case <-c.done:
			return
		}
	}
}
