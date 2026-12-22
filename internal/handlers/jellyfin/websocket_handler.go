package jellyfin

import (
	"context"
	"encoding/json"
	"net/http"
	"sync"
	"time"

	"github.com/gorilla/websocket"
	"github.com/labstack/echo/v4"
	"github.com/siddhantmadhur/pequod/internal/middleware"
)

var wsUpgrader = websocket.Upgrader{
	ReadBufferSize:  1024,
	WriteBufferSize: 1024,
	CheckOrigin: func(r *http.Request) bool {
		return true
	},
}

type wsMessage struct {
	MessageType string `json:"MessageType"`
	MessageId   string `json:"MessageId,omitempty"`
	Data        any    `json:"Data,omitempty"`
}

type webSocketHandler struct {
	deps HandlerDeps
}

func newWebSocketHandler(deps HandlerDeps) *webSocketHandler {
	return &webSocketHandler{deps: deps}
}

func (h *webSocketHandler) validateToken(ctx context.Context, token string) bool {
	if h.deps.AuthService == nil || token == "" {
		return false
	}
	_, _, err := h.deps.AuthService.ValidateJellyfinToken(ctx, token)
	return err == nil
}

func (h *webSocketHandler) HandleSocket(c echo.Context) error {
	token := middleware.JellyfinToken(c)
	if token == "" {
		token, _ = middleware.ExtractJellyfinAuth(c)
	}

	conn, err := wsUpgrader.Upgrade(c.Response(), c.Request(), nil)
	if err != nil {
		return err
	}

	var writeMu sync.Mutex
	writeJSON := func(msg wsMessage) error {
		writeMu.Lock()
		defer writeMu.Unlock()
		_ = conn.SetWriteDeadline(time.Now().Add(10 * time.Second))
		return conn.WriteJSON(msg)
	}

	done := make(chan struct{})
	var closeOnce sync.Once
	closeWithCode := func(code int, reason string) {
		closeOnce.Do(func() {
			close(done)
			writeMu.Lock()
			_ = conn.WriteControl(websocket.CloseMessage, websocket.FormatCloseMessage(code, reason), time.Now().Add(time.Second))
			writeMu.Unlock()
			_ = conn.Close()
		})
	}
	defer closeWithCode(websocket.CloseNormalClosure, "")

	// Send initial ForceKeepAlive per Jellyfin WebSocket protocol.
	if err := writeJSON(wsMessage{
		MessageType: "ForceKeepAlive",
		Data:        60,
	}); err != nil {
		return nil
	}

	ctx := c.Request().Context()
	go func() {
		select {
		case <-ctx.Done():
			closeWithCode(websocket.CloseNormalClosure, "")
		case <-done:
		}
	}()

	// Re-validate token on a short background ticker (and send KeepAlive periodically).
	go func() {
		authTicker := time.NewTicker(1 * time.Second)
		keepAliveTicker := time.NewTicker(30 * time.Second)
		defer authTicker.Stop()
		defer keepAliveTicker.Stop()
		for {
			select {
			case <-done:
				return
			case <-authTicker.C:
				if !h.validateToken(ctx, token) {
					closeWithCode(websocket.ClosePolicyViolation, "token revoked or account disabled")
					return
				}
			case <-keepAliveTicker.C:
				if !h.validateToken(ctx, token) {
					closeWithCode(websocket.ClosePolicyViolation, "token revoked or account disabled")
					return
				}
				if err := writeJSON(wsMessage{MessageType: "KeepAlive"}); err != nil {
					closeWithCode(websocket.CloseNormalClosure, "")
					return
				}
			}
		}
	}()

	conn.SetReadLimit(64 * 1024)
	_ = conn.SetReadDeadline(time.Now().Add(120 * time.Second))
	conn.SetPongHandler(func(string) error {
		return conn.SetReadDeadline(time.Now().Add(120 * time.Second))
	})

	for {
		_, payload, err := conn.ReadMessage()
		if err != nil {
			break
		}
		_ = conn.SetReadDeadline(time.Now().Add(120 * time.Second))

		if !h.validateToken(ctx, token) {
			closeWithCode(websocket.ClosePolicyViolation, "token revoked or account disabled")
			return nil
		}

		var msg wsMessage
		if err := json.Unmarshal(payload, &msg); err != nil {
			continue
		}

		switch msg.MessageType {
		case "KeepAlive":
			if err := writeJSON(wsMessage{MessageType: "KeepAlive"}); err != nil {
				return nil
			}
		case "SessionsStart", "SessionsStop":
			// Acknowledge subscription state changes without error.
		}
	}

	return nil
}
