package desktop

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"openxmaker/internal/printer"
)

type scriptedFiles struct {
	report        printer.FileReport
	body          []byte
	err           error
	block         chan struct{}
	started       chan struct{}
	downloadBlock chan struct{}
	downloadStart chan struct{}
	beforeWrite   func(string)
	downloads     int
	mu            sync.Mutex
}

func (s *scriptedFiles) List(ctx context.Context) printer.FileReport {
	if s.started != nil {
		close(s.started)
		s.started = nil
	}
	if s.block != nil {
		select {
		case <-s.block:
		case <-ctx.Done():
			return printer.FileReport{InventoryErr: ctx.Err()}
		}
	}
	return s.report
}

func (s *scriptedFiles) Download(ctx context.Context, _, name, dest string, overwrite bool) (printer.DownloadResult, error) {
	s.mu.Lock()
	s.downloads++
	s.mu.Unlock()
	if s.downloadStart != nil {
		close(s.downloadStart)
		s.downloadStart = nil
	}
	if s.downloadBlock != nil {
		select {
		case <-s.downloadBlock:
		case <-ctx.Done():
			return printer.DownloadResult{}, ctx.Err()
		}
	}
	if s.beforeWrite != nil {
		s.beforeWrite(dest)
	}
	if s.err != nil {
		return printer.DownloadResult{}, s.err
	}
	if _, err := os.Stat(dest); err == nil && !overwrite {
		return printer.DownloadResult{}, os.ErrExist
	}
	if err := os.WriteFile(dest, s.body, 0o644); err != nil {
		return printer.DownloadResult{}, err
	}
	return printer.DownloadResult{Name: name, Bytes: int64(len(s.body)), SHA256: "ABC"}, nil
}

func TestStoredFileListEmptyFailedAndDisconnect(t *testing.T) {
	ctrl := prepareController(t)
	if _, err := ctrl.RefreshStoredFiles(); err == nil {
		t.Fatal("offline list accepted")
	}
	files := &scriptedFiles{report: printer.FileReport{Inventory: &printer.Inventory{}}}
	ctrl.filesFactory = func(string) (storedFilesClient, error) { return files, nil }
	ctrl.session = 1
	ctrl.sessionCtx = context.Background()
	ctrl.view.Connection = ConnectionConnected
	ctrl.view.Address = "printer.local"
	view, err := ctrl.RefreshStoredFiles()
	if err != nil || view.FilesState != "empty" {
		t.Fatalf("empty %+v %v", view.FilesState, err)
	}
	size := int64(12)
	files.report.Inventory = &printer.Inventory{Files: []printer.InventoryFile{{Name: "clip.xcode", Size: &size}}}
	view, err = ctrl.RefreshStoredFiles()
	if err != nil || view.FilesState != "current" || view.Files[0].Name != "clip.xcode" || view.Files[0].Size != "12 bytes" {
		t.Fatalf("list %+v %v", view.Files, err)
	}
	files.report.InventoryErr = context.DeadlineExceeded
	view, err = ctrl.RefreshStoredFiles()
	if err == nil || view.FilesState != "failed" || len(view.Files) != 0 {
		t.Fatalf("failed list %+v %v", view.FilesState, err)
	}
	ctrl.Disconnect()
	if ctrl.Snapshot().FilesState == "current" {
		t.Fatal("disconnected inventory still current")
	}
}

func TestConnectSnapshotSessionSurvivesPolling(t *testing.T) {
	mock := newMockPrinter(t, readyBodies())
	ctrl := testController(t, mock)
	files := &scriptedFiles{body: []byte("payload"), report: printer.FileReport{Inventory: &printer.Inventory{Files: []printer.InventoryFile{{Name: "clip.xcode"}}}}}
	ctrl.filesFactory = func(string) (storedFilesClient, error) { return files, nil }
	view, err := ctrl.Connect(mock.host)
	if err != nil {
		t.Fatal(err)
	}
	if view.Session == 0 || view.Session != ctrl.session {
		t.Fatalf("connected snapshot session %d controller session %d", view.Session, ctrl.session)
	}
	connected := view.Session
	if _, err := ctrl.RefreshStoredFiles(); err != nil {
		t.Fatal(err)
	}
	before := ctrl.Snapshot()
	ctrl.pollOnce(context.Background(), connected, mock.host)
	ctrl.pollOnce(context.Background(), connected, mock.host)
	after := ctrl.Snapshot()
	if after.Session != connected || after.Address != before.Address {
		t.Fatalf("polling changed identity session %d/%d address %q/%q", connected, after.Session, before.Address, after.Address)
	}
	if after.Generation <= before.Generation {
		t.Fatalf("polling did not advance snapshot generation %d -> %d", before.Generation, after.Generation)
	}
	dest := filepath.Join(t.TempDir(), "saved.xcode")
	got, err := ctrl.DownloadStoredFile("clip.xcode", dest, after.Session, after.Address)
	if err != nil {
		t.Fatalf("current selection rejected after polling: %v message %q", err, got.DownloadMessage)
	}
}

