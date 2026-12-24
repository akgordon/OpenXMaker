package main

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"

	"github.com/wailsapp/wails/v2/pkg/runtime"

	"openxmaker/internal/desktop"
)

// App is the Wails-bound desktop controller. It exposes only read-only methods.
type App struct {
	ctx        context.Context
	controller *desktop.Controller
	saveDialog func(string) (string, error)
}

func NewApp() *App {
	path, err := desktop.SettingsPath()
	if err != nil {
		path = ""
	}
	controller := desktop.NewController(path, nil)
	app := &App{controller: controller}
	controller.OnCameraChanged(func() {
		app.emit(controller.Snapshot())
	})
	return app
}

func (a *App) startup(ctx context.Context) {
	a.ctx = ctx
}

func (a *App) shutdown(ctx context.Context) {
	a.controller.Shutdown()
}

// GetSnapshot returns the current read-only desktop state.
func (a *App) GetSnapshot() desktop.View {
	return a.controller.Snapshot()
}

// Connect starts a read-only monitoring session for the entered address.
func (a *App) Connect(address string) (desktop.View, error) {
	view, err := a.controller.Connect(address)
	a.emit(view)
	return view, err
}

// Disconnect stops monitoring.
func (a *App) Disconnect() desktop.View {
	view := a.controller.Disconnect()
	a.emit(view)
	return view
}

// BrowseModel opens a native file dialog and inspects the selected file.
// Canceling the dialog leaves the current selection unchanged.
func (a *App) BrowseModel() (desktop.View, error) {
	if a.ctx == nil {
		return a.controller.Snapshot(), nil
	}
	path, err := runtime.OpenFileDialog(a.ctx, runtime.OpenDialogOptions{
		Title: "Select G-code or Xcode",
		Filters: []runtime.FileFilter{
			{DisplayName: "Model files (*.gcode;*.xcode)", Pattern: "*.gcode;*.xcode"},
			{DisplayName: "G-code (*.gcode)", Pattern: "*.gcode"},
			{DisplayName: "Xcode (*.xcode)", Pattern: "*.xcode"},
		},
	})
	if err != nil {
		view := a.controller.Snapshot()
		a.emit(view)
		return view, err
	}
	if strings.TrimSpace(path) == "" {
		return a.controller.Snapshot(), nil
	}
	view, err := a.controller.SelectModel(path)
	a.emit(view)
	return view, err
}

// ConvertAndValidate converts the selected G-code and independently validates the Xcode.
func (a *App) ConvertAndValidate() (desktop.View, error) {
	view, err := a.controller.ConvertAndValidate()
	a.emit(view)
	return view, err
}

// ValidateSelected independently validates the selected Xcode file.
func (a *App) ValidateSelected() (desktop.View, error) {
	view, err := a.controller.ValidateSelected()
	a.emit(view)
	return view, err
}

// ClearModel clears the model preparation selection and prepared result.
func (a *App) ClearModel() desktop.View {
	view := a.controller.ClearModel()
	a.emit(view)
	return view
}

// SavePrepared opens a native save dialog for the validated Xcode captured
// before the dialog opens. Canceling, failing, or completing against a newer
// prepared model leaves that newer result unchanged.
func (a *App) SavePrepared() (desktop.View, error) {
	auth, err := a.controller.BeginPreparedExport()
	if err != nil || a.ctx == nil {
		return a.controller.Snapshot(), nil
	}
	defaultName := authName(auth)
	path, err := runtime.SaveFileDialog(a.ctx, runtime.SaveDialogOptions{
		Title:           "Save Xcode as",
		DefaultFilename: defaultName,
		Filters: []runtime.FileFilter{
			{DisplayName: "Xcode (*.xcode)", Pattern: "*.xcode"},
		},
	})
	if err != nil {
		view := a.controller.Snapshot()
		a.emit(view)
		return view, err
	}
	if strings.TrimSpace(path) == "" {
		return a.controller.Snapshot(), nil
	}
	if !strings.EqualFold(filepath.Ext(path), ".xcode") {
		path += ".xcode"
	}
	saved, err := a.controller.CommitPreparedExport(path, auth)
	a.emit(saved)
	return saved, err
}

func authName(auth desktop.PreparedExport) string {
	name := auth.Name()
	if name == "" || name == "—" {
		return "model.xcode"
	}
	return name
}

// RefreshUpload reads fresh printer readiness and inventory. It does not upload.
func (a *App) RefreshUpload() (desktop.View, error) {
	view, err := a.controller.RefreshUpload()
	a.emit(view)
	return view, err
}

