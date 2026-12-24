package desktop

import (
	"context"
	"fmt"

	"openxmaker/internal/app"
)

const printControlsNote = "Pause, resume, and stop stay disabled. The 18 December 2026 capture records empty POST /api/pausePrint, /api/resumePrint, and /api/stopPrint with RetCode 0 and Command done, but it does not record the printer state that allows each command."

type printGrant struct {
	prepareGen uint64
	preflight  uint64
	name       string
	size       int64
	sha256     string
	session    uint64
	endpoint   string
}

type printPreflight struct {
	id       uint64
	name     string
	size     int64
	sha256   string
	session  uint64
	endpoint string
}

type printAttempt struct {
	state      string
	label      string
	message    string
	name       string
	endpoint   string
	size       int64
	sha256     string
	prepareGen uint64
}

func (c *Controller) printDeps(host string) app.TranslatedStartDeps {
	var deps app.TranslatedStartDeps
	if c.printFactory != nil {
		deps = c.printFactory(host)
	} else {
		deps = app.LiveTranslatedStartDeps(app.TranslatedEndpoint{Host: host, APIPort: 8000, FilePort: 8001, Timeout: c.timeout})
	}
	deps.RequireUniqueStored = true
	return deps
}

// SetPrintConfirmation records the current physical-readiness confirmation.
// Withdrawing confirmation revokes an unused print authorization. Rechecking
// does not restore that authorization. Withdrawal after a start request has
// begun does not cancel the physical print.
func (c *Controller) SetPrintConfirmation(confirmed bool) View {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.view.PrintState == "in_progress" {
		c.view.PrintMessage = "Physical readiness confirmation cannot cancel a start request that has already begun."
		c.bumpLocked()
		return cloneView(c.view)
	}
	c.printConfirmed = confirmed
	if !confirmed {
		c.printConfirmWithdrawn = true
		c.printConfirmEpoch++
	} else {
		c.printConfirmWithdrawn = false
	}
	if !confirmed && (c.printAuth != nil || c.view.PrintCanStart || c.view.PrintState == "authorized") {
		c.printAuth = nil
		c.view.PrintCanStart = false
		c.view.PrintCanAuthorize = c.view.PrintPreflight != 0 && c.view.Connection == ConnectionConnected
		c.view.PrintState = "not_requested"
		c.view.PrintLabel = "Print readiness passed"
		c.view.PrintMessage = "Physical readiness confirmation was withdrawn. Authorize the print again."
		c.appendLogLocked(c.view.PrintMessage)
	}
	c.refreshPrintAvailabilityLocked()
	c.bumpLocked()
	return cloneView(c.view)
}

func (c *Controller) preservePrintLocked(previous View) {
	c.printAuth = nil
	c.printConfirmed = false
	c.printConfirmWithdrawn = false
	c.printConfirmEpoch++
	c.view.PrintState = previous.PrintState
	c.view.PrintLabel = previous.PrintLabel
	c.view.PrintMessage = previous.PrintMessage
	c.view.PrintReady = "Not current"
	c.view.PrintVerified = "Not current"
	c.view.PrintFile = previous.PrintFile
	c.view.PrintDetails = previous.PrintDetails
	c.view.PrintEndpoint = previous.PrintEndpoint
	c.view.PrintControlsNote = printControlsNote
	c.view.PrintCanCheck = false
	c.view.PrintCanAuthorize = false
	c.view.PrintCanStart = false
	c.view.PrintConfirmVisible = false
	c.view.PrintPrepared = unavailable
	if c.view.PrintState == "in_progress" {
		c.view.PrintState = "uncertain"
		c.view.PrintLabel = "Start outcome uncertain"
		c.view.PrintMessage = "The connection changed during the start request. Inspect the printer before another start. OpenXMaker will not retry automatically."
	}
	c.sealAttemptLocked(c.view.PrintState, c.view.PrintLabel, c.view.PrintMessage)
}

