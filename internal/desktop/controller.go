package desktop

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"time"

	"openxmaker/internal/app"
	"openxmaker/internal/printer"
)

// ClientFactory builds a read-only printer client. Tests inject a mock factory.
type ClientFactory func(host string, port int, timeout time.Duration) (*printer.Client, error)

// Controller owns one desktop connection session and its polling worker.
type Controller struct {
	mu         sync.Mutex
	lifeMu     sync.Mutex
	settings   string
	view       View
	session    uint64
	sessionCtx context.Context
	cancel     context.CancelFunc
	wg         sync.WaitGroup
	pollMu     sync.Mutex
	factory    ClientFactory
	timeout    time.Duration
	interval   time.Duration
	now        func() time.Time
	closed     bool
	lifeCtx    context.Context
	lifeCancel context.CancelFunc

	prepareGen            uint64
	prepareBusy           bool
	prepareWG             sync.WaitGroup
	prepareHook           func()
	inspectHook           func()
	exportHook            func()
	sourcePath            string
	sourceName            string
	sourceKind            string
	sourceBytes           []byte
	sourceSHA256          string
	preparedName          string
	preparedBytes         []byte
	preparedSize          int64
	preparedSHA256        string
	preparedClass         string
	preparedFromPrinter   bool
	uploadAckCurrent      bool
	uploadAckWithdrawn    bool
	uploadAckEpoch        uint64
	printConfirmed        bool
	printConfirmWithdrawn bool
	printConfirmEpoch     uint64

	uploadFactory func(host string) app.TranslatedUploadDeps
	uploadAuth    *uploadGrant
	preflight     uploadPreflight
	recovery      *recoveryRecord
	uploadBusy    bool
	uploadOp      uint64
	uploadWG      sync.WaitGroup
	uploadHook    func()

	printFactory    func(host string) app.TranslatedStartDeps
	printAuth       *printGrant
	printRecord     printPreflight
	printAttempt    *printAttempt
	printPending    *printAttempt
	filesFactory    func(host string) (storedFilesClient, error)
	filesBusy       bool
	filesKind       string
	filesOp         uint64
	filesWG         sync.WaitGroup
	reprintHook     func(context.Context)
	reprintCancel   context.CancelFunc
	reprintActive   int
	printerPrinting bool

	cameraClient       *http.Client
	cameraURL          string
	cameraPort         int
	cameraTimeout      time.Duration
	cameraFPS          int
	cameraGen          uint64
	cameraCancel       context.CancelFunc
	cameraWG           sync.WaitGroup
	cameraChanged      func()
	cameraFrame        []byte
	cameraFrameGen     uint64
	cameraFrameSession uint64
	cameraFrameAct     uint64
	cameraFrameAt      time.Time
	cameraWidth        int
	cameraHeight       int
	cameraRequests     int
	cameraWorkers      int
	cameraPeak         int
}

// NewController loads local settings and does not contact a printer.
func NewController(settingsPath string, factory ClientFactory) *Controller {
	if factory == nil {
		factory = printer.New
	}
	saved := ""
	settings, err := LoadSettings(settingsPath)
	view := emptyView("")
	if err != nil {
		view.Log = append(view.Log, "Local settings could not be read. "+err.Error())
	} else if settings.LastAddress != "" {
		if normalized, validErr := ValidateAddress(settings.LastAddress); validErr == nil {
			saved = normalized
			view = emptyView(saved)
		} else {
			view.Log = append(view.Log, "Saved printer address was ignored because it is invalid.")
		}
	}
	view.Log = append([]string{"Application started."}, view.Log...)
	view.Generation = 1
	lifeCtx, lifeCancel := context.WithCancel(context.Background())
	return &Controller{
		settings:      settingsPath,
		view:          view,
		factory:       factory,
		timeout:       printer.DefaultTimeout,
		interval:      pollEvery,
		now:           time.Now,
		lifeCtx:       lifeCtx,
		lifeCancel:    lifeCancel,
		cameraPort:    cameraPort,
		cameraTimeout: cameraTimeout,
		cameraFPS:     cameraDefaultFPS,
		cameraClient:  newCameraClient(cameraTimeout),
	}
}

// Snapshot returns a copy of the current view.
func (c *Controller) Snapshot() View {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.refreshCameraStaleLocked()
	return cloneView(c.view)
}

