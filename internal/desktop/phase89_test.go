package desktop

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"openxmaker/internal/app"
	"openxmaker/internal/gcode"
	"openxmaker/internal/printer"
)

func translatedStoredBytes(t *testing.T) []byte {
	t.Helper()
	source, err := os.ReadFile(publicValidBarPath(t))
	if err != nil {
		t.Fatal(err)
	}
	output, _, err := gcode.Convert(source, gcode.Options{Machine: gcode.DefaultMachineLimits()})
	if err != nil {
		t.Fatal(err)
	}
	class, err := app.ClassifyPrintContent(output)
	if err != nil || class != app.PrintClassTranslated {
		t.Fatalf("translated fixture class %s %v", class, err)
	}
	return output
}

func reprintController(t *testing.T, files *scriptedFiles) *Controller {
	t.Helper()
	ctrl := prepareController(t)
	ctrl.filesFactory = func(string) (storedFilesClient, error) { return files, nil }
	ctrl.session = 1
	ctrl.sessionCtx = context.Background()
	ctrl.view.Connection = ConnectionConnected
	ctrl.view.Address = "printer.local"
	ctrl.view.Session = 1
	ctrl.view.Ready = ReadyReady
	ctrl.view.ReadyLabel = "Ready"
	ctrl.refreshPrintAvailabilityLocked()
	return ctrl
}

func inventoryFor(name string, size int64) printer.FileReport {
	return printer.FileReport{Inventory: &printer.Inventory{Files: []printer.InventoryFile{{Name: name, Size: &size}}}}
}

func TestPrepareStoredFileSuccessDoesNotUploadOrPrint(t *testing.T) {
	body := translatedStoredBytes(t)
	name := "Phase7_CleanImport_Cable_Clip.xcode"
	size := int64(len(body))
	files := &scriptedFiles{body: body, report: inventoryFor(name, size)}
	ctrl := reprintController(t, files)
	uploads := 0
	starts := 0
	ctrl.uploadFactory = func(string) app.TranslatedUploadDeps {
		uploads++
		return app.TranslatedUploadDeps{}
	}
	ctrl.printFactory = func(string) app.TranslatedStartDeps {
		starts++
		return app.TranslatedStartDeps{}
	}
	view, err := ctrl.PrepareStoredFile(name, 1, "printer.local")
	if err != nil {
		t.Fatal(err)
	}
	if view.ModelState != ModelPassed || view.ModelPreparedName != name || view.ModelSource != name {
		t.Fatalf("prepared %+v", view)
	}
	if view.ModelTime == unavailable || view.ModelFilament == unavailable {
		t.Fatalf("metadata %+v", view)
	}
	if !strings.Contains(view.ModelPreparedSize, "Retrieved from printer storage") {
		t.Fatalf("size label %q", view.ModelPreparedSize)
	}
	if view.PrintCanStart || view.PrintCanAuthorize || view.UploadCanSend {
		t.Fatalf("print or upload became ready without operator checks %+v", view)
	}
	if !view.PrintCanCheck {
		t.Fatal("print readiness check was not offered after stored-file preparation")
	}
	files.mu.Lock()
	downloads := files.downloads
	files.mu.Unlock()
	if uploads != 0 || starts != 0 || downloads != 1 {
		t.Fatalf("uploads %d starts %d downloads %d", uploads, starts, downloads)
	}
	gotName, gotSize, gotSHA, class, ok := ctrl.PreparedIdentity()
	if !ok || gotName != name || gotSize != size || gotSHA != app.PayloadSHA256(body) || class != app.PrintClassTranslated {
		t.Fatalf("identity %s %d %s %s %v", gotName, gotSize, gotSHA, class, ok)
	}
}

