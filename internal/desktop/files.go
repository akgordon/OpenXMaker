package desktop

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"openxmaker/internal/printer"
)

type storedFilesClient interface {
	List(context.Context) printer.FileReport
	Download(context.Context, string, string, string, bool) (printer.DownloadResult, error)
}

func (c *Controller) filesClient(host string) (storedFilesClient, error) {
	if c.filesFactory != nil {
		return c.filesFactory(host)
	}
	return printer.NewFiles(host, printer.DefaultPort, 8001, c.timeout, printer.DefaultInventoryLimit, printer.DefaultDownloadLimit)
}

func (c *Controller) startFileOp() (uint64, uint64, string, context.Context, error) {
	c.lifeMu.Lock()
	defer c.lifeMu.Unlock()
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.closed {
		return 0, 0, "", nil, fmt.Errorf("application is closing")
	}
	if c.filesBusy {
		return 0, 0, "", nil, fmt.Errorf("a stored-file operation is already running")
	}
	if c.view.Connection != ConnectionConnected || c.sessionCtx == nil {
		return 0, 0, "", nil, fmt.Errorf("stored files require a connected printer")
	}
	c.filesWG.Add(1)
	c.filesBusy = true
	c.filesKind = "files"
	c.filesOp++
	return c.filesOp, c.session, c.view.Address, c.sessionCtx, nil
}

func (c *Controller) finishFileOpLocked(op uint64) {
	if c.filesOp == op {
		c.filesBusy = false
		c.filesKind = ""
	}
}

// RefreshStoredFiles reads the current printer inventory. It does not change files.
func (c *Controller) RefreshStoredFiles() (View, error) {
	op, session, host, parent, err := c.startFileOp()
	if err != nil {
		c.mu.Lock()
		if c.view.Connection != ConnectionConnected {
			c.view.FilesState = "unavailable"
			c.view.FilesMessage = "Stored files require a connected printer."
			c.view.Files = []StoredFileView{}
			c.bumpLocked()
		}
		view := cloneView(c.view)
		c.mu.Unlock()
		return view, err
	}
	defer c.filesWG.Done()

	client, clientErr := c.filesClient(host)
	var report printer.FileReport
	if clientErr == nil {
		ctx, cancel := context.WithTimeout(parent, c.timeout)
		report = client.List(ctx)
		cancel()
	}

	c.mu.Lock()
	defer c.mu.Unlock()
	c.finishFileOpLocked(op)
	if c.session != session || c.view.Connection != ConnectionConnected || c.view.Address != host {
		return cloneView(c.view), fmt.Errorf("stored-file inventory belonged to an earlier connection")
	}
	if clientErr != nil {
		c.view.FilesState = "failed"
		c.view.FilesMessage = clientErr.Error()
		c.view.Files = []StoredFileView{}
		c.bumpLocked()
		return cloneView(c.view), clientErr
	}
	if report.InventoryErr != nil || report.Inventory == nil {
		c.view.FilesState = "failed"
		c.view.FilesMessage = "Stored-file inventory could not be read."
		c.view.Files = []StoredFileView{}
		c.bumpLocked()
		if report.InventoryErr == nil {
			report.InventoryErr = fmt.Errorf("stored-file inventory was missing")
		}
		return cloneView(c.view), report.InventoryErr
	}
	rows := make([]StoredFileView, 0, len(report.Inventory.Files))
	for _, file := range report.Inventory.Files {
		row := StoredFileView{Name: file.Name}
		if file.Size != nil {
			row.Size = fmt.Sprintf("%d bytes", *file.Size)
		}
		rows = append(rows, row)
	}
	c.view.Files = rows
	if len(rows) == 0 {
		c.view.FilesState = "empty"
		c.view.FilesMessage = "The printer inventory is empty."
	} else {
		c.view.FilesState = "current"
		c.view.FilesMessage = fmt.Sprintf("%d stored files.", len(rows))
	}
	c.refreshPrintAvailabilityLocked()
	c.bumpLocked()
	return cloneView(c.view), nil
}

