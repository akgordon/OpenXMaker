package desktop

import (
	"context"
	"fmt"
	"os"
	"path/filepath"

	"openxmaker/internal/app"
	"openxmaker/internal/gcode"
	"openxmaker/internal/printer"
)

// PrepareStoredFile retrieves one stored printer file, independently validates
// it, and prepares it for the existing print-readiness workflow. It does not
// upload the file or start a print.
func (c *Controller) PrepareStoredFile(name string, session uint64, endpoint string) (View, error) {
	op, gen, current, host, parent, err := c.startReprintOp(session, endpoint)
	if err != nil {
		return c.rejectReprint(err)
	}
	defer c.filesWG.Done()
	defer c.prepareWG.Done()
	defer c.releaseReprint()

	finish := func(message string, resultErr error) (View, error) {
		c.mu.Lock()
		defer c.mu.Unlock()
		c.finishReprintLocked(op, gen)
		if !c.reprintCurrentLocked(op, gen, current, host) {
			return cloneView(c.view), resultErr
		}
		if resultErr != nil {
			if parent.Err() != nil {
				resultErr = fmt.Errorf("stored-file preparation was canceled")
				message = resultErr.Error()
			}
			c.failPrepareLocked("Stored-file preparation failed", resultErr)
			if message != "" {
				c.view.ModelError = message
				c.view.ModelDetails = message
			}
			c.view.DownloadMessage = c.view.ModelError
			c.appendLogLocked("Stored-file preparation failed: " + c.view.ModelError)
			c.bumpLocked()
			return cloneView(c.view), resultErr
		}
		return cloneView(c.view), nil
	}

	if err := safeStoredName(name); err != nil {
		return finish(err.Error(), err)
	}

	if !c.publishReprintProgress(op, gen, current, host, "Preparing stored file "+name+" for printing. This does not start a print.") {
		return finish("stored-file selection was replaced", fmt.Errorf("stored-file selection was replaced"))
	}
	c.mu.Lock()
	hook := c.reprintHook
	c.mu.Unlock()
	if hook != nil {
		hook(parent)
	}
	if err := parent.Err(); err != nil {
		return finish(err.Error(), err)
	}

	client, err := c.filesClient(host)
	if err != nil {
		return finish(err.Error(), err)
	}
	ctx, cancel := context.WithTimeout(parent, c.timeout)
	report := client.List(ctx)
	cancel()
	if report.InventoryErr != nil || report.Inventory == nil {
		if report.InventoryErr == nil {
			report.InventoryErr = fmt.Errorf("stored-file inventory was missing")
		}
		return finish("Stored-file inventory could not be read.", report.InventoryErr)
	}
	count := 0
	var listedSize *int64
	for _, file := range report.Inventory.Files {
		if file.Name == name {
			count++
			listedSize = file.Size
		}
	}
	if count == 0 {
		err := fmt.Errorf("stored file %s was not found", name)
		return finish(err.Error(), err)
	}
	if count != 1 {
		err := fmt.Errorf("stored filename %s is duplicated or ambiguous", name)
		return finish(err.Error(), err)
	}

	stage, err := os.MkdirTemp("", "openxmaker-reprint-")
	if err != nil {
		return finish(err.Error(), err)
	}
	defer os.RemoveAll(stage)
	staged := filepath.Join(stage, name)
	ctx, cancel = context.WithTimeout(parent, printer.DefaultDownloadTimeout)
	result, err := client.Download(ctx, "gcode", name, staged, false)
	cancel()
	if err != nil {
		return finish(err.Error(), err)
	}
	if result.Name != "" && result.Name != name {
		err := fmt.Errorf("downloaded name %q does not match %q", result.Name, name)
		return finish(err.Error(), err)
	}
	body, err := gcode.ReadBoundedFile(staged)
	if err != nil {
		return finish(err.Error(), err)
	}
	if len(body) == 0 {
		err := fmt.Errorf("stored file is empty")
		return finish(err.Error(), err)
	}
	if int64(len(body)) > gcode.MaxInputBytes {
		err := fmt.Errorf("stored file is oversized")
		return finish(err.Error(), err)
	}
	if result.Bytes > 0 && result.Bytes != int64(len(body)) {
		err := fmt.Errorf("downloaded size %d does not match the retrieved bytes %d", result.Bytes, len(body))
		return finish(err.Error(), err)
	}
	if listedSize != nil && *listedSize != int64(len(body)) {
		err := fmt.Errorf("stored file size %d does not match the inventory size %d", len(body), *listedSize)
		return finish(err.Error(), err)
	}

	validReport, validErr := gcode.ValidateTranslatedXcode(body, gcode.DefaultMachineLimits())
	class, classErr := app.ClassifyPrintContent(body)
	sha := app.PayloadSHA256(body)

	c.mu.Lock()
	defer c.mu.Unlock()
	c.finishReprintLocked(op, gen)
	if !c.reprintCurrentLocked(op, gen, current, host) {
		return cloneView(c.view), fmt.Errorf("stored-file selection was replaced")
	}
	if class == app.PrintClassNative || class == app.PrintClassExperimental {
		err := fmt.Errorf("stored file %s is %s Xcode. Desktop printing currently supports independently validated translated Xcode only", name, class)
		c.failPrepareLocked("Unsupported stored file", err)
		c.view.ModelDetails = formatValidationDetails(false, gcode.ConvertReport{}, validReport, class, classErr, validErr)
		c.view.DownloadMessage = err.Error()
		return cloneView(c.view), err
	}
	if class == app.PrintClassAmbiguous {
		err := fmt.Errorf("stored file %s is ambiguous and cannot be prepared for printing", name)
		c.failPrepareLocked("Unsupported stored file", err)
		c.view.ModelDetails = formatValidationDetails(false, gcode.ConvertReport{}, validReport, class, classErr, validErr)
		c.view.DownloadMessage = err.Error()
		return cloneView(c.view), err
	}
	if validErr != nil || !validReport.Valid {
		err := validErr
		if err == nil {
			err = fmt.Errorf("independent validation did not accept the stored Xcode")
		}
		c.failPrepareLocked("Validation failed", err)
		c.view.ModelDetails = formatValidationDetails(false, gcode.ConvertReport{}, validReport, class, classErr, err)
		c.view.DownloadMessage = err.Error()
		return cloneView(c.view), err
	}
	if classErr != nil || class != app.PrintClassTranslated {
		err := classErr
		if err == nil {
			err = fmt.Errorf("stored file %s is not independently classified as translated Xcode", name)
		}
		c.failPrepareLocked("Unsupported stored file", err)
		c.view.ModelDetails = formatValidationDetails(false, gcode.ConvertReport{}, validReport, class, classErr, err)
		c.view.DownloadMessage = err.Error()
		return cloneView(c.view), err
	}
	if sha != validReport.SHA256 || int64(len(body)) != validReport.Size {
		err := fmt.Errorf("validated Xcode identity does not match the retrieved bytes")
		c.failPrepareLocked("Validation failed", err)
		c.view.DownloadMessage = err.Error()
		return cloneView(c.view), err
	}

	c.sourcePath = ""
	c.sourceName = name
	c.sourceKind = modelKindXcode
	c.sourceBytes = append([]byte(nil), body...)
	c.sourceSHA256 = sha
	c.preparedBytes = append([]byte(nil), body...)
	c.preparedName = name
	c.preparedSize = int64(len(c.preparedBytes))
	c.preparedSHA256 = sha
	c.preparedClass = class
	c.preparedFromPrinter = true
	c.applyInspectLocked(mustInspect(c.preparedBytes))
	c.view.ModelState = ModelPassed
	c.view.ModelStateLabel = "Validation passed"
	c.view.ModelSource = name
	c.view.ModelKind = modelKindXcode
	c.view.ModelConversion = "Not converted"
	c.view.ModelValidation = "Validation passed"
	c.view.ModelPreparedName = c.preparedName
	c.view.ModelPreparedSize = fmt.Sprintf("%d bytes · Retrieved from printer storage, independently validated", c.preparedSize)
	c.view.ModelDetails = formatValidationDetails(false, gcode.ConvertReport{}, validReport, class, nil, nil)
	c.view.ModelError = ""
	c.view.ModelActionLabel = "Validate"
	c.view.ModelCanConvert = false
	c.view.ModelCanValidate = true
	c.view.ModelCanSave = true
	c.view.ModelCanClear = true
	c.view.ModelBusy = false
	c.view.DownloadMessage = fmt.Sprintf("Prepared stored file %s, %d bytes, SHA-256 %s. Printing still requires readiness, physical confirmation, and separate authorization.", name, c.preparedSize, sha)
	c.appendLogLocked("Independent validation passed for stored file " + name + ". Printing was not started.")
	c.refreshPrintAvailabilityLocked()
	c.bumpLocked()
	return cloneView(c.view), nil
}

