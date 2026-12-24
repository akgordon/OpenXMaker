package main

import (
	"bytes"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
)

func TestStatusPartialFailureText(t *testing.T) {
	stateBody := `{"func":"getState","result":1}`
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/getState":
			_, _ = w.Write([]byte(stateBody))
		case "/api/getPrintInfo":
			http.Error(w, "unavailable", http.StatusInternalServerError)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(server.Close)

	var stdout, stderr bytes.Buffer
	code := run(statusArgs(t, server, "--verbose"), &stdout, &stderr)
	if code != 1 {
		t.Fatalf("exit = %d\nstdout:\n%s\nstderr:\n%s", code, stdout.String(), stderr.String())
	}
	if !strings.Contains(stdout.String(), stateBody) && !strings.Contains(stdout.String(), "result: 1") {
		t.Fatalf("successful getState was not printed:\n%s", stdout.String())
	}
	if !strings.Contains(stdout.String(), "getPrintInfo:") || !strings.Contains(stdout.String(), "HTTP 500") {
		t.Fatalf("print info failure missing:\n%s", stdout.String())
	}
	if strings.Contains(stdout.String(), "status=") || strings.Contains(stdout.String(), "elapsed=") {
		t.Fatalf("verbose output leaked to stdout:\n%s", stdout.String())
	}
	verbose := stderr.String()
	if !strings.Contains(verbose, "/api/getState") || !strings.Contains(verbose, "status=200") {
		t.Fatalf("stderr missing getState line:\n%s", verbose)
	}
	if !strings.Contains(verbose, "/api/getPrintInfo") || !strings.Contains(verbose, "status=500") {
		t.Fatalf("stderr missing getPrintInfo line:\n%s", verbose)
	}
	if !strings.Contains(verbose, "elapsed=") {
		t.Fatalf("stderr missing elapsed time:\n%s", verbose)
	}
}

func TestStatusTextSaysStartWillNotBeSent(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/getState":
			_, _ = w.Write([]byte(`{"func":"getState","result":2}`))
		case "/api/getPrintInfo":
			_, _ = w.Write([]byte(`{"func":"getPrintInfo","result":{"Status":2,"Print_Status":2}}`))
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(server.Close)
	var stdout, stderr bytes.Buffer
	code := run(statusArgs(t, server), &stdout, &stderr)
	if code != 0 || !strings.Contains(stdout.String(), "Start will not be sent.") || !strings.Contains(stdout.String(), "already printing") {
		t.Fatalf("exit %d %s", code, stdout.String())
	}
}

func TestStatusJSONKeepsVerboseOffStdout(t *testing.T) {
	stateBody := []byte(`{"func":"getState","result":1,"extra":{"k":"v"}}`)
	infoBody := []byte(`{"func":"getPrintInfo","result":{"Model":"JOY","nest":{"a":1}}}`)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/getState":
			_, _ = w.Write(stateBody)
		case "/api/getPrintInfo":
			_, _ = w.Write(infoBody)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(server.Close)

	var stdout, stderr bytes.Buffer
	code := run(statusArgs(t, server, "--json", "--verbose"), &stdout, &stderr)
	if code != 0 {
		t.Fatalf("exit = %d\n%s\n%s", code, stdout.String(), stderr.String())
	}
	if strings.Contains(stdout.String(), "elapsed=") || strings.Contains(stdout.String(), "status=") {
		t.Fatalf("stdout was not clean JSON:\n%s", stdout.String())
	}
	var payload struct {
		GetState     json.RawMessage   `json:"getState"`
		GetPrintInfo json.RawMessage   `json:"getPrintInfo"`
		Errors       map[string]string `json:"errors"`
	}
	if err := json.Unmarshal(stdout.Bytes(), &payload); err != nil {
		t.Fatal(err)
	}
	if string(payload.GetState) != string(stateBody) || string(payload.GetPrintInfo) != string(infoBody) {
		t.Fatalf("raw bodies changed:\n%s", stdout.String())
	}
	if len(payload.Errors) != 0 {
		t.Fatalf("errors = %#v", payload.Errors)
	}
	if stderr.Len() == 0 || !strings.Contains(stderr.String(), "status=200") {
		t.Fatalf("verbose stderr = %s", stderr.String())
	}
}

func TestStatusJSONPartial(t *testing.T) {
	infoBody := []byte(`{"func":"getPrintInfo","result":{}}`)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/getState":
			w.WriteHeader(http.StatusBadGateway)
			_, _ = w.Write([]byte(`not-json`))
		case "/api/getPrintInfo":
			_, _ = w.Write(infoBody)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(server.Close)

	var stdout, stderr bytes.Buffer
	code := run(statusArgs(t, server, "--json"), &stdout, &stderr)
	if code != 1 {
		t.Fatalf("exit = %d\n%s", code, stdout.String())
	}
	var payload struct {
		GetState     json.RawMessage   `json:"getState"`
		GetPrintInfo json.RawMessage   `json:"getPrintInfo"`
		Errors       map[string]string `json:"errors"`
	}
	if err := json.Unmarshal(stdout.Bytes(), &payload); err != nil {
		t.Fatal(err)
	}
	if string(payload.GetState) != "null" || string(payload.GetPrintInfo) != string(infoBody) {
		t.Fatalf("payload = %s", stdout.String())
	}
	if payload.Errors["getState"] == "" || payload.Errors["getPrintInfo"] != "" {
		t.Fatalf("errors = %#v", payload.Errors)
	}
	if stderr.Len() != 0 {
		t.Fatalf("stderr = %s", stderr.String())
	}
}

func TestStatusUsage(t *testing.T) {
	var stdout, stderr bytes.Buffer
	if code := run(nil, &stdout, &stderr); code != 2 || !strings.Contains(stderr.String(), "single .xcode name") || !strings.Contains(stderr.String(), "gcode directory") || !strings.Contains(stderr.String(), "start will not be sent unless") || !strings.Contains(stderr.String(), "says why") || !strings.Contains(stderr.String(), "a blocked start says why") || !strings.Contains(stderr.String(), "leads with start will not be sent") || !strings.Contains(stderr.String(), "A refusal leads with") || !strings.Contains(stderr.String(), "before another start") || !strings.Contains(stderr.String(), "before another upload") || !strings.Contains(stderr.String(), "status text says start will not be sent") {
		t.Fatalf("no args exit = %d %s", code, stderr.String())
	}
	stdout.Reset()
	stderr.Reset()
	if code := run([]string{"status"}, &stdout, &stderr); code != 2 {
		t.Fatalf("missing host exit = %d", code)
	}
	stdout.Reset()
	stderr.Reset()
	if code := run([]string{"upload"}, &stdout, &stderr); code != 2 {
		t.Fatalf("unknown command exit = %d", code)
	}
	stdout.Reset()
	stderr.Reset()
	if code := run([]string{"version"}, &stdout, &stderr); code != 0 || stdout.String() != "OpenXMaker 1.0.0\n" {
		t.Fatalf("version exit = %d stdout %q stderr %q", code, stdout.String(), stderr.String())
	}
}

func statusArgs(t *testing.T, server *httptest.Server, extra ...string) []string {
	t.Helper()
	_, portText, err := net.SplitHostPort(server.Listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := strconv.Atoi(portText); err != nil {
		t.Fatal(err)
	}
	args := []string{"status", "--host", "127.0.0.1", "--port", portText, "--timeout", "2s"}
	return append(args, extra...)
}