// Connect validates the address, reads status once, and starts polling.
func (c *Controller) Connect(address string) (View, error) {
	normalized, err := ValidateAddress(address)
	if err != nil {
		c.mu.Lock()
		c.view.Error = err.Error()
		c.appendLogLocked(err.Error())
		c.bumpLocked()
		view := cloneView(c.view)
		c.mu.Unlock()
		return view, err
	}

	c.lifeMu.Lock()
	c.mu.Lock()
	if c.uploadBusy {
		c.mu.Unlock()
		c.lifeMu.Unlock()
		return c.Snapshot(), fmt.Errorf("a printer upload operation is in progress")
	}
	c.mu.Unlock()
	c.stopSessionLocked()
	c.mu.Lock()
	if c.closed {
		c.mu.Unlock()
		c.lifeMu.Unlock()
		return c.Snapshot(), fmt.Errorf("application is closing")
	}
	c.session++
	c.view.Session = c.session
	session := c.session
	sessionCtx, sessionCancel := context.WithCancel(context.Background())
	c.sessionCtx = sessionCtx
	c.cancel = sessionCancel
	c.clearReadingsLocked()
	c.view.Address = normalized
	c.view.Connection = ConnectionConnecting
	c.view.ConnectionLabel = "Connecting"
	c.view.Ready = ReadyUnknown
	c.view.ReadyLabel = unavailable
	c.view.Error = ""
	c.view.Stale = false
	c.view.Footer = "Connecting · Read-only monitoring"
	c.appendLogLocked("Connecting to " + normalized + "...")
	c.bumpLocked()
	c.wg.Add(1)
	c.mu.Unlock()
	c.lifeMu.Unlock()
	defer c.wg.Done()

	c.pollMu.Lock()
	ctx, cancel := context.WithTimeout(sessionCtx, c.timeout)
	sample, err := c.readSample(ctx, normalized)
	cancel()
	c.pollMu.Unlock()
	if err != nil {
		c.mu.Lock()
		if c.session == session {
			sessionCancel()
			c.cancel = nil
			c.clearReadingsLocked()
			c.view.Address = normalized
			c.view.Connection = ConnectionError
			c.view.ConnectionLabel = "Connection failed"
			c.notePrintLinkLocked()
			c.view.Ready = ReadyUnknown
			c.view.ReadyLabel = unavailable
			c.view.Error = operatorError(err)
			c.view.Footer = "Disconnected · Read-only monitoring"
			c.appendLogLocked("Connection failed: " + err.Error())
			c.bumpLocked()
		}
		view := cloneView(c.view)
		c.mu.Unlock()
		return view, err
	}

	c.mu.Lock()
	if c.session != session || c.closed {
		c.mu.Unlock()
		sessionCancel()
		return c.Snapshot(), fmt.Errorf("connection session was replaced")
	}
	c.applySampleLocked(sample, false)
	c.noteCameraConnectedLocked()
	c.noteRecoveryReconnectLocked()
	c.appendLogLocked("Printer connection established.")
	if sample.ready == ReadyReady {
		c.appendLogLocked("Printer ready.")
	} else if sample.ready == ReadyRecovery {
		c.appendLogLocked("Printer reports Status 5. Power-cycle the printer before another upload or start.")
	} else {
		c.appendLogLocked("Printer connected but not ready.")
	}
	if c.settings != "" {
		if saveErr := SaveSettings(c.settings, Settings{LastAddress: normalized}); saveErr != nil {
			c.appendLogLocked("Could not save the printer address: " + saveErr.Error())
		} else {
			c.view.SavedAddress = normalized
		}
	}
	c.bumpLocked()
	c.wg.Add(1)
	c.mu.Unlock()

	go c.poll(sessionCtx, session, normalized)
	return c.Snapshot(), nil
}