func (c *Controller) startReprintOp(session uint64, endpoint string) (uint64, uint64, uint64, string, context.Context, error) {
	c.lifeMu.Lock()
	defer c.lifeMu.Unlock()
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.closed {
		return 0, 0, 0, "", nil, fmt.Errorf("application is closing")
	}
	if c.view.Connection != ConnectionConnected || c.sessionCtx == nil {
		return 0, 0, 0, "", nil, fmt.Errorf("stored files require a connected printer")
	}
	if c.session != session || c.view.Address != endpoint {
		return 0, 0, 0, "", nil, fmt.Errorf("the stored-file selection is not for the current printer connection")
	}
	if err := c.storedFilePrepareAllowedLocked(); err != nil {
		return 0, 0, 0, "", nil, err
	}
	if c.reprintCancel != nil {
		c.reprintCancel()
	}
	parent, cancel := context.WithCancel(c.sessionCtx)
	c.reprintCancel = cancel
	c.prepareGen++
	gen := c.prepareGen
	c.sourcePath = ""
	c.sourceName = ""
	c.sourceKind = ""
	c.sourceBytes = nil
	c.sourceSHA256 = ""
	c.clearModelDisplayLocked()
	c.invalidateUploadForModelLocked()
	c.view.ModelState = ModelValidating
	c.view.ModelStateLabel = "Validating stored file"
	c.view.ModelBusy = true
	c.view.ModelCanConvert = false
	c.view.ModelCanValidate = false
	c.view.ModelCanSave = false
	c.view.ModelCanClear = true
	c.view.ModelDetails = "Retrieving and independently validating the stored file. Printing will not start."
	c.filesWG.Add(1)
	c.prepareWG.Add(1)
	c.reprintActive++
	c.filesBusy = true
	c.filesKind = "reprint"
	c.filesOp++
	c.prepareBusy = true
	c.refreshPrintAvailabilityLocked()
	c.bumpLocked()
	return c.filesOp, gen, c.session, c.view.Address, parent, nil
}

