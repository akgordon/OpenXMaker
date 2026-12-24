package main

import (
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"openxmaker/internal/printer"
)

type downloadFiles struct {
	body []byte
	err  error
}

func (d downloadFiles) List(context.Context) printer.FileReport {
	size := int64(len(d.body))
	if size == 0 {
		size = 7
	}
	return printer.FileReport{Inventory: &printer.Inventory{Files: []printer.InventoryFile{{Name: "Phase7_CleanImport_Cable_Clip.xcode", Size: &size}, {Name: "clip.xcode", Size: &size}}}}
}

func (d downloadFiles) Download(_ context.Context, _, name, dest string, _ bool) (printer.DownloadResult, error) {
	if d.err != nil {
		return printer.DownloadResult{}, d.err
	}
	if err := os.WriteFile(dest, d.body, 0o644); err != nil {
		return printer.DownloadResult{}, err
	}
	return printer.DownloadResult{Name: name, Bytes: int64(len(d.body)), SHA256: "ABC"}, nil
}

func TestDownloadEntryPointUsesSaveDialogResult(t *testing.T) {
	app := NewApp()
	app.controller.UseTestPrinter("printer.local")
	app.controller.AttachStoredFiles(func(string) (interface {
		List(context.Context) printer.FileReport
		Download(context.Context, string, string, string, bool) (printer.DownloadResult, error)
	}, error) {
		return downloadFiles{body: []byte("payload")}, nil
	})
	dir := t.TempDir()
	dest := filepath.Join(dir, "Phase8_7_Downloaded_Cable_Clip.xcode")
	app.saveDialog = func(string) (string, error) { return dest, nil }
	view, err := app.DownloadStoredFile("Phase7_CleanImport_Cable_Clip.xcode")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(view.DownloadMessage, "Downloaded") || !strings.Contains(view.DownloadMessage, "not independently validated") {
		t.Fatalf("message %q", view.DownloadMessage)
	}
	got, err := os.ReadFile(dest)
	if err != nil || string(got) != "payload" {
		t.Fatalf("saved %q %v", got, err)
	}
	found := false
	for _, line := range view.Log {
		if strings.Contains(line, "Download started") {
			found = true
		}
	}
	if !found {
		t.Fatal("download start was not logged")
	}
}

func TestDownloadEntryPointShowsDialogFailure(t *testing.T) {
	app := NewApp()
	app.saveDialog = func(string) (string, error) { return "", os.ErrPermission }
	view, err := app.DownloadStoredFile("clip.xcode")
	if err == nil || !strings.Contains(view.DownloadMessage, "Download failed") {
		t.Fatalf("silent dialog failure: %q %v", view.DownloadMessage, err)
	}
	if app.GetSnapshot().DownloadMessage != view.DownloadMessage {
		t.Fatal("dialog failure was not kept on the snapshot")
	}
}

func TestDownloadEntryPointShowsCancelAndExistingDestination(t *testing.T) {
	app := NewApp()
	app.controller.UseTestPrinter("printer.local")
	app.controller.AttachStoredFiles(func(string) (interface {
		List(context.Context) printer.FileReport
		Download(context.Context, string, string, string, bool) (printer.DownloadResult, error)
	}, error) {
		return downloadFiles{body: []byte("payload")}, nil
	})
	app.saveDialog = func(string) (string, error) { return "", nil }
	view, err := app.DownloadStoredFile("clip.xcode")
	if err != nil || view.DownloadMessage != "Download canceled." {
		t.Fatalf("cancel %+v %v", view.DownloadMessage, err)
	}
	dir := t.TempDir()
	dest := filepath.Join(dir, "already.xcode")
	if err := os.WriteFile(dest, []byte("keep"), 0o644); err != nil {
		t.Fatal(err)
	}
	app.saveDialog = func(string) (string, error) { return dest, nil }
	view, err = app.DownloadStoredFile("clip.xcode")
	if err == nil || view.DownloadMessage != "destination already exists. Select a different filename." {
		t.Fatalf("existing destination %q %v", view.DownloadMessage, err)
	}
	got, readErr := os.ReadFile(dest)
	if readErr != nil || string(got) != "keep" {
		t.Fatalf("existing destination changed: %q %v", got, readErr)
	}
}