// DownloadStoredFile saves one stored file. The destination must not already exist.
func (c *Controller) DownloadStoredFile(name, dest string, session uint64, endpoint string) (View, error) {
	op, current, host, parent, err := c.startFileOp()
	if err != nil {
		return c.NoteDownload(err.Error()), err
	}
	defer c.filesWG.Done()
	finish := func(message string, resultErr error) (View, error) {
		c.mu.Lock()
		defer c.mu.Unlock()
		c.finishFileOpLocked(op)
		if c.session == current && c.view.Connection == ConnectionConnected && c.view.Address == host {
			c.view.DownloadMessage = message
			c.appendLogLocked(message)
			c.bumpLocked()
		} else if resultErr != nil {
			c.view.DownloadMessage = message
			c.appendLogLocked(message)
			c.bumpLocked()
		}
		return cloneView(c.view), resultErr
	}
	if current != session || host != endpoint {
		return finish("The stored-file selection is not for the current printer connection.", fmt.Errorf("the stored-file selection is not for the current printer connection"))
	}
	if err := safeStoredName(name); err != nil {
		return finish(err.Error(), err)
	}
	if dest == "" {
		err := fmt.Errorf("download destination is empty")
		return finish(err.Error(), err)
	}
	if err := safeStoredName(filepath.Base(dest)); err != nil {
		return finish("download destination must be a single .xcode filename", err)
	}
	c.mu.Lock()
	c.view.DownloadMessage = "Download started for " + name + "."
	c.appendLogLocked(c.view.DownloadMessage)
	c.bumpLocked()
	c.mu.Unlock()
	if _, err := os.Stat(dest); err == nil {
		err := fmt.Errorf("destination already exists. Select a different filename.")
		return finish(err.Error(), err)
	}
	client, err := c.filesClient(host)
	if err != nil {
		return finish(err.Error(), err)
	}
	stage, err := os.MkdirTemp(filepath.Dir(dest), "openxmaker-download-")
	if err != nil {
		return finish(publishFilesystemError(err), err)
	}
	defer os.RemoveAll(stage)
	staged := filepath.Join(stage, name)
	ctx, cancel := context.WithTimeout(parent, printer.DefaultDownloadTimeout)
	result, err := client.Download(ctx, "gcode", name, staged, false)
	cancel()
	if err != nil {
		return finish(err.Error(), err)
	}
	c.mu.Lock()
	if c.session != current || c.view.Connection != ConnectionConnected || c.view.Address != host {
		message := "The connection changed during download. The local file was not kept."
		c.view.DownloadMessage = message
		c.appendLogLocked(message)
		c.finishFileOpLocked(op)
		c.bumpLocked()
		view := cloneView(c.view)
		c.mu.Unlock()
		return view, fmt.Errorf("%s", message)
	}
	if err := os.Link(staged, dest); err != nil {
		message := publishLinkError(dest, err)
		c.view.DownloadMessage = message
		c.appendLogLocked(message)
		c.finishFileOpLocked(op)
		c.bumpLocked()
		view := cloneView(c.view)
		c.mu.Unlock()
		return view, fmt.Errorf("%s", message)
	}
	c.view.DownloadMessage = fmt.Sprintf("Downloaded %s, %d bytes, SHA-256 %s. This file is not independently validated.", result.Name, result.Bytes, result.SHA256)
	c.appendLogLocked(c.view.DownloadMessage)
	c.finishFileOpLocked(op)
	c.bumpLocked()
	view := cloneView(c.view)
	c.mu.Unlock()
	return view, nil
}

// NoteDownload records a download outcome that happened before the transfer.
func (c *Controller) NoteDownload(message string) View {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.view.DownloadMessage = message
	c.appendLogLocked(message)
	c.bumpLocked()
	return cloneView(c.view)
}

// AttachStatusFactory replaces the status client factory. Tests use it with a mock printer.
func (c *Controller) AttachStatusFactory(factory ClientFactory) {
	if factory != nil {
		c.factory = factory
	}
}

// UseTestPrinter marks a connected test session without contacting a printer.
func (c *Controller) UseTestPrinter(host string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.session++
	c.view.Session = c.session
	c.sessionCtx = context.Background()
	c.view.Connection = ConnectionConnected
	c.view.Address = host
	c.noteCameraConnectedLocked()
}

// AttachStoredFiles replaces the stored-file client. Tests use it with a mock.
func (c *Controller) AttachStoredFiles(factory func(host string) (interface {
	List(context.Context) printer.FileReport
	Download(context.Context, string, string, string, bool) (printer.DownloadResult, error)
}, error)) {
	c.filesFactory = func(host string) (storedFilesClient, error) {
		return factory(host)
	}
}

func publishFilesystemError(err error) string {
	return "unsupported destination filesystem: " + err.Error()
}

func publishLinkError(dest string, err error) string {
	if _, statErr := os.Stat(dest); statErr == nil {
		return "destination already exists. Select a different filename."
	}
	return "unsupported destination filesystem: could not publish the download without replacing an existing file: " + err.Error()
}

func safeStoredName(name string) error {
	if name == "" || name != filepath.Base(name) || strings.Contains(name, "..") || !strings.HasSuffix(strings.ToLower(name), ".xcode") {
		return fmt.Errorf("stored filename is not a single .xcode name")
	}
	return nil
}
