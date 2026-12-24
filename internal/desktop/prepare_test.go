package desktop

import (
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"openxmaker/internal/app"
	"openxmaker/internal/gcode"
	"openxmaker/internal/printer"
)

func TestInspectGcodeSelection(t *testing.T) {
	ctrl := prepareController(t)
	path := publicValidBarPath(t)
	view, err := ctrl.SelectModel(path)
	if err != nil {
		t.Fatal(err)
	}
	if view.ModelState != ModelSelected || view.ModelKind != "gcode" {
		t.Fatalf("%+v", view)
	}
	if view.ModelSource != filepath.Base(path) {
		t.Fatalf("source %q", view.ModelSource)
	}
	if view.Connection != ConnectionDisconnected {
		t.Fatalf("printer state changed %+v", view)
	}
	if view.ModelCanConvert != true || view.ModelCanSave {
		t.Fatalf("actions %+v", view)
	}
}

func TestConvertAndIndependentValidation(t *testing.T) {
	ctrl := prepareController(t)
	if _, err := ctrl.SelectModel(publicValidBarPath(t)); err != nil {
		t.Fatal(err)
	}
	view, err := ctrl.ConvertAndValidate()
	if err != nil {
		t.Fatal(err)
	}
	if view.ModelState != ModelPassed || view.ModelConversion != "Conversion succeeded" || view.ModelValidation != "Validation passed" {
		t.Fatalf("%+v", view)
	}
	if view.ModelDimensions == unavailable || view.ModelLayers == unavailable || view.ModelTime == unavailable {
		t.Fatalf("metadata %+v", view)
	}
	if !strings.Contains(view.ModelDetails, "Independent validation: passed") {
		t.Fatalf("details %s", view.ModelDetails)
	}
	if strings.Contains(strings.ToLower(view.ModelPreparedSize), "uploaded") && !strings.Contains(view.ModelPreparedSize, "not uploaded") {
		t.Fatalf("prepared size wording %q", view.ModelPreparedSize)
	}
	name, size, sha, class, ok := ctrl.PreparedIdentity()
	if !ok || name == "" || size <= 0 || sha == "" || class == "" {
		t.Fatalf("identity %s %d %s %s %v", name, size, sha, class, ok)
	}
	if view.Connection != ConnectionDisconnected {
		t.Fatal("preparation required a printer connection")
	}
}

func TestExistingXcodeValidation(t *testing.T) {
	ctrl := prepareController(t)
	if _, err := ctrl.SelectModel(publicValidBarPath(t)); err != nil {
		t.Fatal(err)
	}
	if _, err := ctrl.ConvertAndValidate(); err != nil {
		t.Fatal(err)
	}
	_, size, sha, _, ok := ctrl.PreparedIdentity()
	if !ok {
		t.Fatal("missing prepared identity")
	}
	out := filepath.Join(t.TempDir(), "prepared.xcode")
	if _, err := ctrl.ExportPrepared(out); err != nil {
		t.Fatal(err)
	}

	other := prepareController(t)
	view, err := other.SelectModel(out)
	if err != nil {
		t.Fatal(err)
	}
	if view.ModelKind != "xcode" || view.ModelState != ModelSelected || view.ModelCanSave {
		t.Fatalf("xcode selection %+v", view)
	}
	view, err = other.ValidateSelected()
	if err != nil {
		t.Fatal(err)
	}
	if view.ModelState != ModelPassed || view.ModelConversion != "Not converted" {
		t.Fatalf("%+v", view)
	}
	gotName, gotSize, gotSHA, _, ok := other.PreparedIdentity()
	if !ok || gotSize != size || gotSHA != sha || gotName == "" {
		t.Fatalf("xcode identity %s %d %s", gotName, gotSize, gotSHA)
	}
}

