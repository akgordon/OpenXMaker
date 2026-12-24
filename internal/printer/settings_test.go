package printer

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestGetPrinterSettingsSuccess(t *testing.T) {
	const body = `{"func":"getPrinterSettings","result":{"Led1":true,"Fan":false,"PowerLossRecovery":true,"MotorOn":false,"Message":"Printer is ready.","IP":"192.0.2.10"}}`
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/getPrinterSettings" || r.URL.RawQuery != "" {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(server.Close)
	client := clientFor(t, server, time.Second)
	raw, err := client.GetPrinterSettings(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	text := string(raw)
	if !strings.Contains(text, `"Led1":true`) || !strings.Contains(text, `"MotorOn":false`) {
		t.Fatalf("body = %s", text)
	}
	if strings.Contains(text, "192.0.2.10") || !strings.Contains(text, "[redacted]") {
		t.Fatalf("IP redaction failed: %s", text)
	}
}

func TestGetPrinterSettingsHTTPError(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "no", http.StatusBadGateway)
	}))
	t.Cleanup(server.Close)
	client := clientFor(t, server, time.Second)
	_, err := client.GetPrinterSettings(context.Background())
	if err == nil {
		t.Fatal("expected error")
	}
}

func TestGetPrinterSettingsMalformed(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`not-json`))
	}))
	t.Cleanup(server.Close)
	client := clientFor(t, server, time.Second)
	_, err := client.GetPrinterSettings(context.Background())
	pe, ok := err.(*Error)
	if !ok || pe.Kind != KindShape {
		t.Fatalf("err = %v", err)
	}
}

func TestGetPrinterSettingsTimeout(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-r.Context().Done():
		case <-time.After(time.Second):
		}
	}))
	t.Cleanup(server.Close)
	client := clientFor(t, server, 30*time.Millisecond)
	_, err := client.GetPrinterSettings(context.Background())
	pe, ok := err.(*Error)
	if !ok || (pe.Kind != KindTimeout && pe.Kind != KindCanceled && pe.Kind != KindNetwork) {
		t.Fatalf("err = %v", err)
	}
}