func TestReconnectInvalidatesCapturedDownloadIdentity(t *testing.T) {
	mock := newMockPrinter(t, readyBodies())
	ctrl := testController(t, mock)
	files := &scriptedFiles{body: []byte("payload"), report: printer.FileReport{Inventory: &printer.Inventory{Files: []printer.InventoryFile{{Name: "clip.xcode"}}}}}
	ctrl.filesFactory = func(string) (storedFilesClient, error) { return files, nil }
	view, err := ctrl.Connect(mock.host)
	if err != nil {
		t.Fatal(err)
	}
	capturedSession := view.Session
	capturedAddress := view.Address
	ctrl.Disconnect()
	if _, err := ctrl.Connect(mock.host); err != nil {
		t.Fatal(err)
	}
	dest := filepath.Join(t.TempDir(), "saved.xcode")
	got, err := ctrl.DownloadStoredFile("clip.xcode", dest, capturedSession, capturedAddress)
	if err == nil || !strings.Contains(got.DownloadMessage, "not for the current printer connection") {
		t.Fatalf("reconnect kept old selection: %q %v", got.DownloadMessage, err)
	}
	if _, statErr := os.Stat(dest); !os.IsNotExist(statErr) {
		t.Fatal("reconnect published a download")
	}
}

func TestDifferentPrinterInvalidatesCapturedDownloadIdentity(t *testing.T) {
	mock := newMockPrinter(t, readyBodies())
	ctrl := testController(t, mock)
	files := &scriptedFiles{body: []byte("payload")}
	ctrl.filesFactory = func(string) (storedFilesClient, error) { return files, nil }
	view, err := ctrl.Connect(mock.host)
	if err != nil {
		t.Fatal(err)
	}
	capturedSession := view.Session
	capturedAddress := view.Address
	if _, err := ctrl.Connect("localhost"); err != nil {
		t.Fatal(err)
	}
	dest := filepath.Join(t.TempDir(), "saved.xcode")
	got, err := ctrl.DownloadStoredFile("clip.xcode", dest, capturedSession, capturedAddress)
	if err == nil || !strings.Contains(got.DownloadMessage, "not for the current printer connection") {
		t.Fatalf("printer change kept old selection: %q %v", got.DownloadMessage, err)
	}
}

