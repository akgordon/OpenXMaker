package main

import (
	"bytes"
	"context"
	"errors"
	"html"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"openxmaker/internal/app"
	"openxmaker/internal/printer"
)

func TestUIUsageMentionsStoreRules(t *testing.T) {
	var stdout, stderr bytes.Buffer
	code := run([]string{"ui", "extra"}, &stdout, &stderr)
	text := stderr.String()
	if code != 2 || !strings.Contains(text, "not a single .xcode file") || !strings.Contains(text, "at-printer") || !strings.Contains(text, "gcode directory") || !strings.Contains(text, "A blocked start says why") || !strings.Contains(text, "leads with Start will not be sent") || !strings.Contains(text, "before another start") {
		t.Fatalf("exit %d %s", code, text)
	}
}

func TestUIShowsReadyLabel(t *testing.T) {
	handler := newUIHandler(func(context.Context, string, int, time.Duration) (uiStatus, error) {
		return uiStatus{summary: printer.ProgressSummary{Status: 1, Progress: 99, TimeLeft: 25, TimeUsed: 4081, Z: "119.8", ExtTarget: "0.0", ExtCurrent: "83.8"}, printStatus: "7", lastName: "OpenXMaker_Test_03.xcode"}, nil
	}, func(context.Context, string, string) error {
		t.Fatal("start called")
		return nil
	}, func(context.Context, string, string, string) (string, error) {
		t.Fatal("upload called")
		return "", nil
	})
	req := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(url.Values{"host": {"printer.local"}}.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "label: ready") || !strings.Contains(rec.Body.String(), "68m01s") || !strings.Contains(rec.Body.String(), "z: 119.8") || !strings.Contains(rec.Body.String(), "ext current: 83.8") {
		t.Fatalf("code %d body %s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), "<h2>Status</h2>") || !strings.Contains(rec.Body.String(), "<h2>Store</h2>") || !strings.Contains(rec.Body.String(), "<h2>Start</h2>") || !strings.Contains(rec.Body.String(), "print_status: 7") || !strings.Contains(rec.Body.String(), "The last job has finished.") || !strings.Contains(rec.Body.String(), "data-fill=\"OpenXMaker_Test_03.xcode\"") || !strings.Contains(rec.Body.String(), "Print_Status is 7") || !strings.Contains(rec.Body.String(), "A blocked start says why") || !strings.Contains(rec.Body.String(), "leads with Start will not be sent") || !strings.Contains(rec.Body.String(), "before another start") {
		t.Fatal(rec.Body.String())
	}
}

func TestUISaysStartWillNotBeSent(t *testing.T) {
	handler := newUIHandler(func(context.Context, string, int, time.Duration) (uiStatus, error) {
		return uiStatus{summary: printer.ProgressSummary{Status: 1}, blocked: "printer status 2 is already printing"}, nil
	}, func(context.Context, string, string) error {
		t.Fatal("start called")
		return nil
	}, func(context.Context, string, string, string) (string, error) {
		t.Fatal("upload called")
		return "", nil
	})
	req := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(url.Values{"host": {"printer.local"}}.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "label: ready") || !strings.Contains(rec.Body.String(), "Start will not be sent.") || !strings.Contains(rec.Body.String(), "already printing") {
		t.Fatalf("code %d %s", rec.Code, rec.Body.String())
	}
}

func TestUIRequiresHost(t *testing.T) {
	handler := newUIHandler(func(context.Context, string, int, time.Duration) (uiStatus, error) {
		t.Fatal("read called")
		return uiStatus{}, nil
	}, func(context.Context, string, string) error {
		t.Fatal("start called")
		return nil
	}, func(context.Context, string, string, string) (string, error) {
		t.Fatal("upload called")
		return "", nil
	})
	req := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(""))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("code %d", rec.Code)
	}
}

func TestUIStartRequiresPresence(t *testing.T) {
	handler := newUIHandler(func(context.Context, string, int, time.Duration) (uiStatus, error) {
		t.Fatal("read called")
		return uiStatus{}, nil
	}, func(context.Context, string, string) error {
		t.Fatal("start called")
		return nil
	}, func(context.Context, string, string, string) (string, error) {
		t.Fatal("upload called")
		return "", nil
	})
	req := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(url.Values{"action": {"start"}, "host": {"printer.local"}, "name": {"a.xcode"}}.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("code %d %s", rec.Code, rec.Body.String())
	}
}

