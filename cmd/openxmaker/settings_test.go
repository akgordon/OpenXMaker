package main

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestSettingsPrintsFlags(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"func":"getPrinterSettings","result":{"Led1":true,"Fan":false,"MotorOn":false,"Message":"Printer is ready.","IP":"192.0.2.10"}}`))
	}))
	t.Cleanup(server.Close)
	host, port := splitHost(t, server.URL)
	var stdout, stderr bytes.Buffer
	code := run([]string{"settings", "--host", host, "--port", port}, &stdout, &stderr)
	if code != 0 {
		t.Fatalf("exit %d\n%s\n%s", code, stdout.String(), stderr.String())
	}
	text := stdout.String()
	if !strings.Contains(text, "Led1: true") || !strings.Contains(text, "MotorOn: false") {
		t.Fatalf("fields missing:\n%s", text)
	}
	if strings.Contains(text, "192.0.2.10") || !strings.Contains(text, "[redacted]") {
		t.Fatalf("IP redaction failed:\n%s", text)
	}
}

func TestSettingsRequiresHost(t *testing.T) {
	var stdout, stderr bytes.Buffer
	if code := run([]string{"settings"}, &stdout, &stderr); code != 2 {
		t.Fatalf("exit %d", code)
	}
}