func (c *Controller) invalidatePrintLocked(reason string) {
	c.printAuth = nil
	c.printConfirmed = false
	c.printConfirmWithdrawn = false
	c.printConfirmEpoch++
	c.printRecord = printPreflight{}
	c.view.PrintCanAuthorize = false
	c.view.PrintCanStart = false
	c.view.PrintConfirmVisible = false
	c.view.PrintPreflight = 0
	c.view.PrintReady = "Not current"
	c.view.PrintVerified = "Not current"
	if c.printAttempt != nil {
		c.restoreAttemptLocked()
		if reason != "" {
			c.view.PrintHistory = reason
		}
		return
	}
	c.view.PrintState = "not_requested"
	c.view.PrintLabel = "Print not requested"
	c.view.PrintFile = unavailable
	c.view.PrintEndpoint = ""
	if reason != "" {
		c.view.PrintMessage = reason
	}
}

func (c *Controller) restoreAttemptLocked() {
	attempt := c.printAttempt
	if attempt == nil {
		return
	}
	c.view.PrintState = attempt.state
	c.view.PrintLabel = attempt.label
	c.view.PrintMessage = attempt.message
	c.view.PrintFile = attempt.name
	c.view.PrintEndpoint = attempt.endpoint
	c.view.PrintUncertain = attempt.state == "uncertain"
	c.view.PrintHistorical = c.prepareGen != attempt.prepareGen || (c.preparedName != "" && c.preparedName != attempt.name)
	if c.view.PrintHistorical {
		c.view.PrintHistory = "Earlier " + attempt.label + " for " + attempt.name + " on " + attempt.endpoint + " does not describe the current model."
	}
}

func (c *Controller) sealAttemptLocked(state, label, message string) {
	if state != "uncertain" && state != "acknowledged" && state != "observed" && state != "ready_after" {
		return
	}
	src := c.printPending
	if src == nil {
		src = &printAttempt{name: c.view.PrintFile, endpoint: c.view.PrintEndpoint, size: c.preparedSize, sha256: c.preparedSHA256, prepareGen: c.prepareGen}
	}
	c.printAttempt = &printAttempt{
		state:      state,
		label:      label,
		message:    message,
		name:       src.name,
		endpoint:   src.endpoint,
		size:       src.size,
		sha256:     src.sha256,
		prepareGen: src.prepareGen,
	}
	c.view.PrintState = state
	c.view.PrintLabel = label
	c.view.PrintMessage = message
	c.view.PrintFile = src.name
	c.view.PrintEndpoint = src.endpoint
	c.view.PrintUncertain = state == "uncertain"
}

func (c *Controller) unresolvedOnLocked(host string) bool {
	return c.printAttempt != nil && c.printAttempt.state == "uncertain" && c.printAttempt.endpoint == host
}

func (c *Controller) notePrintLinkLocked() {
	switch c.view.PrintState {
	case "acknowledged", "observed", "in_progress":
		c.view.PrintMessage = "Connection lost. The current physical print state is unknown. OpenXMaker will not send another printer command automatically."
		c.view.PrintCanStart = false
	}
}

