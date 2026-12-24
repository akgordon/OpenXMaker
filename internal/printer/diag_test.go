package printer

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestSnapshotSeparatesTimeoutFromState(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/getState":
			select {
			case <-r.Context().Done():
			case <-time.After(time.Second):
			}
		case "/api/getPrintInfo":
			_, _ = w.Write([]byte(`{"func":"getPrintInfo","result":{"Status":5,"Print_Status":5,"Message":"File is uploading.","IP":"192.0.2.10"}}`))
		case "/api/getPrintTemp":
			_, _ = w.Write([]byte(`{"func":"getPrintTemp","result":{"ExtCurrent":25,"ExtTarget":0,"IP":"192.0.2.10"}}`))
		case "/api/getPrintProgress":
			_, _ = w.Write([]byte(`{"func":"getPrintProgress","result":{"Status":1,"Progress":0,"TimeUsed":0,"TimeLeft":0}}`))
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(server.Close)

	client := clientFor(t, server, 30*time.Millisecond)
	snap := client.Snapshot(context.Background(), time.Date(2026, 12, 17, 0, 0, 0, 0, time.UTC))
	if snap.Calls[0].Class != "communication" {
		t.Fatalf("getState class = %s, want communication", snap.Calls[0].Class)
	}
	if snap.Calls[1].Class != "printer state" {
		t.Fatalf("getPrintInfo class = %s", snap.Calls[1].Class)
	}
	if strings.Contains(string(snap.Calls[1].Raw), "192.0.2.10") {
		t.Fatalf("IP was not redacted: %s", snap.Calls[1].Raw)
	}
	if !strings.Contains(string(snap.Calls[1].Raw), "[redacted]") || !strings.Contains(string(snap.Calls[1].Raw), "File is uploading.") {
		t.Fatalf("print info body = %s", snap.Calls[1].Raw)
	}
	if snap.Calls[2].Class != "printer state" || strings.Contains(string(snap.Calls[2].Raw), "192.0.2.10") {
		t.Fatalf("temp call = %#v", snap.Calls[2])
	}
}

func TestSnapshotHTTPStatusIsResponse(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "no", http.StatusBadGateway)
	}))
	t.Cleanup(server.Close)
	client := clientFor(t, server, time.Second)
	snap := client.Snapshot(context.Background(), time.Now())
	for _, call := range snap.Calls {
		if call.Class != "response" {
			t.Fatalf("%s class = %s", call.Name, call.Class)
		}
	}
}

func clientFor(t *testing.T, server *httptest.Server, timeout time.Duration) *Client {
	t.Helper()
	host := strings.TrimPrefix(server.URL, "http://")
	hostname, portText, _ := strings.Cut(host, ":")
	var port int
	for _, c := range portText {
		port = port*10 + int(c-'0')
	}
	client, err := New(hostname, port, timeout)
	if err != nil {
		t.Fatal(err)
	}
	return client
}