func TestUIPauseNeedsPresence(t *testing.T) {
	prev := sendPrintControl
	sendPrintControl = func(context.Context, string, string) error {
		t.Fatal("pause sent")
		return nil
	}
	t.Cleanup(func() { sendPrintControl = prev })
	handler := newUIHandler(func(context.Context, string, int, time.Duration) (uiStatus, error) {
		t.Fatal("read called")
		return uiStatus{}, nil
	}, func(context.Context, string, string) error {
		t.Fatal("start called")
		return nil
	}, func(context.Context, string, string, string) (string, error) {
		t.Fatal("upload called")
		return "", nil
	})
	req := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(url.Values{"action": {"pause"}, "host": {"printer.local"}}.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "at the printer") {
		t.Fatalf("code %d %s", rec.Code, rec.Body.String())
	}
}

func TestStartStoredPrintRefusesMissingFile(t *testing.T) {
	prev := app.ListStoredForStart
	app.ListStoredForStart = func(context.Context, string, int, int) ([]app.StoredLine, error) {
		return nil, nil
	}
	t.Cleanup(func() { app.ListStoredForStart = prev })
	err := startStoredPrint(context.Background(), "printer.local", "missing.xcode")
	if err == nil || !strings.Contains(err.Error(), "missing.xcode is not in the gcode directory") {
		t.Fatal(err)
	}
}