func TestPrepareStoredFileRejectsUnsupportedAndMalformed(t *testing.T) {
	native, err := os.ReadFile(filepath.Join("..", "..", "testdata", "public", "synthetic_native.xcode"))
	if err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		name string
		body []byte
		want string
	}{
		{"native.xcode", native, "native"},
		{"broken.xcode", []byte("not an xcode file"), "stored-file preparation failed"},
	}
	for _, tc := range cases {
		size := int64(len(tc.body))
		files := &scriptedFiles{body: tc.body, report: inventoryFor(tc.name, size)}
		ctrl := reprintController(t, files)
		view, err := ctrl.PrepareStoredFile(tc.name, 1, "printer.local")
		if err == nil || view.ModelState == ModelPassed || view.PrintCanCheck {
			t.Fatalf("%s accepted %+v %v", tc.name, view, err)
		}
		if !strings.Contains(strings.ToLower(view.ModelError+" "+err.Error()+" "+view.ModelStateLabel), strings.ToLower(tc.want)) &&
			!strings.Contains(strings.ToLower(view.ModelError+" "+err.Error()), "validation") &&
			!strings.Contains(strings.ToLower(view.ModelError+" "+err.Error()), "translated") {
			t.Fatalf("%s explanation %q %v", tc.name, view.ModelError, err)
		}
	}
}

func TestPrepareStoredFileDownloadFailureAndSizeMismatch(t *testing.T) {
	body := translatedStoredBytes(t)
	name := "clip.xcode"
	size := int64(len(body))
	files := &scriptedFiles{body: body, report: inventoryFor(name, size), err: context.Canceled}
	ctrl := reprintController(t, files)
	view, err := ctrl.PrepareStoredFile(name, 1, "printer.local")
	if err == nil || view.ModelState == ModelPassed {
		t.Fatalf("download failure accepted %+v %v", view, err)
	}

	wrong := size + 8
	files = &scriptedFiles{body: body, report: inventoryFor(name, wrong)}
	ctrl = reprintController(t, files)
	view, err = ctrl.PrepareStoredFile(name, 1, "printer.local")
	if err == nil || !strings.Contains(err.Error(), "inventory size") || view.ModelState == ModelPassed {
		t.Fatalf("size mismatch %+v %v", view.ModelError, err)
	}
}

func TestPrepareStoredFileRejectsDuplicateNames(t *testing.T) {
	body := translatedStoredBytes(t)
	name := "clip.xcode"
	size := int64(len(body))
	files := &scriptedFiles{body: body, report: printer.FileReport{Inventory: &printer.Inventory{Files: []printer.InventoryFile{
		{Name: name, Size: &size},
		{Name: name, Size: &size},
	}}}}
	ctrl := reprintController(t, files)
	view, err := ctrl.PrepareStoredFile(name, 1, "printer.local")
	if err == nil || !strings.Contains(err.Error(), "duplicated or ambiguous") || view.ModelState == ModelPassed {
		t.Fatalf("duplicate %+v %v", view.ModelError, err)
	}
	files.mu.Lock()
	downloads := files.downloads
	files.mu.Unlock()
	if downloads != 0 {
		t.Fatal("duplicate inventory still downloaded")
	}
}

func TestPrepareStoredFileSelectionChangeDiscardsStaleResult(t *testing.T) {
	body := translatedStoredBytes(t)
	first := "first.xcode"
	second := "second.xcode"
	size := int64(len(body))
	files := &scriptedFiles{body: body, report: printer.FileReport{Inventory: &printer.Inventory{Files: []printer.InventoryFile{
		{Name: first, Size: &size},
		{Name: second, Size: &size},
	}}}}
	ctrl := reprintController(t, files)
	started := make(chan struct{})
	release := make(chan struct{})
	ctrl.reprintHook = func(ctx context.Context) {
		close(started)
		select {
		case <-release:
		case <-ctx.Done():
		}
	}
	done := make(chan error, 1)
	go func() {
		_, err := ctrl.PrepareStoredFile(first, 1, "printer.local")
		done <- err
	}()
	<-started
	ctrl.reprintHook = nil
	view, err := ctrl.PrepareStoredFile(second, 1, "printer.local")
	if err != nil || view.ModelPreparedName != second {
		t.Fatalf("second selection %+v %v", view.ModelPreparedName, err)
	}
	close(release)
	if err := <-done; err == nil {
		t.Fatal("stale stored-file preparation succeeded")
	}
	if ctrl.Snapshot().ModelPreparedName != second {
		t.Fatalf("stale result replaced newer selection %q", ctrl.Snapshot().ModelPreparedName)
	}
}