func TestStoredFileDownloadGuards(t *testing.T) {
	files := &scriptedFiles{body: []byte("payload")}
	ctrl := prepareController(t)
	ctrl.filesFactory = func(string) (storedFilesClient, error) { return files, nil }
	ctrl.session = 4
	ctrl.sessionCtx = context.Background()
	ctrl.view.Connection = ConnectionConnected
	ctrl.view.Address = "printer.local"
	dir := t.TempDir()
	dest := filepath.Join(dir, "clip.xcode")
	if _, err := ctrl.DownloadStoredFile("../clip.xcode", dest, 4, "printer.local"); err == nil {
		t.Fatal("unsafe name accepted")
	}
	if err := os.WriteFile(dest, []byte("old"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := ctrl.DownloadStoredFile("clip.xcode", dest, 4, "printer.local"); err == nil {
		t.Fatal("existing destination overwritten")
	}
	_ = os.Remove(dest)
	if _, err := ctrl.DownloadStoredFile("clip.xcode", dest, 3, "printer.local"); err == nil {
		t.Fatal("stale session accepted")
	}
	view, err := ctrl.DownloadStoredFile("clip.xcode", dest, 4, "printer.local")
	if err != nil || !strings.Contains(view.DownloadMessage, "not independently validated") {
		t.Fatalf("download %+v %v", view.DownloadMessage, err)
	}
	renamed := filepath.Join(dir, "Phase8_7_Downloaded_Cable_Clip.xcode")
	view, err = ctrl.DownloadStoredFile("clip.xcode", renamed, 4, "printer.local")
	if err != nil || !strings.Contains(view.DownloadMessage, "not independently validated") {
		t.Fatalf("renamed download %+v %v", view.DownloadMessage, err)
	}
	got, err := os.ReadFile(renamed)
	if err != nil || string(got) != "payload" {
		t.Fatalf("renamed file %q %v", got, err)
	}
	files.err = context.Canceled
	other := filepath.Join(dir, "other.xcode")
	if _, err := ctrl.DownloadStoredFile("other.xcode", other, 4, "printer.local"); err == nil {
		t.Fatal("canceled download succeeded")
	}
	if _, err := os.Stat(other); !os.IsNotExist(err) {
		t.Fatal("incomplete download remained")
	}
	leftovers, err := filepath.Glob(filepath.Join(dir, "openxmaker-download-*"))
	if err != nil || len(leftovers) != 0 {
		t.Fatalf("temporary directory remained: %v %v", leftovers, err)
	}
}

func TestDownloadStagesBesideDestination(t *testing.T) {
	dir := t.TempDir()
	dest := filepath.Join(dir, "clip.xcode")
	var staged string
	files := &scriptedFiles{body: []byte("payload")}
	files.beforeWrite = func(path string) { staged = path }
	ctrl := prepareController(t)
	ctrl.filesFactory = func(string) (storedFilesClient, error) { return files, nil }
	ctrl.session = 1
	ctrl.sessionCtx = context.Background()
	ctrl.view.Connection = ConnectionConnected
	ctrl.view.Address = "printer.local"
	if _, err := ctrl.DownloadStoredFile("clip.xcode", dest, 1, "printer.local"); err != nil {
		t.Fatal(err)
	}
	if filepath.Dir(filepath.Dir(staged)) != dir {
		t.Fatalf("staging path %s is not inside %s", staged, dir)
	}
	got, err := os.ReadFile(dest)
	if err != nil || string(got) != "payload" {
		t.Fatalf("published %q %v", got, err)
	}
	leftovers, err := filepath.Glob(filepath.Join(dir, "openxmaker-download-*"))
	if err != nil || len(leftovers) != 0 {
		t.Fatalf("temporary directory remained: %v %v", leftovers, err)
	}
}

func TestDownloadDoesNotRemoveForeignDestination(t *testing.T) {
	files := &scriptedFiles{body: []byte("payload")}
	ctrl := prepareController(t)
	ctrl.filesFactory = func(string) (storedFilesClient, error) { return files, nil }
	ctrl.session = 1
	ctrl.sessionCtx = context.Background()
	ctrl.view.Connection = ConnectionConnected
	ctrl.view.Address = "printer.local"
	dir := t.TempDir()
	dest := filepath.Join(dir, "clip.xcode")
	files.beforeWrite = func(string) {
		_ = os.WriteFile(dest, []byte("foreign"), 0o644)
	}
	if _, err := ctrl.DownloadStoredFile("clip.xcode", dest, 1, "printer.local"); err == nil {
		t.Fatal("foreign destination was replaced")
	}
	got, err := os.ReadFile(dest)
	if err != nil || string(got) != "foreign" {
		t.Fatalf("foreign destination changed: %q %v", got, err)
	}
	files.beforeWrite = nil
	files.err = context.Canceled
	other := filepath.Join(dir, "other.xcode")
	if err := os.WriteFile(other, []byte("keep"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := ctrl.DownloadStoredFile("other.xcode", other, 1, "printer.local"); err == nil {
		t.Fatal("existing destination accepted")
	}
	got, _ = os.ReadFile(other)
	if string(got) != "keep" {
		t.Fatal("unrelated destination was removed")
	}
}

func TestStaleInventoryDoesNotReplaceNewerConnection(t *testing.T) {
	started := make(chan struct{})
	release := make(chan struct{})
	files := &scriptedFiles{report: printer.FileReport{Inventory: &printer.Inventory{Files: []printer.InventoryFile{{Name: "old.xcode"}}}}, block: release, started: started}
	ctrl := prepareController(t)
	ctrl.filesFactory = func(string) (storedFilesClient, error) { return files, nil }
	ctrl.session = 1
	ctrl.sessionCtx = context.Background()
	ctrl.view.Connection = ConnectionConnected
	ctrl.view.Address = "printer.local"
	done := make(chan View, 1)
	go func() {
		view, _ := ctrl.RefreshStoredFiles()
		done <- view
	}()
	<-started
	if _, err := ctrl.RefreshStoredFiles(); err == nil {
		t.Fatal("overlapping refresh accepted")
	}
	ctrl.Disconnect()
	ctrl.session = 2
	ctrl.sessionCtx = context.Background()
	ctrl.view.Connection = ConnectionConnected
	ctrl.view.Address = "printer.local"
	ctrl.view.FilesState = "current"
	ctrl.view.Files = []StoredFileView{{Name: "new.xcode"}}
	close(release)
	<-done
	view := ctrl.Snapshot()
	if view.FilesState != "current" || len(view.Files) != 1 || view.Files[0].Name != "new.xcode" {
		t.Fatalf("stale inventory published: %+v", view.Files)
	}
}

func TestShutdownWaitsForStoredFileRefresh(t *testing.T) {
	started := make(chan struct{})
	release := make(chan struct{})
	files := &scriptedFiles{report: printer.FileReport{Inventory: &printer.Inventory{}}, block: release, started: started}
	ctrl := prepareController(t)
	ctrl.filesFactory = func(string) (storedFilesClient, error) { return files, nil }
	ctrl.session = 1
	ctrl.sessionCtx = context.Background()
	ctrl.view.Connection = ConnectionConnected
	ctrl.view.Address = "printer.local"
	go func() { _, _ = ctrl.RefreshStoredFiles() }()
	<-started
	finished := make(chan struct{})
	go func() {
		ctrl.Shutdown()
		close(finished)
	}()
	select {
	case <-finished:
		t.Fatal("shutdown returned before the file refresh finished")
	case <-time.After(100 * time.Millisecond):
	}
	close(release)
	select {
	case <-finished:
	case <-time.After(3 * time.Second):
		t.Fatal("shutdown did not wait for the file refresh")
	}
}

func TestCameraSnapshotValidation(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write(testJPEG(t, 32, 24))
	}))
	defer server.Close()
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	snap, err := fetchCameraSnapshot(ctx, newCameraClient(time.Second), server.URL)
	if err != nil || snap.Format != "jpeg" || snap.Width != 32 || snap.Height != 24 {
		t.Fatalf("jpeg %+v %v", snap, err)
	}
	bad := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("not-an-image"))
	}))
	defer bad.Close()
	if _, err := fetchCameraSnapshot(ctx, newCameraClient(time.Second), bad.URL); err == nil {
		t.Fatal("non-image accepted")
	}
	ctrl := prepareController(t)
	view := ctrl.SetCameraEnabled(true)
	if view.CameraEnabled || view.CameraState != "disconnected" {
		t.Fatalf("camera %+v", view.CameraMessage)
	}
}

func TestPreparedNameBeforePreflightAndReadyClearsActiveMessage(t *testing.T) {
	ctrl := prepareController(t)
	prepareTranslated(t, ctrl)
	view := ctrl.Snapshot()
	if view.PrintPrepared == "" || view.PrintPrepared == "—" {
		t.Fatalf("prepared name missing: %q", view.PrintPrepared)
	}
	if view.PrintVerified == "Stored and verified" {
		t.Fatal("prepared name implied stored verification")
	}
	ctrl.view.PrintState = "observed"
	ctrl.view.PrintFile = view.PrintPrepared
	ctrl.applySampleLocked(sample{ready: ReadyReady, readyText: "Ready", fields: displayFields{progress: "100%", elapsed: "426"}}, false)
	view = ctrl.Snapshot()
	if strings.Contains(view.PrintMessage, "active print") || view.PrintState != "ready_after" {
		t.Fatalf("active message remained: %s %s", view.PrintState, view.PrintMessage)
	}
	ctrl.ClearModel()
	if ctrl.Snapshot().PrintPrepared != "—" {
		t.Fatal("clear kept prepared name")
	}
}