// Disconnect stops polling and clears the live connection state.
// During transmission it cancels the attempt and keeps an uncertain outcome
// for that endpoint. Other upload operations must finish first.
func (c *Controller) Disconnect() View {
	c.lifeMu.Lock()
	c.mu.Lock()
	if c.uploadBusy && c.view.UploadState != UploadTransfer && c.view.PrintState != "in_progress" {
		view := cloneView(c.view)
		c.mu.Unlock()
		c.lifeMu.Unlock()
		return view
	}
	if c.uploadBusy && c.view.PrintState == "in_progress" {
		c.view.PrintState = "uncertain"
		c.view.PrintLabel = "Start outcome uncertain"
		c.view.PrintEndpoint = c.view.Address
		c.view.PrintCanStart = false
		c.view.PrintMessage = "The printer was disconnected during the start request. That does not prove printing did not start. Inspect the printer before another start. OpenXMaker will not retry automatically."
		c.appendLogLocked(c.view.PrintLabel + ".")
	}
	if c.uploadBusy && c.view.UploadState == UploadTransfer {
		c.view.UploadState = UploadUncertain
		c.view.UploadLabel = "Upload outcome uncertain"
		c.view.UploadEndpoint = c.view.Address
		c.view.UploadMessage = "The printer was disconnected during upload. That does not prove the printer received nothing. OpenXMaker will not retry automatically."
		c.view.UploadCanSend = false
		c.appendLogLocked(c.view.UploadLabel + ".")
	}
	c.mu.Unlock()
	c.stopSessionLocked()
	c.mu.Lock()
	saved := c.view.SavedAddress
	address := c.view.Address
	log := append([]string{}, c.view.Log...)
	generation := c.view.Generation
	model := c.view
	c.view = emptyView(saved)
	c.view.Address = address
	c.view.Log = log
	c.view.Generation = generation
	copyModelView(&c.view, model)
	if c.preparedFromPrinter {
		c.prepareGen++
		c.clearModelLocked()
		c.appendLogLocked("Printer-bound stored-file preparation was cleared on disconnect.")
	}
	c.preserveUploadHistoryLocked(model)
	c.preservePrintLocked(model)
	c.refreshPrintAvailabilityLocked()
	c.appendLogLocked("Disconnected.")
	c.bumpLocked()
	view := cloneView(c.view)
	c.mu.Unlock()
	c.lifeMu.Unlock()
	return view
}

// Shutdown cancels the active connection request and polling worker.
func (c *Controller) Shutdown() {
	c.lifeMu.Lock()
	c.mu.Lock()
	c.closed = true
	c.mu.Unlock()
	if c.lifeCancel != nil {
		c.lifeCancel()
	}
	c.stopSessionLocked()
	c.prepareWG.Wait()
	c.uploadWG.Wait()
	c.filesWG.Wait()
	c.cameraWG.Wait()
	c.lifeMu.Unlock()
}

func (c *Controller) stopSessionLocked() {
	c.stopCameraForSession()
	c.mu.Lock()
	cancel := c.cancel
	c.cancel = nil
	c.sessionCtx = nil
	c.session++
	reprintCancel := c.reprintCancel
	c.reprintCancel = nil
	c.printerPrinting = false
	c.view.PrinterPrinting = false
	c.view.FilesCanPrepare = false
	c.mu.Unlock()
	if reprintCancel != nil {
		reprintCancel()
	}
	if cancel != nil {
		cancel()
	}
	c.wg.Wait()
}

func (c *Controller) poll(ctx context.Context, session uint64, address string) {
	defer c.wg.Done()
	ticker := time.NewTicker(c.interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			c.pollOnce(ctx, session, address)
		}
	}
}

func (c *Controller) pollOnce(ctx context.Context, session uint64, address string) {
	c.pollMu.Lock()
	defer c.pollMu.Unlock()
	if ctx.Err() != nil {
		return
	}
	reqCtx, cancel := context.WithTimeout(ctx, c.timeout)
	sample, err := c.readSample(reqCtx, address)
	cancel()

	c.mu.Lock()
	defer c.mu.Unlock()
	if c.session != session || c.closed {
		return
	}
	if err != nil {
		if ctx.Err() != nil {
			return
		}
		c.view.Connection = ConnectionStale
		c.view.ConnectionLabel = "Status stale"
		c.notePrintLinkLocked()
		c.view.Ready = ReadyStale
		c.view.ReadyLabel = "Status stale"
		c.view.Stale = true
		c.view.Error = operatorError(err)
		c.view.Footer = "Status stale · Read-only monitoring"
		c.refreshPrintAvailabilityLocked()
		c.appendLogLocked("Status update failed: " + err.Error())
		c.bumpLocked()
		return
	}
	previousReady := c.view.Ready
	previousMessage := c.view.StatusMessage
	wasStale := c.view.Stale
	c.applySampleLocked(sample, false)
	if wasStale {
		c.appendLogLocked("Printer status updates resumed.")
	}
	if previousReady != c.view.Ready {
		c.appendLogLocked("Printer readiness: " + c.view.ReadyLabel + ".")
	} else if previousMessage != c.view.StatusMessage && c.view.StatusMessage != unavailable {
		c.appendLogLocked("Printer status: " + c.view.StatusMessage)
	}
	c.bumpLocked()
}

type sample struct {
	ready     string
	readyText string
	recovery  string
	printing  bool
	fields    displayFields
	at        time.Time
}