func TestRejectUnsupportedMalformedAndOversized(t *testing.T) {
	ctrl := prepareController(t)
	dir := t.TempDir()

	missing := filepath.Join(dir, "missing.gcode")
	if _, err := ctrl.SelectModel(missing); err == nil {
		t.Fatal("missing file accepted")
	}

	empty := filepath.Join(dir, "empty.gcode")
	if err := os.WriteFile(empty, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := ctrl.SelectModel(empty); err == nil {
		t.Fatal("empty file accepted")
	}

	unsupported := filepath.Join(dir, "model.stl")
	if err := os.WriteFile(unsupported, []byte("solid"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := ctrl.SelectModel(unsupported); err == nil {
		t.Fatal("unsupported file accepted")
	}

	malformed := filepath.Join(dir, "bad.gcode")
	if err := os.WriteFile(malformed, []byte("this is not orca gcode\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := ctrl.SelectModel(malformed); err != nil {
		t.Fatal(err)
	}
	view, err := ctrl.ConvertAndValidate()
	if err == nil || view.ModelState == ModelPassed || view.ModelCanSave {
		t.Fatalf("malformed gcode accepted %+v %v", view, err)
	}
	if view.ModelError == "" {
		t.Fatal("malformed failure was not explained")
	}

	badXcode := filepath.Join(dir, "bad.xcode")
	if err := os.WriteFile(badXcode, []byte(";Generated with X-MAKER Slicer.\r\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := ctrl.SelectModel(badXcode); err != nil {
		t.Fatal(err)
	}
	view, err = ctrl.ValidateSelected()
	if err == nil || view.ModelState == ModelPassed || view.ModelCanSave {
		t.Fatalf("malformed xcode accepted %+v %v", view, err)
	}

	huge := filepath.Join(dir, "huge.gcode")
	if err := os.WriteFile(huge, make([]byte, gcode.MaxInputBytes+1), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := ctrl.SelectModel(huge); err == nil || !strings.Contains(err.Error(), "oversized") {
		t.Fatalf("oversized %v", err)
	}
}

func TestPreparedIdentityAndSourceModification(t *testing.T) {
	ctrl := prepareController(t)
	dir := t.TempDir()
	src := filepath.Join(dir, "cube.gcode")
	original, err := os.ReadFile(publicValidBarPath(t))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(src, original, 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := ctrl.SelectModel(src); err != nil {
		t.Fatal(err)
	}
	if _, err := ctrl.ConvertAndValidate(); err != nil {
		t.Fatal(err)
	}
	_, size, sha, _, ok := ctrl.PreparedIdentity()
	if !ok {
		t.Fatal("missing identity")
	}
	if err := os.WriteFile(src, []byte("changed after preparation\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	_, sizeAfter, shaAfter, _, ok := ctrl.PreparedIdentity()
	if !ok || sizeAfter != size || shaAfter != sha {
		t.Fatal("prepared identity changed after source modification")
	}
	out := filepath.Join(dir, "out.xcode")
	if _, err := ctrl.ExportPrepared(out); err != nil {
		t.Fatal(err)
	}
	written, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	if int64(len(written)) != size || app.PayloadSHA256(written) != sha {
		t.Fatal("export did not use the retained validated bytes")
	}
}

func TestSelectionReplacementClearAndStaleResult(t *testing.T) {
	ctrl := prepareController(t)
	if _, err := ctrl.SelectModel(publicValidBarPath(t)); err != nil {
		t.Fatal(err)
	}
	if _, err := ctrl.ConvertAndValidate(); err != nil {
		t.Fatal(err)
	}
	other := filepath.Join(t.TempDir(), "other.gcode")
	if err := os.WriteFile(other, []byte("replacement\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	view, err := ctrl.SelectModel(other)
	if err != nil {
		t.Fatal(err)
	}
	if view.ModelState != ModelSelected || view.ModelCanSave || view.ModelPreparedName != unavailable {
		t.Fatalf("replacement kept prepared result %+v", view)
	}
	if _, _, _, _, ok := ctrl.PreparedIdentity(); ok {
		t.Fatal("prepared identity survived replacement")
	}

	view = ctrl.ClearModel()
	if view.ModelState != ModelNone || view.ModelCanClear || view.ModelSource != unavailable {
		t.Fatalf("clear %+v", view)
	}

	if _, err := ctrl.SelectModel(publicValidBarPath(t)); err != nil {
		t.Fatal(err)
	}
	started := make(chan struct{})
	release := make(chan struct{})
	ctrl.prepareHook = func() {
		close(started)
		<-release
	}
	done := make(chan View, 1)
	go func() {
		view, _ := ctrl.ConvertAndValidate()
		done <- view
	}()
	<-started
	if _, err := ctrl.SelectModel(other); err != nil {
		t.Fatal(err)
	}
	close(release)
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("stale conversion did not finish")
	}
	view = ctrl.Snapshot()
	if view.ModelSource != "other.gcode" || view.ModelState == ModelPassed || view.ModelCanSave {
		t.Fatalf("stale conversion overwrote newer selection %+v", view)
	}
}

func TestOverlappingConversionRejected(t *testing.T) {
	ctrl := prepareController(t)
	if _, err := ctrl.SelectModel(publicValidBarPath(t)); err != nil {
		t.Fatal(err)
	}
	started := make(chan struct{})
	release := make(chan struct{})
	ctrl.prepareHook = func() {
		close(started)
		<-release
	}
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		_, _ = ctrl.ConvertAndValidate()
	}()
	<-started
	if _, err := ctrl.ConvertAndValidate(); err == nil {
		t.Fatal("overlapping conversion accepted")
	}
	close(release)
	wg.Wait()
	if ctrl.Snapshot().ModelState != ModelPassed {
		t.Fatalf("%+v", ctrl.Snapshot())
	}
}

func TestModelStateIndependentOfPrinterConnection(t *testing.T) {
	mock := newMockPrinter(t, readyBodies())
	ctrl := testController(t, mock)
	if _, err := ctrl.SelectModel(publicValidBarPath(t)); err != nil {
		t.Fatal(err)
	}
	if _, err := ctrl.ConvertAndValidate(); err != nil {
		t.Fatal(err)
	}
	_, size, sha, _, ok := ctrl.PreparedIdentity()
	if !ok {
		t.Fatal("missing prepared result")
	}
	if _, err := ctrl.Connect(mock.host); err != nil {
		t.Fatal(err)
	}
	view := ctrl.Snapshot()
	if view.Connection != ConnectionConnected || view.ModelState != ModelPassed {
		t.Fatalf("connect cleared model %+v", view)
	}
	ctrl.Disconnect()
	view = ctrl.Snapshot()
	if view.Connection != ConnectionDisconnected || view.ModelState != ModelPassed {
		t.Fatalf("disconnect cleared model %+v", view)
	}
	_, sizeAfter, shaAfter, _, ok := ctrl.PreparedIdentity()
	if !ok || sizeAfter != size || shaAfter != sha {
		t.Fatal("printer session changed prepared identity")
	}
	if mock.calls.Load() == 0 {
		t.Fatal("connect did not use the mock printer")
	}
}

func TestExportFailureAndNoSilentOverwrite(t *testing.T) {
	ctrl := prepareController(t)
	if _, err := ctrl.SelectModel(publicValidBarPath(t)); err != nil {
		t.Fatal(err)
	}
	if _, err := ctrl.ConvertAndValidate(); err != nil {
		t.Fatal(err)
	}
	_, size, sha, _, _ := ctrl.PreparedIdentity()
	dir := t.TempDir()
	existing := filepath.Join(dir, "exists.xcode")
	if err := os.WriteFile(existing, []byte("keep-me"), 0o644); err != nil {
		t.Fatal(err)
	}
	view, err := ctrl.ExportPrepared(existing)
	if err == nil {
		t.Fatal("existing destination overwritten")
	}
	kept, readErr := os.ReadFile(existing)
	if readErr != nil || string(kept) != "keep-me" {
		t.Fatalf("destination changed %q %v", kept, readErr)
	}
	if view.ModelState != ModelPassed {
		t.Fatalf("export failure cleared result %+v", view)
	}
	_, sizeAfter, shaAfter, _, ok := ctrl.PreparedIdentity()
	if !ok || sizeAfter != size || shaAfter != sha {
		t.Fatal("export failure changed prepared identity")
	}

	missingDir := filepath.Join(dir, "no-such-dir", "out.xcode")
	view, err = ctrl.ExportPrepared(missingDir)
	if err == nil || view.ModelState != ModelPassed {
		t.Fatalf("failed export %+v %v", view, err)
	}
}

func TestExportBoundToPreparedIdentity(t *testing.T) {
	ctrl := prepareController(t)
	if _, err := ctrl.SelectModel(publicValidBarPath(t)); err != nil {
		t.Fatal(err)
	}
	if _, err := ctrl.ConvertAndValidate(); err != nil {
		t.Fatal(err)
	}
	auth, err := ctrl.BeginPreparedExport()
	if err != nil || auth.Name() == "" || len(auth.payload) == 0 {
		t.Fatal(err)
	}
	firstDetails := ctrl.Snapshot().ModelDetails
	other := filepath.Join(t.TempDir(), "other.gcode")
	if err := os.WriteFile(other, []byte("replacement\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := ctrl.SelectModel(other); err != nil {
		t.Fatal(err)
	}
	if _, err := ctrl.ConvertAndValidate(); err == nil {
		t.Fatal("replacement gcode unexpectedly validated")
	}
	replaced := ctrl.Snapshot()
	out := filepath.Join(t.TempDir(), "stale.xcode")
	view, err := ctrl.CommitPreparedExport(out, auth)
	if err == nil {
		t.Fatal("stale export was accepted")
	}
	if _, statErr := os.Stat(out); !os.IsNotExist(statErr) {
		t.Fatalf("stale export wrote a file: %v", statErr)
	}
	if view.ModelState != replaced.ModelState || view.ModelError != replaced.ModelError || view.ModelDetails != replaced.ModelDetails || view.ModelValidation != replaced.ModelValidation {
		t.Fatalf("stale export changed newer state\nbefore %+v\nafter %+v", replaced, view)
	}
	if strings.Contains(view.ModelDetails, "Independent validation: passed") {
		t.Fatalf("failed replacement kept successful details: %s", view.ModelDetails)
	}
	if strings.Contains(firstDetails, "Independent validation: passed") && view.ModelDetails == firstDetails {
		t.Fatal("newer model kept the previous validation details")
	}

	if _, err := ctrl.SelectModel(publicValidBarPath(t)); err != nil {
		t.Fatal(err)
	}
	if _, err := ctrl.ConvertAndValidate(); err != nil {
		t.Fatal(err)
	}
	current, err := ctrl.BeginPreparedExport()
	if err != nil {
		t.Fatal(err)
	}
	ctrl.exportHook = func() {
		ctrl.ClearModel()
	}
	replacedOut := filepath.Join(t.TempDir(), "during-write.xcode")
	view, err = ctrl.CommitPreparedExport(replacedOut, current)
	written, readErr := os.ReadFile(replacedOut)
	if readErr != nil {
		t.Fatal(readErr)
	}
	if int64(len(written)) != current.size || app.PayloadSHA256(written) != current.sha256 {
		t.Fatal("export did not write the captured payload")
	}
	if view.ModelState != ModelNone || view.ModelError != "" || view.ModelValidation != unavailable {
		t.Fatalf("export after clear overwrote the cleared model %+v %v", view, err)
	}
}

func TestSelectionClearsPreviousModelDisplay(t *testing.T) {
	ctrl := prepareController(t)
	if _, err := ctrl.SelectModel(publicValidBarPath(t)); err != nil {
		t.Fatal(err)
	}
	passed, err := ctrl.ConvertAndValidate()
	if err != nil {
		t.Fatal(err)
	}
	if passed.ModelDimensions == unavailable || !strings.Contains(passed.ModelDetails, "Independent validation: passed") {
		t.Fatalf("expected populated success %+v", passed)
	}
	other := filepath.Join(t.TempDir(), "other.gcode")
	if err := os.WriteFile(other, []byte("replacement\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	seen := make(chan View, 1)
	ctrl.inspectHook = func() {
		seen <- ctrl.Snapshot()
	}
	done := make(chan View, 1)
	go func() {
		view, err := ctrl.SelectModel(other)
		if err != nil {
			t.Errorf("select replacement: %v", err)
		}
		done <- view
	}()
	var inspecting View
	select {
	case inspecting = <-seen:
	case <-time.After(5 * time.Second):
		t.Fatal("selection did not publish the inspecting state")
	}
	if inspecting.ModelState != ModelInspecting || inspecting.ModelSource != unavailable || inspecting.ModelDimensions != unavailable || inspecting.ModelDetails != unavailable || inspecting.ModelPreparedName != unavailable || inspecting.ModelValidation != unavailable || inspecting.ModelConversion != unavailable {
		t.Fatalf("inspecting state kept previous model %+v", inspecting)
	}
	if !inspecting.ModelBusy {
		t.Fatal("inspecting state was not busy")
	}
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("replacement selection did not finish")
	}

	view, err := ctrl.ConvertAndValidate()
	if err == nil || strings.Contains(view.ModelDetails, "Independent validation: passed") || view.ModelCanSave {
		t.Fatalf("repeated failure kept successful details %+v %v", view, err)
	}

	if _, err := ctrl.SelectModel(publicValidBarPath(t)); err != nil {
		t.Fatal(err)
	}
	started := make(chan struct{})
	release := make(chan struct{})
	ctrl.prepareHook = func() {
		close(started)
		<-release
	}
	go func() {
		_, _ = ctrl.ConvertAndValidate()
	}()
	<-started
	before := ctrl.Snapshot().Generation
	ctrl.inspectHook = nil
	if _, err := ctrl.SelectModel(other); err != nil {
		t.Fatal(err)
	}
	selectedGen := ctrl.Snapshot().Generation
	if selectedGen <= before {
		t.Fatalf("selection did not advance generation %d to %d", before, selectedGen)
	}
	close(release)
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		view = ctrl.Snapshot()
		if !view.ModelBusy && view.ModelSource == "other.gcode" {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	view = ctrl.Snapshot()
	if view.ModelBusy || view.ModelState == ModelPassed || view.Generation <= selectedGen {
		t.Fatalf("stale preparation left busy state inconsistent %+v", view)
	}
}

func prepareController(t *testing.T) *Controller {
	t.Helper()
	ctrl := NewController(filepath.Join(t.TempDir(), "settings.json"), func(string, int, time.Duration) (*printer.Client, error) {
		t.Fatal("model preparation contacted a printer")
		return nil, nil
	})
	t.Cleanup(ctrl.Shutdown)
	return ctrl
}

func publicValidBarPath(t *testing.T) string {
	t.Helper()
	path := filepath.Join("..", "..", "testdata", "public", "valid_bar.gcode")
	if _, err := os.Stat(path); err != nil {
		t.Fatal(err)
	}
	return path
}
