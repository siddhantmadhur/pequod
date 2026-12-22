package jellyfin

import (
	"encoding/json"
	"net/http"
	"sync"
	"time"

	"github.com/gorilla/websocket"
	"github.com/labstack/echo/v4"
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

func (h *webSocketHandler) HandleSocket(c echo.Context) error {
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
	closeConn := func() {
		closeOnce.Do(func() {
			close(done)
			writeMu.Lock()
			_ = conn.WriteControl(websocket.CloseMessage, websocket.FormatCloseMessage(websocket.CloseNormalClosure, ""), time.Now().Add(time.Second))
			writeMu.Unlock()
			_ = conn.Close()
		})
	}
	defer closeConn()

	// Send initial ForceKeepAlive per Jellyfin WebSocket protocol.
	if err := writeJSON(wsMessage{
		MessageType: "ForceKeepAlive",
		Data:        60,
	}); err != nil {
		return nil
	}

	// Close cleanly if the request context is canceled.
	ctx := c.Request().Context()
	go func() {
		select {
		case <-ctx.Done():
			closeConn()
		case <-done:
		}
	}()

	// Periodic KeepAlive / ping loop.
	go func() {
		ticker := time.NewTicker(30 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-done:
				return
			case <-ticker.C:
				if err := writeJSON(wsMessage{MessageType: "KeepAlive"}); err != nil {
					closeConn()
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