// SetUploadStorageAck records the current storage-warning acknowledgment.
func (a *App) SetUploadStorageAck(ack bool) desktop.View {
	view := a.controller.SetUploadStorageAck(ack)
	a.emit(view)
	return view
}

// AuthorizeUpload binds the displayed preflight. storageAck applies only to that preflight.
func (a *App) AuthorizeUpload(storageAck bool) (desktop.View, error) {
	view, err := a.controller.AuthorizeUpload(storageAck)
	a.emit(view)
	return view, err
}

// UploadPrepared transmits the current single-use authorization. It does not authorize.
func (a *App) UploadPrepared() (desktop.View, error) {
	view, err := a.controller.RunAuthorizedUpload()
	a.emit(view)
	return view, err
}

// CheckUploadRecovery repeats readiness and stored-file verification after Status 5.
func (a *App) CheckUploadRecovery() (desktop.View, error) {
	view, err := a.controller.CheckUploadRecovery()
	a.emit(view)
	return view, err
}

// CheckPrintReadiness verifies the stored file against the prepared model.
func (a *App) CheckPrintReadiness() (desktop.View, error) {
	view, err := a.controller.CheckPrintReadiness()
	a.emit(view)
	return view, err
}

// SetPrintConfirmation records the current physical-readiness confirmation.
func (a *App) SetPrintConfirmation(confirmed bool) desktop.View {
	view := a.controller.SetPrintConfirmation(confirmed)
	a.emit(view)
	return view
}

// AuthorizePrint records one explicit print authorization.
func (a *App) AuthorizePrint(preflightID uint64, confirmed bool) (desktop.View, error) {
	view, err := a.controller.AuthorizePrint(preflightID, confirmed)
	a.emit(view)
	return view, err
}

// BeginAuthorizedPrint sends one start request for the current authorization.
func (a *App) ResolvePrintUncertainty(inspected bool) (desktop.View, error) {
	view, err := a.controller.ResolvePrintUncertainty(inspected)
	a.emit(view)
	return view, err
}

func (a *App) BeginAuthorizedPrint() (desktop.View, error) {
	view, err := a.controller.BeginAuthorizedPrint()
	a.emit(view)
	return view, err
}

func (a *App) RefreshStoredFiles() (desktop.View, error) {
	view, err := a.controller.RefreshStoredFiles()
	a.emit(view)
	return view, err
}

func (a *App) SetCameraEnabled(enabled bool) desktop.View {
	view := a.controller.SetCameraEnabled(enabled)
	a.emit(view)
	return view
}

func (a *App) SetCameraFPS(fps int) desktop.View {
	view := a.controller.SetCameraFPS(fps)
	a.emit(view)
	return view
}

// GetCameraFrame returns the latest validated snapshot. It is separate from GetSnapshot.
func (a *App) GetCameraFrame() desktop.CameraFrame {
	return a.controller.GetCameraFrame()
}

func (a *App) PrepareStoredFile(name string, session uint64, endpoint string) (desktop.View, error) {
	view, err := a.controller.PrepareStoredFile(name, session, endpoint)
	a.emit(view)
	return view, err
}

func (a *App) DownloadStoredFile(name string) (desktop.View, error) {
	snap := a.controller.Snapshot()
	path, err := a.chooseDownloadPath(name)
	if err != nil {
		view := a.controller.NoteDownload("Download failed: " + err.Error())
		a.emit(view)
		return view, err
	}
	if strings.TrimSpace(path) == "" {
		view := a.controller.NoteDownload("Download canceled.")
		a.emit(view)
		return view, nil
	}
	if !strings.EqualFold(filepath.Ext(path), ".xcode") {
		path += ".xcode"
	}
	view, err := a.controller.DownloadStoredFile(name, path, snap.Session, snap.Address)
	a.emit(view)
	return view, err
}

func (a *App) chooseDownloadPath(name string) (string, error) {
	if a.saveDialog != nil {
		return a.saveDialog(name)
	}
	if a.ctx == nil {
		return "", fmt.Errorf("save dialog is unavailable")
	}
	return runtime.SaveFileDialog(a.ctx, runtime.SaveDialogOptions{
		Title:           "Save stored file as",
		DefaultFilename: name,
		Filters:         []runtime.FileFilter{{DisplayName: "Xcode (*.xcode)", Pattern: "*.xcode"}},
	})
}

func (a *App) emit(view desktop.View) {
	if a.ctx != nil {
		runtime.EventsEmit(a.ctx, "desktop:update", view)
	}
}
