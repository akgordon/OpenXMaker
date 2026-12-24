package main

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"openxmaker/internal/printer"
)

func TestPrepareStoredFileEntryPointRejectsStaleInventorySelection(t *testing.T) {
	app := NewApp()
	t.Cleanup(app.controller.Shutdown)
	app.controller.UseTestPrinter("printer.local")
	app.controller.AttachStoredFiles(func(string) (interface {
		List(context.Context) printer.FileReport
		Download(context.Context, string, string, string, bool) (printer.DownloadResult, error)
	}, error) {
		return downloadFiles{body: []byte("payload")}, nil
	})
	first := app.GetSnapshot()
	app.controller.UseTestPrinter("other.local")
	view, err := app.PrepareStoredFile("clip.xcode", first.Session, first.Address)
	if err == nil || !strings.Contains(err.Error(), "not for the current printer connection") {
		t.Fatalf("stale inventory selection accepted %+v %v", view.DownloadMessage, err)
	}
	if view.DownloadMessage == "" {
		t.Fatal("stale inventory rejection produced no visible feedback")
	}
}

func TestFrontendStoredFilePrintAndCheckboxContract(t *testing.T) {
	mainTS, err := os.ReadFile(filepath.Join("frontend", "src", "main.ts"))
	if err != nil {
		t.Fatal(err)
	}
	css, err := os.ReadFile(filepath.Join("frontend", "src", "style.css"))
	if err != nil {
		t.Fatal(err)
	}
	appGo, err := os.ReadFile("app.go")
	if err != nil {
		t.Fatal(err)
	}
	decl, err := os.ReadFile(filepath.Join("frontend", "wailsjs", "go", "main", "App.d.ts"))
	if err != nil {
		t.Fatal(err)
	}
	mainText := string(mainTS)
	cssText := string(css)
	if !strings.Contains(mainText, "api().PrepareStoredFile(file.name, inventorySession, inventoryAddress)") {
		t.Fatal("frontend print callback does not pass the displayed inventory session and endpoint")
	}
	if !strings.Contains(mainText, "button.disabled = !view.filesCanPrepare || view.uploadBusy || view.modelBusy") {
		t.Fatal("frontend Print buttons are not disabled from backend preparation availability")
	}
	if !strings.Contains(mainText, `button.disabled = view.connection !== "connected" || view.modelBusy`) {
		t.Fatal("download was disabled for conditions that should remain permitted")
	}
	if !strings.Contains(mainText, "api().DownloadStoredFile(file.name)") {
		t.Fatal("existing download callback was removed")
	}
	if !strings.Contains(mainText, `printButton.textContent = "Print"`) {
		t.Fatal("stored-file Print button is missing")
	}
	if !strings.Contains(mainText, `<label id="upload-ack-row" class="ack-row"`) || !strings.Contains(mainText, `<span>I understand an upload may remove an older stored file</span>`) {
		t.Fatal("storage warning checkbox is not labeled with adjacent text")
	}
	if !strings.Contains(mainText, `<label id="print-ack-row" class="ack-row"`) || !strings.Contains(mainText, `<span>The build plate is clear and the printer is physically ready</span>`) {
		t.Fatal("physical readiness checkbox is not labeled with adjacent text")
	}
	if !strings.Contains(mainText, "uploadAuthorize.disabled = !prepared || !view.uploadCanAuthorize || view.uploadCanSend || view.uploadPreflight === 0 || (view.uploadStorageWarning && !uploadAck.checked)") {
		t.Fatal("storage warning acknowledgment requirement changed")
	}
	if !strings.Contains(mainText, "printAuthorize.disabled = view.uploadBusy || !view.printCanAuthorize || view.printCanStart || !printAck?.checked") {
		t.Fatal("physical readiness confirmation requirement changed")
	}
	if !strings.Contains(mainText, "api().SetUploadStorageAck(uploadAck.checked)") {
		t.Fatal("upload acknowledgment changes are not sent to the backend")
	}
	if !strings.Contains(mainText, "api().SetPrintConfirmation(checked)") {
		t.Fatal("physical readiness changes are not sent to the backend")
	}
	if !strings.Contains(mainText, "printAckRow.hidden = !view.printConfirmVisible") {
		t.Fatal("physical readiness checkbox is not kept visible after authorization")
	}
	if !strings.Contains(mainText, `printVerified.className = view.printVerified === "Stored and verified" ? "ok-text" : "meta"`) {
		t.Fatal("unavailable stored verification is not shown in a neutral color")
	}
	if !strings.Contains(mainText, `setText("print-time", printHasModel ? view.modelTime : "—")`) {
		t.Fatal("print duration can appear without a prepared model")
	}
	if !strings.Contains(mainText, "Preparing stored file ${file.name}") {
		t.Fatal("stored-file Print does not show immediate preparation feedback")
	}
	if !strings.Contains(cssText, ".file-row {") || !strings.Contains(cssText, "grid-template-columns: minmax(0, 1fr) auto") {
		t.Fatal("stored-file buttons are not aligned independently of filename length")
	}
	if !strings.Contains(cssText, `input:not([type="checkbox"])`) {
		t.Fatal("checkbox inputs still inherit text-field layout")
	}
	if !strings.Contains(cssText, ".ack-row {") || !strings.Contains(cssText, "justify-content: flex-start") || !strings.Contains(cssText, "align-items: center") {
		t.Fatal("acknowledgment checkbox layout is not adjacent to its label")
	}
	if !strings.Contains(cssText, `input[type="checkbox"]:checked`) || !strings.Contains(cssText, `input[type="checkbox"]:disabled`) {
		t.Fatal("checkbox checked and disabled states are not styled")
	}
	if !strings.Contains(string(appGo), "func (a *App) PrepareStoredFile(name string, session uint64, endpoint string)") {
		t.Fatal("backend stored-file print entry point does not accept the displayed inventory identity")
	}
	if strings.Contains(string(appGo), "func (a *App) PrepareStoredFile(name string, session uint64, endpoint string) (desktop.View, error) {\n	snap := a.controller.Snapshot()") {
		t.Fatal("stored-file print entry point replaced the displayed inventory identity with a new snapshot")
	}
	if !strings.Contains(string(decl), "export function PrepareStoredFile(arg1:string,arg2:number,arg3:string):Promise<desktop.View>;") {
		t.Fatal("stored-file print binding contract is missing")
	}
	if !strings.Contains(string(decl), "export function DownloadStoredFile(arg1:string):Promise<desktop.View>;") {
		t.Fatal("download binding contract changed")
	}
	if !strings.Contains(string(decl), "export function SetUploadStorageAck(arg1:boolean):Promise<desktop.View>;") {
		t.Fatal("upload acknowledgment binding contract is missing")
	}
	if !strings.Contains(string(decl), "export function SetPrintConfirmation(arg1:boolean):Promise<desktop.View>;") {
		t.Fatal("print confirmation binding contract is missing")
	}
}