func TestDownloadEntryPointShowsStaleConnection(t *testing.T) {
	app := NewApp()
	app.controller.UseTestPrinter("printer.local")
	app.saveDialog = func(string) (string, error) {
		app.controller.UseTestPrinter("printer.local")
		return filepath.Join(t.TempDir(), "clip.xcode"), nil
	}
	view, err := app.DownloadStoredFile("clip.xcode")
	if err == nil || !strings.Contains(view.DownloadMessage, "not for the current printer connection") {
		t.Fatalf("stale connection %q %v", view.DownloadMessage, err)
	}
}

func TestDownloadEntryPointShowsTransferFailure(t *testing.T) {
	app := NewApp()
	app.controller.UseTestPrinter("printer.local")
	app.controller.AttachStoredFiles(func(string) (interface {
		List(context.Context) printer.FileReport
		Download(context.Context, string, string, string, bool) (printer.DownloadResult, error)
	}, error) {
		return downloadFiles{err: os.ErrPermission}, nil
	})
	dest := filepath.Join(t.TempDir(), "saved.xcode")
	app.saveDialog = func(string) (string, error) { return dest, nil }
	view, err := app.DownloadStoredFile("clip.xcode")
	if err == nil || view.DownloadMessage == "" {
		t.Fatalf("transfer failure was silent: %q %v", view.DownloadMessage, err)
	}
	if _, statErr := os.Stat(dest); !os.IsNotExist(statErr) {
		t.Fatal("failed download published a destination")
	}
}