func TestPrepareStoredFileDisconnectEndpointAndShutdown(t *testing.T) {
	body := translatedStoredBytes(t)
	name := "clip.xcode"
	size := int64(len(body))

	files := &scriptedFiles{body: body, report: inventoryFor(name, size)}
	ctrl := reprintController(t, files)
	started := make(chan struct{})
	release := make(chan struct{})
	ctrl.reprintHook = func(context.Context) {
		close(started)
		<-release
	}
	done := make(chan error, 1)
	go func() {
		_, err := ctrl.PrepareStoredFile(name, 1, "printer.local")
		done <- err
	}()
	<-started
	ctrl.Disconnect()
	close(release)
	if err := <-done; err == nil {
		t.Fatal("disconnect kept stored-file preparation")
	}
	if ctrl.Snapshot().ModelState == ModelPassed {
		t.Fatal("disconnected preparation installed a model")
	}

	files = &scriptedFiles{body: body, report: inventoryFor(name, size)}
	ctrl = reprintController(t, files)
	started = make(chan struct{})
	release = make(chan struct{})
	ctrl.reprintHook = func(context.Context) {
		close(started)
		<-release
	}
	done = make(chan error, 1)
	go func() {
		_, err := ctrl.PrepareStoredFile(name, 1, "printer.local")
		done <- err
	}()
	<-started
	ctrl.UseTestPrinter("other.local")
	close(release)
	if err := <-done; err == nil {
		t.Fatal("endpoint replacement kept stored-file preparation")
	}
	if ctrl.Snapshot().ModelState == ModelPassed {
		t.Fatal("replaced endpoint installed a model")
	}

	files = &scriptedFiles{body: body, report: inventoryFor(name, size)}
	ctrl = reprintController(t, files)
	started = make(chan struct{})
	release = make(chan struct{})
	ctrl.reprintHook = func(context.Context) {
		close(started)
		<-release
	}
	done = make(chan error, 1)
	go func() {
		_, err := ctrl.PrepareStoredFile(name, 1, "printer.local")
		done <- err
	}()
	<-started
	shutdownDone := make(chan struct{})
	go func() {
		ctrl.Shutdown()
		close(shutdownDone)
	}()
	select {
	case <-shutdownDone:
		t.Fatal("shutdown returned before stored-file preparation finished")
	case <-time.After(50 * time.Millisecond):
	}
	close(release)
	<-done
	select {
	case <-shutdownDone:
	case <-time.After(2 * time.Second):
		t.Fatal("shutdown did not wait for stored-file preparation")
	}
}

func TestPrepareStoredFileInvalidatesPrintAuthorization(t *testing.T) {
	body := translatedStoredBytes(t)
	name := "clip.xcode"
	other := "other.xcode"
	size := int64(len(body))
	files := &scriptedFiles{body: body, report: printer.FileReport{Inventory: &printer.Inventory{Files: []printer.InventoryFile{
		{Name: name, Size: &size},
		{Name: other, Size: &size},
	}}}}
	state, info := readyUploadState()
	script := &scriptedStart{state: state, info: info, names: []string{name}, download: append([]byte(nil), body...), ack: printer.StartAck{Outcome: printer.StartAckAcknowledged, Message: "Start print done."}}
	ctrl := reprintController(t, files)
	ctrl.printFactory = func(string) app.TranslatedStartDeps { return script.deps() }
	if _, err := ctrl.PrepareStoredFile(name, 1, "printer.local"); err != nil {
		t.Fatal(err)
	}
	view, err := ctrl.CheckPrintReadiness()
	if err != nil || !view.PrintCanAuthorize {
		t.Fatalf("preflight %+v %v", view.PrintMessage, err)
	}
	view, err = ctrl.AuthorizePrint(view.PrintPreflight, true)
	if err != nil || !view.PrintCanStart {
		t.Fatalf("authorize %+v %v", view, err)
	}
	view, err = ctrl.PrepareStoredFile(other, 1, "printer.local")
	if err != nil {
		t.Fatal(err)
	}
	if view.PrintCanStart || view.PrintCanAuthorize || view.PrintPreflight != 0 {
		t.Fatalf("authorization survived stored-file replacement %+v", view)
	}
	if script.starts != 0 {
		t.Fatal("stored-file preparation started a print")
	}
}