func (c *Controller) storedFilePrepareAllowedLocked() error {
	if c.closed {
		return fmt.Errorf("application is closing")
	}
	if c.uploadBusy {
		return fmt.Errorf("a printer upload or print operation is in progress")
	}
	if c.filesBusy && c.filesKind != "reprint" {
		return fmt.Errorf("a stored-file operation is already running")
	}
	if c.prepareBusy && c.filesKind != "reprint" {
		return fmt.Errorf("a model preparation operation is already running")
	}
	if c.view.Connection != ConnectionConnected || c.sessionCtx == nil {
		return fmt.Errorf("stored files require a connected printer")
	}
	if c.view.Stale || c.view.Ready == ReadyStale || c.view.Ready == ReadyUnknown || c.view.Ready == "" {
		return fmt.Errorf("printer readiness is stale or unknown")
	}
	if c.printerPrinting || c.view.PrinterPrinting {
		return fmt.Errorf("stored-file preparation is unavailable while the printer is printing")
	}
	switch c.view.PrintState {
	case "in_progress", "acknowledged", "observed":
		return fmt.Errorf("stored-file preparation is unavailable during an active print")
	case "uncertain":
		return fmt.Errorf("stored-file preparation is unavailable while a start outcome is uncertain")
	}
	if c.unresolvedOnLocked(c.view.Address) || c.view.PrintUncertain {
		return fmt.Errorf("stored-file preparation is unavailable while a start outcome is uncertain")
	}
	if c.view.Ready != ReadyReady {
		return fmt.Errorf("stored-file preparation requires a current Ready printer")
	}
	return nil
}

func (c *Controller) finishReprintLocked(op, gen uint64) {
	if c.filesOp == op && c.prepareGen == gen {
		c.prepareBusy = false
		c.view.ModelBusy = false
	} else if c.filesOp == op {
		c.prepareBusy = false
		c.view.ModelBusy = c.view.ModelState == ModelInspecting || c.view.ModelState == ModelConverting || c.view.ModelState == ModelValidating
	}
}

func (c *Controller) releaseReprint() {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.reprintActive > 0 {
		c.reprintActive--
	}
	if c.reprintActive == 0 && c.filesKind == "reprint" {
		c.filesBusy = false
		c.filesKind = ""
		c.refreshPrintAvailabilityLocked()
	}
}

func (c *Controller) reprintCurrentLocked(op, gen, session uint64, host string) bool {
	return !c.closed && c.filesOp == op && c.prepareGen == gen && c.session == session && c.view.Connection == ConnectionConnected && c.view.Address == host
}

func (c *Controller) publishReprintProgress(op, gen, session uint64, host, message string) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.reprintCurrentLocked(op, gen, session, host) {
		return false
	}
	c.view.DownloadMessage = message
	c.appendLogLocked(message)
	c.bumpLocked()
	return true
}

func (c *Controller) rejectReprint(err error) (View, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.view.DownloadMessage = err.Error()
	c.appendLogLocked("Stored-file preparation rejected: " + err.Error())
	c.refreshPrintAvailabilityLocked()
	c.bumpLocked()
	return cloneView(c.view), err
}
