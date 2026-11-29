package wearless

import (
	"fmt"
	"net/http"
	"sync"
	"time"

	"github.com/gorilla/websocket"

	protocol "github.com/baisakib534-hue/wearless/shared"
)

const keepaliveInterval = 60 * time.Second

var keepalive struct {
	mu     sync.Mutex
	cancel chan struct{}
	done   chan struct{}
}

// StartKeepalive holds one authenticated WebSocket open and sends FramePing
// every 60 seconds. This prevents a Render free service from spinning down
// after its 15-minute idle timeout. It reconnects until StopKeepalive is called.
func StartKeepalive(endpoint string, authKey string, protect ProtectFunc) error {
	endpoint = normalizeEndpoint(endpoint)
	if authKey == "" {
		return fmt.Errorf("wearless: keepalive auth key is empty")
	}

	keepalive.mu.Lock()
	defer keepalive.mu.Unlock()
	if keepalive.cancel != nil {
		return fmt.Errorf("wearless: keepalive already running")
	}
	cancel := make(chan struct{})
	done := make(chan struct{})
	keepalive.cancel = cancel
	keepalive.done = done

	go func() {
		defer close(done)
		runKeepalive(endpoint, authKey, protect, cancel)
	}()
	return nil
}

// StopKeepalive stops the persistent control connection. It is safe to call
// when no keepalive is running.
func StopKeepalive() {
	keepalive.mu.Lock()
	cancel := keepalive.cancel
	done := keepalive.done
	keepalive.cancel = nil
	keepalive.done = nil
	keepalive.mu.Unlock()
	if cancel == nil {
		return
	}
	close(cancel)
	if done != nil {
		<-done
	}
}

func runKeepalive(endpoint string, authKey string, protect ProtectFunc, cancel <-chan struct{}) {
	for {
		if !keepaliveOnce(endpoint, authKey, protect, cancel) {
			return
		}
		select {
		case <-cancel:
			return
		case <-time.After(time.Second):
		}
	}
}

func keepaliveOnce(endpoint string, authKey string, protect ProtectFunc, cancel <-chan struct{}) bool {
	header := http.Header{}
	header.Set("Authorization", "Bearer "+authKey)
	dialer := &websocket.Dialer{
		HandshakeTimeout: websocketHandshakeTimeout,
		NetDialContext:   protectDialContext(protect),
	}
	ws, _, err := dialer.Dial(endpoint, header)
	if err != nil {
		select {
		case <-cancel:
			return false
		default:
			return true
		}
	}
	defer ws.Close()
	ws.SetReadLimit(int64(protocol.MaxFrame()))

	ticker := time.NewTicker(keepaliveInterval)
	defer ticker.Stop()
	for {
		select {
		case <-cancel:
			_ = ws.WriteControl(websocket.CloseMessage, websocket.FormatCloseMessage(websocket.CloseGoingAway, ""), time.Now().Add(time.Second))
			return false
		case <-ticker.C:
			_ = ws.SetReadDeadline(time.Now().Add(time.Second))
			_ = ws.SetWriteDeadline(time.Now().Add(30 * time.Second))
			if err := ws.WriteMessage(websocket.BinaryMessage, protocol.EncodeFrame(protocol.Frame{
				Version: protocol.ProtocolVersion,
				Type:    protocol.FramePing,
				Payload: []byte("keepalive"),
			})); err != nil {
				return true
			}
			// Drain the server Pong. If the connection died, reconnect.
			if _, _, err := ws.ReadMessage(); err != nil {
				return true
			}
		}
	}
}