func TestStoredContentChangeBeforePrintStart(t *testing.T) {
	body := translatedStoredBytes(t)
	name := "clip.xcode"
	size := int64(len(body))
	files := &scriptedFiles{body: body, report: inventoryFor(name, size)}
	state, info := readyUploadState()
	changed := append([]byte(nil), body...)
	changed[len(changed)-1] ^= 0xff
	script := &scriptedStart{state: state, info: info, names: []string{name}, download: changed}
	ctrl := reprintController(t, files)
	ctrl.printFactory = func(string) app.TranslatedStartDeps { return script.deps() }
	if _, err := ctrl.PrepareStoredFile(name, 1, "printer.local"); err != nil {
		t.Fatal(err)
	}
	view, err := ctrl.CheckPrintReadiness()
	if err == nil || view.PrintCanAuthorize || view.PrintCanStart {
		t.Fatalf("changed stored content accepted %+v %v", view.PrintMessage, err)
	}
	if script.starts != 0 {
		t.Fatal("changed stored content started a print")
	}
}

func TestPrepareStoredFilePreservesDownload(t *testing.T) {
	body := translatedStoredBytes(t)
	name := "clip.xcode"
	size := int64(len(body))
	files := &scriptedFiles{body: body, report: inventoryFor(name, size)}
	ctrl := reprintController(t, files)
	if _, err := ctrl.PrepareStoredFile(name, 1, "printer.local"); err != nil {
		t.Fatal(err)
	}
	dest := filepath.Join(t.TempDir(), "saved.xcode")
	view, err := ctrl.DownloadStoredFile(name, dest, 1, "printer.local")
	if err != nil || !strings.Contains(view.DownloadMessage, "not independently validated") {
		t.Fatalf("download %+v %v", view.DownloadMessage, err)
	}
	got, err := os.ReadFile(dest)
	if err != nil || string(got) != string(body) {
		t.Fatalf("downloaded bytes changed %v", err)
	}
}

func TestPrepareStoredFileRejectsActivePrintAndUncertainStates(t *testing.T) {
	body := translatedStoredBytes(t)
	name := "clip.xcode"
	size := int64(len(body))
	cases := []struct {
		name  string
		setup func(*Controller)
		want  string
	}{
		{"acknowledged", func(ctrl *Controller) { ctrl.view.PrintState = "acknowledged" }, "active print"},
		{"observed", func(ctrl *Controller) { ctrl.view.PrintState = "observed" }, "active print"},
		{"in_progress", func(ctrl *Controller) { ctrl.view.PrintState = "in_progress" }, "active print"},
		{"printing", func(ctrl *Controller) {
			ctrl.printerPrinting = true
			ctrl.view.PrinterPrinting = true
			ctrl.view.Ready = ReadyNotReady
		}, "printing"},
		{"stale", func(ctrl *Controller) {
			ctrl.view.Stale = true
			ctrl.view.Ready = ReadyStale
		}, "stale or unknown"},
		{"unknown", func(ctrl *Controller) { ctrl.view.Ready = ReadyUnknown }, "stale or unknown"},
		{"uncertain", func(ctrl *Controller) {
			ctrl.view.PrintState = "uncertain"
			ctrl.view.PrintUncertain = true
			ctrl.printAttempt = &printAttempt{state: "uncertain", name: name, endpoint: "printer.local"}
		}, "uncertain"},
	}
	for _, tc := range cases {
		files := &scriptedFiles{body: body, report: inventoryFor(name, size)}
		ctrl := reprintController(t, files)
		ctrl.view.DownloadMessage = "Downloaded clip.xcode, 12 bytes. This file is not independently validated."
		attempt := ctrl.printAttempt
		history := ctrl.view.PrintHistory
		tc.setup(ctrl)
		view, err := ctrl.PrepareStoredFile(name, 1, "printer.local")
		if err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Fatalf("%s accepted %+v %v", tc.name, view.DownloadMessage, err)
		}
		if view.DownloadMessage == "Downloaded clip.xcode, 12 bytes. This file is not independently validated." || view.DownloadMessage == "" {
			t.Fatalf("%s rejection was hidden by previous download message %q", tc.name, view.DownloadMessage)
		}
		if view.ModelState == ModelPassed {
			t.Fatalf("%s prepared a model", tc.name)
		}
		files.mu.Lock()
		downloads := files.downloads
		files.mu.Unlock()
		if downloads != 0 {
			t.Fatalf("%s downloaded during a blocked state", tc.name)
		}
		if tc.name == "uncertain" && (ctrl.printAttempt == nil || ctrl.printAttempt.state != "uncertain" || ctrl.view.PrintHistory != history) {
			t.Fatalf("uncertain identity was not preserved %+v", ctrl.printAttempt)
		}
		if attempt != nil && tc.name != "uncertain" && ctrl.printAttempt != attempt {
			t.Fatalf("%s replaced print attempt identity", tc.name)
		}
	}
}

