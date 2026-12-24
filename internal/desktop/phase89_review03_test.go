package desktop

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"openxmaker/internal/printer"
)

func tenFileUpload(t *testing.T) (*Controller, *scriptedUpload) {
	t.Helper()
	state, info := readyUploadState()
	names := make([]string, 0, 10)
	for i := 0; i < 10; i++ {
		names = append(names, fmt.Sprintf("file-%d.xcode", i))
	}
	script := &scriptedUpload{state: state, info: info, names: names}
	ctrl := uploadController(t, script)
	prepareTranslated(t, ctrl)
	script.payload = append([]byte(nil), ctrl.preparedBytes...)
	script.download = append([]byte(nil), script.payload...)
	view, err := ctrl.RefreshUpload()
	if err != nil || !view.UploadCanAuthorize || !view.UploadStorageWarning {
		t.Fatalf("preflight %+v %v", view, err)
	}
	return ctrl, script
}

func TestUploadAcknowledgmentWithdrawalRevokesAuthorization(t *testing.T) {
	ctrl, script := tenFileUpload(t)
	ctrl.SetUploadStorageAck(true)
	if _, err := ctrl.AuthorizeUpload(true); err != nil {
		t.Fatal(err)
	}
	if !ctrl.Snapshot().UploadCanSend || ctrl.Snapshot().UploadCanAuthorize {
		t.Fatalf("authorization state %+v", ctrl.Snapshot())
	}
	view := ctrl.SetUploadStorageAck(false)
	if view.UploadCanSend || !view.UploadCanAuthorize {
		t.Fatalf("withdrawal did not revoke %+v", view)
	}
	if _, err := ctrl.RunAuthorizedUpload(); err == nil || script.dials != 0 {
		t.Fatalf("withdrawn authorization transmitted dials %d err %v", script.dials, err)
	}
	view = ctrl.SetUploadStorageAck(true)
	if view.UploadCanSend {
		t.Fatal("rechecking acknowledgment restored upload authorization")
	}
	if _, err := ctrl.RunAuthorizedUpload(); err == nil || script.dials != 0 {
		t.Fatalf("rechecked acknowledgment transmitted dials %d err %v", script.dials, err)
	}
	if _, err := ctrl.AuthorizeUpload(true); err != nil {
		t.Fatal(err)
	}
	if !ctrl.Snapshot().UploadCanSend {
		t.Fatal("new explicit authorization was not accepted")
	}
}

func TestUploadAuthorizationRejectedAfterWithdrawalDuringAuthorize(t *testing.T) {
	ctrl, script := tenFileUpload(t)
	ctrl.SetUploadStorageAck(true)
	started := make(chan struct{})
	release := make(chan struct{})
	script.onStatus = func() {
		select {
		case <-started:
		default:
			close(started)
		}
		<-release
	}
	done := make(chan error, 1)
	go func() {
		_, err := ctrl.AuthorizeUpload(true)
		done <- err
	}()
	<-started
	ctrl.SetUploadStorageAck(false)
	ctrl.SetUploadStorageAck(true)
	close(release)
	if err := <-done; err == nil {
		t.Fatal("authorization completed after acknowledgment withdrawal")
	}
	if ctrl.Snapshot().UploadCanSend || script.dials != 0 {
		t.Fatalf("stale authorization restored send=%v dials=%d", ctrl.Snapshot().UploadCanSend, script.dials)
	}
}