func TestUIStartSendsWhenPresent(t *testing.T) {
	var gotHost, gotName string
	handler := newUIHandler(func(context.Context, string, int, time.Duration) (uiStatus, error) {
		t.Fatal("read called")
		return uiStatus{}, nil
	}, func(_ context.Context, host, name string) error {
		gotHost, gotName = host, name
		return nil
	}, func(context.Context, string, string, string) (string, error) {
		t.Fatal("upload called")
		return "", nil
	})
	req := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(url.Values{"action": {"start"}, "host": {"printer.local"}, "name": {"a.xcode"}, "at_printer": {"yes"}}.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || gotHost != "printer.local" || gotName != "a.xcode" || !strings.Contains(rec.Body.String(), "start sent for a.xcode") {
		t.Fatalf("code %d host %s name %s body %s", rec.Code, gotHost, gotName, rec.Body.String())
	}
}

func TestUIStartSaysWhyItWillNotSend(t *testing.T) {
	handler := newUIHandler(func(context.Context, string, int, time.Duration) (uiStatus, error) {
		t.Fatal("read called")
		return uiStatus{}, nil
	}, func(context.Context, string, string) error {
		return errors.New("printer status 2 is already printing")
	}, func(context.Context, string, string, string) (string, error) {
		t.Fatal("upload called")
		return "", nil
	})
	req := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(url.Values{"action": {"start"}, "host": {"printer.local"}, "name": {"a.xcode"}, "at_printer": {"yes"}}.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusBadGateway || !strings.Contains(rec.Body.String(), "Start will not be sent.") || !strings.Contains(rec.Body.String(), "already printing") {
		t.Fatalf("code %d %s", rec.Code, rec.Body.String())
	}
}

func TestUIListsStoredFiles(t *testing.T) {
	prev := listStored
	listStored = func(_ context.Context, host string) ([]storedLine, error) {
		if host != "printer.local" {
			t.Fatalf("host %s", host)
		}
		return []storedLine{{Name: "OpenXMaker_Test_03.xcode", Size: "4529828"}}, nil
	}
	t.Cleanup(func() { listStored = prev })
	handler := newUIHandler(func(context.Context, string, int, time.Duration) (uiStatus, error) {
		t.Fatal("read called")
		return uiStatus{}, nil
	}, func(context.Context, string, string) error {
		t.Fatal("start called")
		return nil
	}, func(context.Context, string, string, string) (string, error) {
		t.Fatal("upload called")
		return "", nil
	})
	req := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(url.Values{"action": {"files"}, "host": {"printer.local"}}.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "data-fill=\"OpenXMaker_Test_03.xcode\"") || !strings.Contains(rec.Body.String(), "4529828") || !strings.Contains(rec.Body.String(), "id=\"start-name\"") || !strings.Contains(rec.Body.String(), "<h2>Files</h2>") {
		t.Fatalf("code %d %s", rec.Code, rec.Body.String())
	}
}

func TestUICheckReadsLocalFileOnly(t *testing.T) {
	dir := t.TempDir()
	readyPath := filepath.Join(dir, "ready.gcode")
	plainPath := filepath.Join(dir, "plain.gcode")
	if err := os.WriteFile(readyPath, []byte(";Generated with X-MAKER Slicer.\n;End of header\nW0 X1\nK1 X1 E1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(plainPath, []byte("G1 X1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	handler := newUIHandler(func(context.Context, string, int, time.Duration) (uiStatus, error) {
		t.Fatal("read called")
		return uiStatus{}, nil
	}, func(context.Context, string, string) error {
		t.Fatal("start called")
		return nil
	}, func(context.Context, string, string, string) (string, error) {
		t.Fatal("upload called")
		return "", nil
	})
	req := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(url.Values{"action": {"check"}, "check_file": {readyPath}}.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "W0: 1") || !strings.Contains(rec.Body.String(), "K1: 1") || !strings.Contains(rec.Body.String(), "X-MAKER header") || !strings.Contains(rec.Body.String(), "<h2>Check</h2>") || !strings.Contains(rec.Body.String(), "data-store=\""+html.EscapeString(readyPath)+"\"") || !strings.Contains(rec.Body.String(), "data-store-name=\"ready.gcode\"") || !strings.Contains(rec.Body.String(), "The store name is not a .xcode file.") {
		t.Fatalf("code %d %s", rec.Code, rec.Body.String())
	}
	req = httptest.NewRequest(http.MethodPost, "/", strings.NewReader(url.Values{"action": {"check"}, "check_file": {plainPath}}.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "not ready to store") || strings.Contains(rec.Body.String(), "data-store=") {
		t.Fatalf("code %d %s", rec.Code, rec.Body.String())
	}
	xcodePath := filepath.Join(dir, "ready.xcode")
	if err := os.WriteFile(xcodePath, []byte(";Generated with X-MAKER Slicer.\n;End of header\nW0 X1\nK1 X1 E1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	req = httptest.NewRequest(http.MethodPost, "/", strings.NewReader(url.Values{"action": {"check"}, "check_file": {xcodePath}}.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "data-store-name=\"ready.xcode\"") || strings.Contains(rec.Body.String(), "not a .xcode file") {
		t.Fatalf("code %d %s", rec.Code, rec.Body.String())
	}
}

func TestSendApprovedUploadRefusesPlainFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "plain.gcode")
	if err := os.WriteFile(path, []byte("G1 X1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	prev := uploadList
	uploadList = func(context.Context, string, int, int, time.Duration) ([]string, error) {
		t.Fatal("list called")
		return nil, nil
	}
	t.Cleanup(func() { uploadList = prev })
	stored, err := sendApprovedUpload(context.Background(), "printer.local", path, "a.xcode")
	if stored != "" || err == nil || !strings.Contains(err.Error(), "not ready to store") {
		t.Fatalf("%q %v", stored, err)
	}
}

func TestSendApprovedUploadRefusesNonXcodeName(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "ready.gcode")
	if err := os.WriteFile(path, []byte(";Generated with X-MAKER Slicer.\n;End of header\nW0 X1\nK1 X1 E1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	prev := uploadList
	uploadList = func(context.Context, string, int, int, time.Duration) ([]string, error) {
		t.Fatal("list called")
		return nil, nil
	}
	t.Cleanup(func() { uploadList = prev })
	stored, err := sendApprovedUpload(context.Background(), "printer.local", path, "ready.gcode")
	if stored != "" || err == nil || !strings.Contains(err.Error(), "not a .xcode file") {
		t.Fatalf("%q %v", stored, err)
	}
}

func TestUIUploadRequiresApproval(t *testing.T) {
	handler := newUIHandler(func(context.Context, string, int, time.Duration) (uiStatus, error) {
		t.Fatal("read called")
		return uiStatus{}, nil
	}, func(context.Context, string, string) error {
		t.Fatal("start called")
		return nil
	}, func(context.Context, string, string, string) (string, error) {
		t.Fatal("upload called")
		return "", nil
	})
	req := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(url.Values{"action": {"upload"}, "host": {"printer.local"}, "file": {"C:\\a.xcode"}, "name": {"a.xcode"}}.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("code %d %s", rec.Code, rec.Body.String())
	}
}

func TestUIUploadReportsPowerCycle(t *testing.T) {
	handler := newUIHandler(func(context.Context, string, int, time.Duration) (uiStatus, error) {
		t.Fatal("read called")
		return uiStatus{}, nil
	}, func(context.Context, string, string) error {
		t.Fatal("start called")
		return nil
	}, func(_ context.Context, host, path, name string) (string, error) {
		if host != "printer.local" || path != `C:\a.xcode` || name != "a.xcode" {
			t.Fatalf("%s %s %s", host, path, name)
		}
		return "stored a.xcode, 4 bytes, did not start a print", printer.UploadState(1, 5, 5)
	})
	req := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(url.Values{"action": {"upload"}, "host": {"printer.local"}, "file": {`C:\a.xcode`}, "name": {"a.xcode"}, "approve_upload": {"yes"}}.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusBadGateway || !strings.Contains(rec.Body.String(), "stored a.xcode") || !strings.Contains(rec.Body.String(), "power-cycle the printer") {
		t.Fatalf("code %d %s", rec.Code, rec.Body.String())
	}
}
