package main

import (
	"bytes"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gorilla/websocket"
)

func TestWSStatusJSONAndVerbose(t *testing.T) {
	body := []byte(`{"func":"getState","result":1,"model":"JOY"}`)
	server := wsServer(t, func(conn *websocket.Conn) {
		_, _, _ = conn.ReadMessage()
		_ = conn.WriteMessage(websocket.TextMessage, body)
		_, _, _ = conn.ReadMessage()
	})
	var stdout, stderr bytes.Buffer
	code := run(wsArgs(t, server, "--json", "--verbose"), &stdout, &stderr)
	if code != 0 {
		t.Fatalf("exit = %d\n%s\n%s", code, stdout.String(), stderr.String())
	}
	if strings.Contains(stdout.String(), "elapsed=") || strings.Contains(stdout.String(), "close=") {
		t.Fatalf("stdout was not clean JSON:\n%s", stdout.String())
	}
	var payload struct {
		GetState json.RawMessage   `json:"getState"`
		Errors   map[string]string `json:"errors"`
	}
	if err := json.Unmarshal(stdout.Bytes(), &payload); err != nil {
		t.Fatal(err)
	}
	if string(payload.GetState) != string(body) || len(payload.Errors) != 0 {
		t.Fatalf("payload = %s", stdout.String())
	}
	if !strings.Contains(stderr.String(), "/ws_api") || !strings.Contains(stderr.String(), "sent=getState") || !strings.Contains(stderr.String(), "elapsed=") {
		t.Fatalf("stderr = %s", stderr.String())
	}
}

func TestWSStatusRejectsOtherCommands(t *testing.T) {
	var stdout, stderr bytes.Buffer
	if code := run([]string{"ws", "upload", "--host", "127.0.0.1"}, &stdout, &stderr); code != 2 {
		t.Fatalf("exit = %d", code)
	}
	stdout.Reset()
	stderr.Reset()
	if code := run([]string{"ws", "status"}, &stdout, &stderr); code != 2 {
		t.Fatalf("missing host exit = %d", code)
	}
}

func wsServer(t *testing.T, handle func(*websocket.Conn)) *httptest.Server {
	t.Helper()
	upgrader := websocket.Upgrader{CheckOrigin: func(*http.Request) bool { return true }}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := upgrader.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		defer conn.Close()
		handle(conn)
	}))
	t.Cleanup(server.Close)
	return server
}

func wsArgs(t *testing.T, server *httptest.Server, extra ...string) []string {
	t.Helper()
	_, portText, err := net.SplitHostPort(server.Listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	args := []string{"ws", "status", "--host", "127.0.0.1", "--port", portText, "--timeout", "2s"}
	return append(args, extra...)
}