func (c *Controller) CheckPrintReadiness() (View, error) {
	op, err := c.startUploadOp()
	if err != nil {
		return c.Snapshot(), err
	}
	defer c.uploadWG.Done()
	c.mu.Lock()
	if c.view.Connection != ConnectionConnected || c.sessionCtx == nil {
		c.view.PrintMessage = "Print preflight requires a connected printer."
		c.view.PrintCanAuthorize = false
		c.view.PrintCanStart = false
		c.finishUploadOpLocked(op)
		view := cloneView(c.view)
		c.mu.Unlock()
		return view, fmt.Errorf("%s", view.PrintMessage)
	}
	if c.unresolvedOnLocked(c.view.Address) {
		c.restoreAttemptLocked()
		c.view.PrintCanAuthorize = false
		c.view.PrintCanStart = false
		c.finishUploadOpLocked(op)
		view := cloneView(c.view)
		c.mu.Unlock()
		return view, fmt.Errorf("start outcome for %s on %s is still uncertain; inspect the printer and acknowledge that inspection before another print authorization", c.printAttempt.name, c.view.Address)
	}
	snap, snapErr := c.currentUploadSnapshotLocked()
	if snapErr != nil {
		c.view.PrintMessage = snapErr.Error()
		c.finishUploadOpLocked(op)
		view := cloneView(c.view)
		c.mu.Unlock()
		return view, snapErr
	}
	session := c.session
	host := c.view.Address
	parent := c.sessionCtx
	c.view.PrintState = "in_progress"
	c.view.PrintLabel = "Checking print readiness"
	c.view.PrintCanStart = false
	c.view.PrintCanAuthorize = false
	c.printAuth = nil
	c.printConfirmed = false
	c.printConfirmWithdrawn = false
	c.printConfirmEpoch++
	c.mu.Unlock()

	if snap.class != app.PrintClassTranslated || !snap.ok {
		return c.failPrint(op, fmt.Errorf("only an independently validated translated Xcode file can be printed"))
	}
	deps := c.printDeps(host)
	ctx, cancel := context.WithTimeout(parent, c.timeout)
	defer cancel()
	state, info, err := deps.Status(ctx)
	if err != nil {
		return c.failPrint(op, err)
	}
	if err := app.PrintStartReadiness(state, info); err != nil {
		return c.failPrint(op, err)
	}
	names, err := deps.List(ctx)
	if err != nil {
		return c.failPrint(op, err)
	}
	count := 0
	for _, have := range names {
		if have == snap.name {
			count++
		}
	}
	if count != 1 {
		return c.failPrint(op, fmt.Errorf("stored file %s was not found exactly once", snap.name))
	}
	stored, err := deps.Download(ctx, snap.name, snap.size, snap.sha256)
	if err != nil {
		return c.failPrint(op, err)
	}
	if int64(len(stored)) != snap.size || app.PayloadSHA256(stored) != snap.sha256 {
		return c.failPrint(op, fmt.Errorf("stored file does not match the prepared model"))
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.session != session || !c.preparedMatchesLocked(snap) {
		c.invalidatePrintLocked("Print preflight expired because the model or connection changed.")
		c.finishUploadOpLocked(op)
		view := cloneView(c.view)
		return view, fmt.Errorf("%s", view.PrintMessage)
	}
	c.printRecord = printPreflight{id: c.view.Generation, name: snap.name, size: snap.size, sha256: snap.sha256, session: session, endpoint: host}
	c.view.PrintPreflight = c.printRecord.id
	if c.printAttempt == nil {
		c.view.PrintState = "not_requested"
		c.view.PrintLabel = "Print readiness passed"
	} else {
		c.restoreAttemptLocked()
	}
	c.view.PrintReady = "Ready"
	c.view.PrintVerified = "Stored and verified"
	if c.printAttempt == nil {
		c.view.PrintFile = snap.name
		c.view.PrintEndpoint = host
	}
	c.view.PrintHistorical = c.printAttempt != nil && c.printAttempt.name != snap.name
	c.view.PrintCanAuthorize = true
	c.view.PrintCanStart = false
	c.view.PrintControlsNote = printControlsNote
	c.view.PrintMessage = "Stored file matches the prepared model. Printing still requires separate authorization. Confirm the build plate is clear and the printer is physically ready."
	c.view.PrintDetails = fmt.Sprintf("%s · %d bytes · SHA-256 %s · %s", snap.name, snap.size, snap.sha256, host)
	c.appendLogLocked("Print readiness passed for " + snap.name + ".")
	c.refreshPrintAvailabilityLocked()
	c.finishUploadOpLocked(op)
	return cloneView(c.view), nil
}

func (c *Controller) AuthorizePrint(preflightID uint64, confirmed bool) (View, error) {
	op, err := c.startUploadOp()
	if err != nil {
		return c.Snapshot(), err
	}
	defer c.uploadWG.Done()
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.unresolvedOnLocked(c.view.Address) {
		c.restoreAttemptLocked()
		c.finishUploadOpLocked(op)
		return cloneView(c.view), fmt.Errorf("start outcome for %s on %s is still uncertain", c.printAttempt.name, c.view.Address)
	}
	if !confirmed {
		c.view.PrintMessage = "Print authorization requires an explicit confirmation that the build plate is clear."
		c.finishUploadOpLocked(op)
		return cloneView(c.view), fmt.Errorf("%s", c.view.PrintMessage)
	}
	if c.printConfirmWithdrawn {
		c.view.PrintMessage = "Physical readiness confirmation was withdrawn. Authorize the print again."
		c.finishUploadOpLocked(op)
		return cloneView(c.view), fmt.Errorf("%s", c.view.PrintMessage)
	}
	c.printConfirmed = true
	rec := c.printRecord
	if preflightID == 0 || preflightID != rec.id || preflightID != c.view.PrintPreflight {
		c.finishUploadOpLocked(op)
		return cloneView(c.view), fmt.Errorf("print confirmation does not match the displayed preflight")
	}
	snap, snapErr := c.currentUploadSnapshotLocked()
	if snapErr != nil {
		c.invalidatePrintLocked(snapErr.Error())
		c.finishUploadOpLocked(op)
		return cloneView(c.view), snapErr
	}
	if rec.id == 0 || rec.session != c.session || rec.endpoint != c.view.Address || !c.preparedMatchesLocked(snap) || snap.name != rec.name || snap.size != rec.size || snap.sha256 != rec.sha256 || snap.class != app.PrintClassTranslated {
		c.invalidatePrintLocked("Print authorization does not match the current model and preflight.")
		c.finishUploadOpLocked(op)
		return cloneView(c.view), fmt.Errorf("%s", c.view.PrintMessage)
	}
	if !c.printConfirmed {
		c.finishUploadOpLocked(op)
		return cloneView(c.view), fmt.Errorf("print authorization requires an explicit confirmation that the build plate is clear")
	}
	c.printAuth = &printGrant{prepareGen: snap.prepareGen, preflight: rec.id, name: rec.name, size: rec.size, sha256: rec.sha256, session: rec.session, endpoint: rec.endpoint}
	c.view.PrintState = "authorized"
	c.view.PrintLabel = "Print authorized"
	c.view.PrintCanAuthorize = false
	c.view.PrintCanStart = true
	c.view.PrintConfirmVisible = true
	c.view.PrintMessage = "Authorized once for " + rec.name + ". Starting sends one start request and does not upload the file again."
	c.appendLogLocked(c.view.PrintLabel + ".")
	c.finishUploadOpLocked(op)
	return cloneView(c.view), nil
}

func (c *Controller) BeginAuthorizedPrint() (View, error) {
	op, err := c.startUploadOp()
	if err != nil {
		return c.Snapshot(), err
	}
	defer c.uploadWG.Done()
	c.mu.Lock()
	grant := c.printAuth
	snap, snapErr := c.currentUploadSnapshotLocked()
	if snapErr != nil {
		c.printAuth = nil
		c.view.PrintCanStart = false
		c.view.PrintMessage = snapErr.Error()
		c.finishUploadOpLocked(op)
		view := cloneView(c.view)
		c.mu.Unlock()
		return view, snapErr
	}
	session := c.session
	host := c.view.Address
	parent := c.sessionCtx
	if !c.printConfirmed {
		c.printAuth = nil
		c.view.PrintCanStart = false
		c.view.PrintCanAuthorize = c.view.PrintPreflight != 0
		c.view.PrintConfirmVisible = c.view.PrintPreflight != 0
		c.view.PrintMessage = "Physical readiness confirmation was withdrawn. Authorize the print again."
		c.finishUploadOpLocked(op)
		view := cloneView(c.view)
		c.mu.Unlock()
		return view, fmt.Errorf("%s", view.PrintMessage)
	}
	if grant == nil || parent == nil || grant.session != session || grant.endpoint != host || !c.preparedMatchesLocked(snap) || snap.name != grant.name || snap.size != grant.size || snap.sha256 != grant.sha256 || c.printRecord.id != grant.preflight {
		c.printAuth = nil
		c.view.PrintCanStart = false
		c.view.PrintMessage = "Print authorization is no longer valid."
		c.finishUploadOpLocked(op)
		view := cloneView(c.view)
		c.mu.Unlock()
		return view, fmt.Errorf("%s", view.PrintMessage)
	}
	c.printAuth = nil
	c.printRecord = printPreflight{}
	c.view.PrintPreflight = 0
	c.view.PrintCanAuthorize = false
	body := append([]byte(nil), snap.body...)
	c.printPending = &printAttempt{
		name:       grant.name,
		endpoint:   grant.endpoint,
		size:       grant.size,
		sha256:     grant.sha256,
		prepareGen: grant.prepareGen,
	}
	c.view.PrintState = "in_progress"
	c.view.PrintLabel = "Start request in progress"
	c.view.PrintFile = grant.name
	c.view.PrintEndpoint = grant.endpoint
	c.view.PrintCanStart = false
	c.view.PrintMessage = "One start request is in progress. It will not be retried automatically."
	c.mu.Unlock()

	deps := c.printDeps(host)
	ctx, cancel := context.WithTimeout(parent, c.timeout)
	defer cancel()
	result := app.ExecuteBoundTranslatedPrint(ctx, deps, body, grant.name, true)
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.session != session {
		c.view.PrintCanStart = false
		c.sealAttemptLocked("uncertain", "Start outcome uncertain", "The connection changed during the start request for "+grant.name+" on "+grant.endpoint+". Inspect the printer. Closing OpenXMaker does not stop a physical print.")
		c.finishUploadOpLocked(op)
		return cloneView(c.view), fmt.Errorf("%s", c.view.PrintMessage)
	}
	c.view.PrintCanStart = false
	c.view.PrintEndpoint = host
	c.view.PrintFile = grant.name
	switch result.Outcome {
	case app.TranslatedStartAcknowledged:
		c.view.PrintState = "acknowledged"
		c.view.PrintLabel = "Start acknowledged"
		c.view.PrintMessage = "The printer acknowledged the start request. That is not proof that printing has started or finished. " + result.Message
	case app.TranslatedStartRejected:
		c.view.PrintState = "not_requested"
		c.view.PrintLabel = "Start rejected"
		c.view.PrintMessage = result.Message
	case app.TranslatedStartUncertain:
		c.view.PrintState = "uncertain"
		c.view.PrintLabel = "Start outcome uncertain"
		c.view.PrintMessage = result.Message + " Inspect the printer and refresh its status before another start."
	default:
		c.view.PrintState = "not_requested"
		c.view.PrintLabel = "Print not requested"
		c.view.PrintMessage = result.Message
	}
	c.sealAttemptLocked(c.view.PrintState, c.view.PrintLabel, c.view.PrintMessage)
	c.appendLogLocked(c.view.PrintLabel + ".")
	c.finishUploadOpLocked(op)
	if result.Outcome == app.TranslatedStartAcknowledged || result.Outcome == app.TranslatedStartUncertain {
		return cloneView(c.view), nil
	}
	if result.Outcome == app.TranslatedStartNotAttempted || result.Outcome == app.TranslatedStartRejected {
		return cloneView(c.view), fmt.Errorf("%s", result.Message)
	}
	return cloneView(c.view), nil
}

func (c *Controller) preparedMatchesLocked(snap uploadSnapshot) bool {
	return snap.ok && snap.body != nil && snap.class == app.PrintClassTranslated && snap.prepareGen == c.prepareGen && snap.sha256 != ""
}

func (c *Controller) failPrint(op uint64, err error) (View, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.printAuth = nil
	c.printRecord = printPreflight{}
	c.view.PrintCanAuthorize = false
	c.view.PrintCanStart = false
	c.view.PrintPreflight = 0
	c.view.PrintReady = "Not ready"
	c.view.PrintVerified = "Not verified"
	if c.printAttempt != nil {
		c.restoreAttemptLocked()
		c.view.PrintMessage = err.Error() + " " + c.printAttempt.message
	} else {
		c.view.PrintState = "not_requested"
		c.view.PrintLabel = "Print readiness failed"
		c.view.PrintMessage = err.Error()
	}
	c.appendLogLocked("Print readiness failed.")
	c.finishUploadOpLocked(op)
	c.refreshPrintAvailabilityLocked()
	return cloneView(c.view), err
}

func (c *Controller) ResolvePrintUncertainty(inspected bool) (View, error) {
	op, err := c.startUploadOp()
	if err != nil {
		return c.Snapshot(), err
	}
	defer c.uploadWG.Done()
	c.mu.Lock()
	attempt := c.printAttempt
	host := c.view.Address
	session := c.session
	parent := c.sessionCtx
	if !inspected || attempt == nil || attempt.state != "uncertain" {
		c.finishUploadOpLocked(op)
		view := cloneView(c.view)
		c.mu.Unlock()
		return view, fmt.Errorf("uncertain print resolution requires the operator to confirm the printer was inspected")
	}
	if c.view.Connection != ConnectionConnected || parent == nil || host != attempt.endpoint {
		c.finishUploadOpLocked(op)
		view := cloneView(c.view)
		c.mu.Unlock()
		return view, fmt.Errorf("reconnect to %s before resolving the uncertain start", attempt.endpoint)
	}
	c.mu.Unlock()
	deps := c.printDeps(host)
	ctx, cancel := context.WithTimeout(parent, c.timeout)
	defer cancel()
	state, info, statusErr := deps.Status(ctx)
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.session != session || c.view.Address != host || c.view.Connection != ConnectionConnected || c.printAttempt == nil || c.printAttempt.state != "uncertain" || c.printAttempt.endpoint != attempt.endpoint || c.printAttempt.name != attempt.name || c.printAttempt.sha256 != attempt.sha256 {
		c.restoreAttemptLocked()
		c.finishUploadOpLocked(op)
		return cloneView(c.view), fmt.Errorf("the printer connection changed before the uncertain start could be resolved")
	}
	if statusErr != nil {
		c.restoreAttemptLocked()
		c.finishUploadOpLocked(op)
		return cloneView(c.view), statusErr
	}
	if err := app.PrintStartReadiness(state, info); err != nil {
		c.restoreAttemptLocked()
		c.finishUploadOpLocked(op)
		return cloneView(c.view), fmt.Errorf("fresh printer status did not pass strict readiness: %w", err)
	}
	c.printAttempt = nil
	c.view.PrintUncertain = false
	c.view.PrintState = "not_requested"
	c.view.PrintLabel = "Uncertain start inspected"
	c.view.PrintCanAuthorize = false
	c.view.PrintCanStart = false
	c.view.PrintFile = attempt.name
	c.view.PrintEndpoint = attempt.endpoint
	c.view.PrintReady = "Not current"
	c.view.PrintVerified = "Not current"
	c.view.PrintMessage = "The printer was inspected after an uncertain start of " + attempt.name + " on " + attempt.endpoint + ". Fresh status was read. A ready status does not prove the earlier print never started. Another start needs a new readiness check and authorization. OpenXMaker did not retry."
	c.appendLogLocked(c.view.PrintLabel + ".")
	c.finishUploadOpLocked(op)
	return cloneView(c.view), nil
}

func (c *Controller) refreshPrintAvailabilityLocked() {
	if c.preparedName != "" && c.view.ModelState == ModelPassed {
		c.view.PrintPrepared = c.preparedName
	} else {
		c.view.PrintPrepared = unavailable
	}
	c.view.PrintCanCheck = c.view.Connection == ConnectionConnected && c.view.ModelState == ModelPassed && c.preparedClass == app.PrintClassTranslated && !c.uploadBusy && !c.unresolvedOnLocked(c.view.Address)
	c.view.PrinterPrinting = c.printerPrinting
	if err := c.storedFilePrepareAllowedLocked(); err != nil {
		c.view.FilesCanPrepare = false
		c.view.FilesPrepareNote = err.Error()
	} else {
		c.view.FilesCanPrepare = true
		c.view.FilesPrepareNote = ""
	}
	c.view.UploadAckRequired = c.view.UploadStorageWarning
	c.view.PrintConfirmVisible = c.view.Connection == ConnectionConnected && (c.view.PrintCanAuthorize || c.view.PrintCanStart || c.view.PrintState == "authorized")
	c.view.PrintControlsNote = printControlsNote
	if c.printAttempt != nil {
		c.view.PrintFile = c.printAttempt.name
		c.view.PrintEndpoint = c.printAttempt.endpoint
		c.view.PrintUncertain = c.printAttempt.state == "uncertain"
		c.view.PrintHistorical = c.prepareGen != c.printAttempt.prepareGen || (c.preparedName != "" && c.preparedName != c.printAttempt.name)
	}
}