func TestPrepareStoredFileRejectsStaleInventorySelection(t *testing.T) {
	body := translatedStoredBytes(t)
	name := "clip.xcode"
	size := int64(len(body))
	files := &scriptedFiles{body: body, report: inventoryFor(name, size)}
	ctrl := reprintController(t, files)
	ctrl.UseTestPrinter("other.local")
	ctrl.view.Ready = ReadyReady
	view, err := ctrl.PrepareStoredFile(name, 1, "printer.local")
	if err == nil || !strings.Contains(err.Error(), "not for the current printer connection") {
		t.Fatalf("stale inventory selection accepted %+v %v", view, err)
	}
	if view.ModelState == ModelPassed || view.DownloadMessage == "" {
		t.Fatalf("stale selection feedback %+v", view)
	}
	files.mu.Lock()
	downloads := files.downloads
	files.mu.Unlock()
	if downloads != 0 {
		t.Fatal("stale inventory selection downloaded from the replacement printer")
	}
}

func TestPrepareStoredFileSupersedeCancelsAndKeepsOwnership(t *testing.T) {
	body := translatedStoredBytes(t)
	first := "first.xcode"
	second := "second.xcode"
	size := int64(len(body))
	files := &scriptedFiles{body: body, report: printer.FileReport{Inventory: &printer.Inventory{Files: []printer.InventoryFile{
		{Name: first, Size: &size},
		{Name: second, Size: &size},
	}}}}
	ctrl := reprintController(t, files)
	started := make(chan struct{})
	ctrl.reprintHook = func(ctx context.Context) {
		close(started)
		<-ctx.Done()
	}
	done := make(chan error, 1)
	go func() {
		_, err := ctrl.PrepareStoredFile(first, 1, "printer.local")
		done <- err
	}()
	<-started
	if _, err := ctrl.DownloadStoredFile(first, filepath.Join(t.TempDir(), "blocked.xcode"), 1, "printer.local"); err == nil {
		t.Fatal("download proceeded while superseded preparation was still active")
	}
	ctrl.reprintHook = nil
	view, err := ctrl.PrepareStoredFile(second, 1, "printer.local")
	if err != nil || view.ModelPreparedName != second {
		t.Fatalf("second selection %+v %v", view.ModelPreparedName, err)
	}
	if err := <-done; err == nil {
		t.Fatal("superseded preparation succeeded")
	}
	if ctrl.Snapshot().ModelPreparedName != second {
		t.Fatalf("stale worker replaced newer selection %q", ctrl.Snapshot().ModelPreparedName)
	}
	if ctrl.filesBusy {
		t.Fatal("completed preparations left stored-file ownership busy")
	}
	dest := filepath.Join(t.TempDir(), "after.xcode")
	if _, err := ctrl.DownloadStoredFile(second, dest, 1, "printer.local"); err != nil {
		t.Fatalf("download after supersession: %v", err)
	}
}

func TestPrepareStoredFileAllowsDownloadWhilePrinting(t *testing.T) {
	body := translatedStoredBytes(t)
	name := "clip.xcode"
	size := int64(len(body))
	files := &scriptedFiles{body: body, report: inventoryFor(name, size)}
	ctrl := reprintController(t, files)
	ctrl.view.PrintState = "observed"
	ctrl.printerPrinting = true
	ctrl.view.PrinterPrinting = true
	ctrl.view.Ready = ReadyNotReady
	if _, err := ctrl.PrepareStoredFile(name, 1, "printer.local"); err == nil {
		t.Fatal("print preparation accepted during observed printing")
	}
	dest := filepath.Join(t.TempDir(), "saved.xcode")
	if _, err := ctrl.DownloadStoredFile(name, dest, 1, "printer.local"); err != nil {
		t.Fatalf("download blocked during printing: %v", err)
	}
}
