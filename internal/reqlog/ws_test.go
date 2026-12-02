package reqlog

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/coder/websocket"
)

// A WebSocket upgrade must get through the logging wrapper (the live
// notifications at /ws): coder/websocket finds the Hijacker via Unwrap.
func TestMiddleware_AllowsWebSocketUpgrade(t *testing.T) {
	ws := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		conn.Close(websocket.StatusNormalClosure, "")
	})
	srv := httptest.NewServer(Middleware(ws))
	defer srv.Close()
	conn, resp, err := websocket.Dial(context.Background(), "ws"+strings.TrimPrefix(srv.URL, "http"), nil)
	if err != nil {
		status := 0
		if resp != nil {
			status = resp.StatusCode
		}
		t.Fatalf("websocket dial through reqlog failed (status %d): %v", status, err)
	}
	conn.Close(websocket.StatusNormalClosure, "")
}