func TestPrintConfirmationWithdrawalRevokesAuthorization(t *testing.T) {
	state, info := readyUploadState()
	script := &scriptedStart{state: state, info: info, ack: printer.StartAck{Outcome: printer.StartAckAcknowledged, Message: "Start print done."}}
	ctrl := printController(t, script)
	prepareTranslated(t, ctrl)
	script.names = []string{ctrl.preparedName}
	script.download = append([]byte(nil), ctrl.preparedBytes...)
	view, err := ctrl.CheckPrintReadiness()
	if err != nil || !view.PrintCanAuthorize || !view.PrintConfirmVisible {
		t.Fatalf("preflight %+v %v", view, err)
	}
	ctrl.SetPrintConfirmation(true)
	view, err = ctrl.AuthorizePrint(view.PrintPreflight, true)
	if err != nil || !view.PrintCanStart || !view.PrintConfirmVisible || view.PrintCanAuthorize {
		t.Fatalf("authorize %+v %v", view, err)
	}
	view = ctrl.SetPrintConfirmation(false)
	if view.PrintCanStart || !view.PrintCanAuthorize || !view.PrintConfirmVisible {
		t.Fatalf("withdrawal did not revoke %+v", view)
	}
	if _, err := ctrl.BeginAuthorizedPrint(); err == nil || script.starts != 0 {
		t.Fatalf("withdrawn print authorization started %d err %v", script.starts, err)
	}
	if _, err := ctrl.AuthorizePrint(ctrl.Snapshot().PrintPreflight, true); err == nil {
		t.Fatal("stale print authorization succeeded after confirmation withdrawal")
	}
	view = ctrl.SetPrintConfirmation(true)
	if view.PrintCanStart {
		t.Fatal("rechecking confirmation restored print authorization")
	}
	if _, err := ctrl.BeginAuthorizedPrint(); err == nil || script.starts != 0 {
		t.Fatalf("rechecked confirmation started %d err %v", script.starts, err)
	}
	view, err = ctrl.AuthorizePrint(ctrl.Snapshot().PrintPreflight, true)
	if err != nil || !view.PrintCanStart {
		t.Fatalf("new explicit print authorization %+v %v", view, err)
	}
}

func TestDisconnectClearsPrinterBoundPreparationAndKeepsLocalModel(t *testing.T) {
	body := translatedStoredBytes(t)
	name := "clip.xcode"
	size := int64(len(body))
	files := &scriptedFiles{body: body, report: inventoryFor(name, size)}
	ctrl := reprintController(t, files)
	if _, err := ctrl.PrepareStoredFile(name, 1, "printer.local"); err != nil {
		t.Fatal(err)
	}
	view := ctrl.Disconnect()
	if view.ModelState == ModelPassed || view.PrintPrepared != unavailable {
		t.Fatalf("printer-bound preparation survived disconnect %+v", view)
	}
	if view.PrintVerified != "Not current" || view.PrintReady != "Not current" {
		t.Fatalf("printer verification remained current %+v", view)
	}
	if view.UploadCanSend || view.PrintCanStart {
		t.Fatal("disconnect left an authorization active")
	}

	ctrl = prepareController(t)
	prepareTranslated(t, ctrl)
	prepared := ctrl.Snapshot().ModelPreparedName
	timeLabel := ctrl.Snapshot().ModelTime
	filament := ctrl.Snapshot().ModelFilament
	ctrl.UseTestPrinter("printer.local")
	ctrl.view.Ready = ReadyReady
	view = ctrl.Disconnect()
	if view.ModelState != ModelPassed || view.ModelPreparedName != prepared {
		t.Fatalf("local preparation was cleared %+v", view)
	}
	if view.ModelTime != timeLabel || view.ModelFilament != filament {
		t.Fatalf("local metadata cleared %+v", view)
	}
	if view.PrintPrepared != prepared {
		t.Fatalf("local prepared model missing from print control %+v", view)
	}
	if view.PrintVerified != "Not current" || view.PrintReady != "Not current" {
		t.Fatalf("disconnected printer fields remained current %+v", view)
	}
}