func TestFrontendDownloadBindingPassesFilenameOnly(t *testing.T) {
	mainTS, err := os.ReadFile(filepath.Join("frontend", "src", "main.ts"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(mainTS), "api().DownloadStoredFile(file.name)") {
		t.Fatal("frontend download callback does not pass the stored filename")
	}
	decl, err := os.ReadFile(filepath.Join("frontend", "wailsjs", "go", "main", "App.d.ts"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(decl), "export function DownloadStoredFile(arg1:string):Promise<desktop.View>;") {
		t.Fatal("download binding contract changed")
	}
	appGo, err := os.ReadFile("app.go")
	if err != nil {
		t.Fatal(err)
	}
	text := string(appGo)
	if !strings.Contains(text, "func (a *App) DownloadStoredFile(name string)") {
		t.Fatal("backend download entry point changed")
	}
	if !strings.Contains(text, "snap.Session, snap.Address") {
		t.Fatal("download entry point does not capture connection session and address")
	}
	if strings.Contains(text, "snap.Generation") {
		t.Fatal("download entry point used snapshot generation as connection identity")
	}
}

func TestDownloadEntryPointAfterConnectRefreshAndPolling(t *testing.T) {
	app, host := connectedDownloadApp(t)
	if _, err := app.RefreshStoredFiles(); err != nil {
		t.Fatal(err)
	}
	first := app.GetSnapshot()
	if first.Session == 0 {
		t.Fatal("connected snapshot session is 0")
	}
	if first.Session == first.Generation {
		t.Fatal("connection session was confused with snapshot generation")
	}
	time.Sleep(2100 * time.Millisecond)
	polled := app.GetSnapshot()
	if polled.Session != first.Session || polled.Address != first.Address {
		t.Fatalf("polling changed identity session %d/%d", first.Session, polled.Session)
	}
	if polled.Generation <= first.Generation {
		t.Fatalf("polling did not change snapshot generation %d -> %d", first.Generation, polled.Generation)
	}
	dir := t.TempDir()
	dest := filepath.Join(dir, "Phase8_7_Downloaded_Cable_Clip.xcode")
	app.saveDialog = func(string) (string, error) {
		time.Sleep(2100 * time.Millisecond)
		during := app.GetSnapshot()
		if during.Session != first.Session {
			t.Fatalf("dialog polling changed session %d -> %d", first.Session, during.Session)
		}
		return dest, nil
	}
	view, err := app.DownloadStoredFile("Phase7_CleanImport_Cable_Clip.xcode")
	if err != nil {
		t.Fatalf("download after polling: %v message %q host %s", err, view.DownloadMessage, host)
	}
	got, readErr := os.ReadFile(dest)
	if readErr != nil || string(got) != "payload" {
		t.Fatalf("saved %q %v", got, readErr)
	}
}

func TestDownloadEntryPointRejectsReconnectAndPrinterChange(t *testing.T) {
	app, host := connectedDownloadApp(t)
	if _, err := app.RefreshStoredFiles(); err != nil {
		t.Fatal(err)
	}
	dest := filepath.Join(t.TempDir(), "saved.xcode")
	app.saveDialog = func(string) (string, error) {
		app.Disconnect()
		if _, err := app.Connect(host); err != nil {
			t.Fatal(err)
		}
		return dest, nil
	}
	view, err := app.DownloadStoredFile("clip.xcode")
	if err == nil || !strings.Contains(view.DownloadMessage, "not for the current printer connection") {
		t.Fatalf("reconnect %q %v", view.DownloadMessage, err)
	}
	if _, statErr := os.Stat(dest); !os.IsNotExist(statErr) {
		t.Fatal("reconnect published a download")
	}

	app, host = connectedDownloadApp(t)
	other := filepath.Join(t.TempDir(), "other.xcode")
	app.saveDialog = func(string) (string, error) {
		if _, err := app.Connect("localhost"); err != nil {
			t.Fatal(err)
		}
		return other, nil
	}
	view, err = app.DownloadStoredFile("clip.xcode")
	if err == nil || !strings.Contains(view.DownloadMessage, "not for the current printer connection") {
		t.Fatalf("printer change %q %v host %s", view.DownloadMessage, err, host)
	}
}

func connectedDownloadApp(t *testing.T) (*App, string) {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body string
		switch r.URL.Path {
		case "/api/getState":
			body = `{"func":"getState","result":1}`
		case "/api/getPrintInfo":
			body = `{"func":"getPrintInfo","result":{"Model":"X-MAKER JOY AI+","Status":1,"Print_Status":1,"RecoveryPrint":false,"Message":"Printer is ready.","LastName":""}}`
		case "/api/getPrintTemp":
			body = `{"func":"getPrintTemp","result":{"ExtCurrent":22.1,"ExtTarget":0}}`
		case "/api/getPrintProgress":
			body = `{"func":"getPrintProgress","result":{"Status":1,"Progress":0,"TimeUsed":0,"TimeLeft":78272,"Z":0,"ExtTarget":0,"ExtCurrent":22.1}}`
		default:
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(server.Close)
	host, portText, err := net.SplitHostPort(strings.TrimPrefix(server.URL, "http://"))
	if err != nil {
		t.Fatal(err)
	}
	port := 0
	for _, c := range portText {
		port = port*10 + int(c-'0')
	}
	app := NewApp()
	t.Cleanup(app.controller.Shutdown)
	app.controller.AttachStatusFactory(func(string, int, time.Duration) (*printer.Client, error) {
		return printer.New(host, port, time.Second)
	})
	app.controller.AttachStoredFiles(func(string) (interface {
		List(context.Context) printer.FileReport
		Download(context.Context, string, string, string, bool) (printer.DownloadResult, error)
	}, error) {
		return downloadFiles{body: []byte("payload")}, nil
	})
	if _, err := app.Connect(host); err != nil {
		t.Fatal(err)
	}
	return app, host
}
