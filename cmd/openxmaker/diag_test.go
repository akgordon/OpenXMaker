package main

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestDiagSnapshotRedactsIPAndKeepsState(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/getState":
			_, _ = w.Write([]byte(`{"func":"getState","result":5}`))
		case "/api/getPrintInfo":
			_, _ = w.Write([]byte(`{"func":"getPrintInfo","result":{"Status":5,"Message":"File is uploading.","IP":"192.0.2.10"}}`))
		case "/api/getPrintTemp":
			_, _ = w.Write([]byte(`{"func":"getPrintTemp","result":{"ExtTarget":0}}`))
		case "/api/getPrintProgress":
			_, _ = w.Write([]byte(`{"func":"getPrintProgress","result":{"Progress":0,"TimeLeft":0}}`))
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(server.Close)
	host, port := splitHost(t, server.URL)
	var stdout, stderr bytes.Buffer
	code := run([]string{"diag", "snapshot", "--host", host, "--port", port}, &stdout, &stderr)
	if code != 0 {
		t.Fatalf("exit %d\n%s\n%s", code, stdout.String(), stderr.String())
	}
	text := stdout.String()
	if !strings.Contains(text, "getState: printer state") || !strings.Contains(text, "result: 5") {
		t.Fatalf("state missing:\n%s", text)
	}
	if strings.Contains(text, "communication") {
		t.Fatalf("decoded state was called a communication failure:\n%s", text)
	}
	if strings.Contains(text, "192.0.2.10") || !strings.Contains(text, "[redacted]") {
		t.Fatalf("IP redaction failed:\n%s", text)
	}
}

func TestDiagSnapshotAppendsJSONLine(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/getState":
			_, _ = w.Write([]byte(`{"func":"getState","result":1}`))
		case "/api/getPrintInfo":
			_, _ = w.Write([]byte(`{"func":"getPrintInfo","result":{"IP":"192.0.2.10","Status":1}}`))
		case "/api/getPrintTemp":
			_, _ = w.Write([]byte(`{"func":"getPrintTemp","result":{"ExtTarget":0}}`))
		case "/api/getPrintProgress":
			_, _ = w.Write([]byte(`{"func":"getPrintProgress","result":{"Progress":0,"TimeLeft":78272}}`))
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(server.Close)
	host, port := splitHost(t, server.URL)
	path := filepath.Join(t.TempDir(), "snapshots.jsonl")
	_ = os.WriteFile(path, []byte("{\"kept\":true}\n"), 0o644)
	var stdout, stderr bytes.Buffer
	code := run([]string{"diag", "snapshot", "--host", host, "--port", port, "--output", path}, &stdout, &stderr)
	if code != 0 {
		t.Fatalf("exit %d\n%s", code, stderr.String())
	}
	saved, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	text := string(saved)
	if !strings.HasPrefix(text, "{\"kept\":true}\n") {
		t.Fatalf("existing line was replaced:\n%s", text)
	}
	if strings.Contains(text, "192.0.2.10") || !strings.Contains(text, "78272") || !strings.Contains(text, "[redacted]") {
		t.Fatalf("saved snapshot:\n%s", text)
	}
}

func splitHost(t *testing.T, rawURL string) (string, string) {
	t.Helper()
	host := strings.TrimPrefix(rawURL, "http://")
	name, port, ok := strings.Cut(host, ":")
	if !ok {
		t.Fatal(rawURL)
	}
	return name, port
}