func (c *Controller) readSample(ctx context.Context, address string) (sample, error) {
	client, err := c.factory(address, printer.DefaultPort, c.timeout)
	if err != nil {
		return sample{}, err
	}
	stateRaw, infoRaw, err := app.ReadStrictStartStatus(ctx, client)
	if err != nil {
		return sample{}, err
	}
	ready, label, recovery := classifyReadiness(stateRaw, infoRaw)
	startErr := app.PrintStartReadiness(stateRaw, infoRaw)
	printing := startErr != nil && strings.Contains(startErr.Error(), "already printing")
	tempRaw, tempErr := client.GetPrintTemp(ctx)
	if tempErr != nil {
		tempRaw = nil
	}
	progressRaw, progressErr := client.GetPrintProgress(ctx)
	if progressErr != nil {
		progressRaw = nil
	}
	fields := parseDisplay(stateRaw, infoRaw, tempRaw, progressRaw)
	if recovery != "" && recovery != unavailable {
		fields.recovery = recovery
	} else if fields.recovery == "" {
		fields.recovery = unavailable
	}
	return sample{
		ready:     ready,
		readyText: label,
		recovery:  fields.recovery,
		printing:  printing,
		fields:    fields,
		at:        c.now(),
	}, nil
}

func (c *Controller) applySampleLocked(sample sample, stale bool) {
	c.view.Connection = ConnectionConnected
	c.view.ConnectionLabel = "Connected"
	c.view.Identity = sample.fields.identity
	c.view.Ready = sample.ready
	c.view.ReadyLabel = sample.readyText
	c.view.StatusMessage = sample.fields.message
	c.view.NozzleCurrent = sample.fields.nozzleCurrent
	c.view.NozzleTarget = sample.fields.nozzleTarget
	c.view.ProgressPercent = sample.fields.progress
	c.view.ProgressValue = sample.fields.progressValue
	c.view.CurrentFile = sample.fields.currentFile
	c.view.Elapsed = sample.fields.elapsed
	c.view.Recovery = sample.recovery
	c.view.LastUpdate = formatUpdate(sample.at)
	c.view.Stale = stale
	c.view.Error = ""
	c.printerPrinting = sample.printing
	c.view.PrinterPrinting = sample.printing
	c.refreshPrintAvailabilityLocked()
	if sample.printing && (c.view.PrintState == "acknowledged" || c.view.PrintState == "observed") {
		c.view.PrintState = "observed"
		c.view.PrintLabel = "Printing observed"
		c.view.PrintMessage = "The printer now reports an active print. That observation is separate from the start acknowledgement."
		c.sealAttemptLocked(c.view.PrintState, c.view.PrintLabel, c.view.PrintMessage)
	} else if !sample.printing && sample.ready == ReadyReady && c.view.PrintState == "observed" {
		history := "Earlier active printing was observed for " + c.view.PrintFile + ". Last reported progress " + sample.fields.progress + ", elapsed " + sample.fields.elapsed + ". This is historical."
		c.view.PrintState = "ready_after"
		c.view.PrintLabel = "Printer returned to Ready"
		c.view.PrintMessage = "The printer reports Ready. Physical completion is not independently established."
		c.view.PrintHistory = history
		c.sealAttemptLocked(c.view.PrintState, c.view.PrintLabel, c.view.PrintMessage)
	}
	if sample.ready == ReadyReady {
		c.view.ConnectionLabel = "Connected — Printer ready"
		c.view.Footer = "Connected · Read-only monitoring"
	} else if sample.ready == ReadyRecovery {
		c.view.ConnectionLabel = "Connected — Recovery required"
		c.view.Footer = "Connected · Recovery required"
	} else {
		c.view.ConnectionLabel = "Connected — Printer not ready"
		c.view.Footer = "Connected · Printer not ready"
	}
}

func (c *Controller) clearReadingsLocked() {
	saved := c.view.SavedAddress
	address := c.view.Address
	log := append([]string{}, c.view.Log...)
	generation := c.view.Generation
	session := c.session
	model := c.view
	c.view = emptyView(saved)
	c.view.Address = address
	c.view.Log = log
	c.view.Generation = generation
	c.view.Session = session
	copyModelView(&c.view, model)
	c.preserveUploadHistoryLocked(model)
	c.setCameraDisconnectedLocked()
}

func (c *Controller) bumpLocked() {
	c.view.Generation++
}

func (c *Controller) appendLogLocked(line string) {
	if line == "" {
		return
	}
	if n := len(c.view.Log); n > 0 && c.view.Log[n-1] == line {
		return
	}
	c.view.Log = append(c.view.Log, line)
	if len(c.view.Log) > maxLogLines {
		c.view.Log = append([]string{}, c.view.Log[len(c.view.Log)-maxLogLines:]...)
	}
}

func cloneView(view View) View {
	view.Log = append([]string{}, view.Log...)
	return view
}