func TestDisconnectAndReconnectInvalidateAuthorization(t *testing.T) {
	ctrl, script := tenFileUpload(t)
	ctrl.SetUploadStorageAck(true)
	if _, err := ctrl.AuthorizeUpload(true); err != nil {
		t.Fatal(err)
	}
	view := ctrl.Disconnect()
	if view.UploadCanSend || view.PrintCanStart {
		t.Fatalf("disconnect kept authorization %+v", view)
	}
	ctrl.UseTestPrinter("printer.local")
	if _, err := ctrl.RunAuthorizedUpload(); err == nil || script.dials != 0 {
		t.Fatalf("reconnect restored upload authorization dials %d err %v", script.dials, err)
	}

	state, info := readyUploadState()
	start := &scriptedStart{state: state, info: info, ack: printer.StartAck{Outcome: printer.StartAckAcknowledged, Message: "Start print done."}}
	printCtrl := printController(t, start)
	prepareTranslated(t, printCtrl)
	start.names = []string{printCtrl.preparedName}
	start.download = append([]byte(nil), printCtrl.preparedBytes...)
	ready, err := printCtrl.CheckPrintReadiness()
	if err != nil {
		t.Fatal(err)
	}
	printCtrl.SetPrintConfirmation(true)
	if _, err := printCtrl.AuthorizePrint(ready.PrintPreflight, true); err != nil {
		t.Fatal(err)
	}
	printCtrl.Disconnect()
	printCtrl.UseTestPrinter("printer.local")
	if _, err := printCtrl.BeginAuthorizedPrint(); err == nil || start.starts != 0 {
		t.Fatalf("reconnect restored print authorization starts %d err %v", start.starts, err)
	}
}

func TestDisconnectPreservesUncertainPrintRecord(t *testing.T) {
	state, info := readyUploadState()
	script := &scriptedStart{state: state, info: info, ack: printer.StartAck{Outcome: printer.StartAckUncertain}, startErr: context.DeadlineExceeded}
	ctrl := printController(t, script)
	prepareTranslated(t, ctrl)
	script.names = []string{ctrl.preparedName}
	script.download = append([]byte(nil), ctrl.preparedBytes...)
	view, err := ctrl.CheckPrintReadiness()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ctrl.AuthorizePrint(view.PrintPreflight, true); err != nil {
		t.Fatal(err)
	}
	if _, err := ctrl.BeginAuthorizedPrint(); err != nil {
		t.Fatal(err)
	}
	view = ctrl.Disconnect()
	if !view.PrintUncertain || view.PrintFile == unavailable {
		t.Fatalf("uncertain start was erased %+v", view)
	}
}

func TestPrepareStoredFileRejectionIsVisible(t *testing.T) {
	body := translatedStoredBytes(t)
	name := "clip.xcode"
	size := int64(len(body))
	files := &scriptedFiles{body: body, report: inventoryFor(name, size)}
	ctrl := reprintController(t, files)
	ctrl.view.DownloadMessage = "Downloaded clip.xcode. This file is not independently validated."
	ctrl.view.Ready = ReadyStale
	ctrl.view.Stale = true
	ctrl.refreshPrintAvailabilityLocked()
	if ctrl.Snapshot().FilesCanPrepare || ctrl.Snapshot().FilesPrepareNote == "" {
		t.Fatalf("stale readiness did not disable preparation %+v", ctrl.Snapshot())
	}
	view, err := ctrl.PrepareStoredFile(name, 1, "printer.local")
	if err == nil || view.DownloadMessage == "" || strings.Contains(view.DownloadMessage, "Downloaded clip.xcode") {
		t.Fatalf("rejection hidden %+v %v", view.DownloadMessage, err)
	}
	if !strings.Contains(view.DownloadMessage, "stale") && !strings.Contains(err.Error(), "stale") {
		t.Fatalf("missing rejection reason %+v %v", view, err)
	}
}

func TestPrepareStoredFileSuccessShowsPreparationFeedback(t *testing.T) {
	body := translatedStoredBytes(t)
	name := "clip.xcode"
	size := int64(len(body))
	files := &scriptedFiles{body: body, report: inventoryFor(name, size)}
	ctrl := reprintController(t, files)
	view, err := ctrl.PrepareStoredFile(name, 1, "printer.local")
	if err != nil {
		t.Fatal(err)
	}
	if view.ModelState != ModelPassed || !strings.Contains(view.DownloadMessage, "Prepared stored file") {
		t.Fatalf("missing preparation feedback %+v", view)
	}
	if view.PrintCanStart || view.UploadCanSend {
		t.Fatal("stored-file preparation authorized a printer operation")
	}
}
