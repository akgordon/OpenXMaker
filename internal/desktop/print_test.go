package desktop

import (
	"context"
	"strings"
	"sync"
	"testing"
	"time"

	"openxmaker/internal/app"
	"openxmaker/internal/printer"
)

type scriptedStart struct {
	mu        sync.Mutex
	state     []byte
	info      []byte
	names     []string
	listSeq   [][]string
	listN     int
	download  []byte
	starts    int
	downloads int
	ack       printer.StartAck
	startErr  error
	statusErr error
	onStatus  func()
	block     chan struct{}
}

func (s *scriptedStart) deps() app.TranslatedStartDeps {
	return app.TranslatedStartDeps{
		Status: func(context.Context) ([]byte, []byte, error) {
			if s.onStatus != nil {
				s.onStatus()
			}
			s.mu.Lock()
			defer s.mu.Unlock()
			if s.statusErr != nil {
				return nil, nil, s.statusErr
			}
			return append([]byte(nil), s.state...), append([]byte(nil), s.info...), nil
		},
		List: func(context.Context) ([]string, error) {
			s.mu.Lock()
			defer s.mu.Unlock()
			if s.listN < len(s.listSeq) {
				names := append([]string(nil), s.listSeq[s.listN]...)
				s.listN++
				return names, nil
			}
			return append([]string(nil), s.names...), nil
		},
		Download: func(context.Context, string, int64, string) ([]byte, error) {
			s.mu.Lock()
			defer s.mu.Unlock()
			s.downloads++
			return append([]byte(nil), s.download...), nil
		},
		Start: func(ctx context.Context, name string) app.TranslatedStartCall {
			if s.block != nil {
				select {
				case <-s.block:
				case <-ctx.Done():
					return app.TranslatedStartCall{Attempted: true, Err: ctx.Err(), Ack: printer.StartAck{Outcome: printer.StartAckUncertain}}
				}
			}
			s.mu.Lock()
			defer s.mu.Unlock()
			s.starts++
			return app.TranslatedStartCall{Attempted: true, Err: s.startErr, Ack: s.ack}
		},
	}
}

func printController(t *testing.T, script *scriptedStart) *Controller {
	t.Helper()
	ctrl := prepareController(t)
	ctrl.printFactory = func(string) app.TranslatedStartDeps { return script.deps() }
	ctrl.session = 1
	ctrl.sessionCtx = context.Background()
	ctrl.view.Connection = ConnectionConnected
	ctrl.view.Address = "printer.local"
	return ctrl
}

func TestPrintPreflightRejectsOfflineAndMissingModel(t *testing.T) {
	ctrl := prepareController(t)
	if _, err := ctrl.CheckPrintReadiness(); err == nil || !strings.Contains(err.Error(), "connected") {
		t.Fatalf("offline preflight: %v", err)
	}
	state, info := readyUploadState()
	ctrl = printController(t, &scriptedStart{state: state, info: info})
	if _, err := ctrl.CheckPrintReadiness(); err == nil {
		t.Fatal("missing prepared model accepted")
	}
}

func TestPrintPreflightStoredFileAndSingleStart(t *testing.T) {
	state, info := readyUploadState()
	script := &scriptedStart{state: state, info: info, ack: printer.StartAck{Outcome: printer.StartAckAcknowledged, Message: "Start print done."}}
	ctrl := printController(t, script)
	prepareTranslated(t, ctrl)
	script.names = []string{ctrl.preparedName}
	script.download = append([]byte(nil), ctrl.preparedBytes...)
	view, err := ctrl.CheckPrintReadiness()
	if err != nil || !view.PrintCanAuthorize || view.UploadBusy || view.PrintVerified != "Stored and verified" {
		t.Fatalf("preflight %+v %v", view.PrintMessage, err)
	}
	if view.PrintCanStart {
		t.Fatal("preflight authorized printing")
	}
	if _, err := ctrl.AuthorizePrint(view.PrintPreflight, false); err == nil {
		t.Fatal("authorization without confirmation")
	}
	if _, err := ctrl.AuthorizePrint(view.PrintPreflight+1, true); err == nil {
		t.Fatal("stale preflight accepted")
	}
	view, err = ctrl.AuthorizePrint(view.PrintPreflight, true)
	if err != nil || !view.PrintCanStart || view.PrintState != "authorized" {
		t.Fatalf("authorize %+v %v", view, err)
	}
	view, err = ctrl.BeginAuthorizedPrint()
	if err != nil || view.PrintState != "acknowledged" || view.UploadBusy || script.starts != 1 {
		t.Fatalf("start %+v starts %d %v", view.PrintLabel, script.starts, err)
	}
	if _, err := ctrl.BeginAuthorizedPrint(); err == nil {
		t.Fatal("authorization was reusable")
	}
	if script.starts != 1 {
		t.Fatalf("start retried: %d", script.starts)
	}
}

func TestPrintRejectsStatus5AndHashMismatch(t *testing.T) {
	state, info := status5State()
	script := &scriptedStart{state: state, info: info}
	ctrl := printController(t, script)
	prepareTranslated(t, ctrl)
	script.names = []string{ctrl.preparedName}
	script.download = append([]byte(nil), ctrl.preparedBytes...)
	if _, err := ctrl.CheckPrintReadiness(); err == nil || !strings.Contains(err.Error(), "status 5") {
		t.Fatalf("status 5: %v", err)
	}
	state, info = readyUploadState()
	script.state, script.info = state, info
	script.download = []byte("changed")
	if _, err := ctrl.CheckPrintReadiness(); err == nil || !strings.Contains(err.Error(), "does not match") {
		t.Fatalf("mismatch: %v", err)
	}
}

func TestPrintAuthorizationStaleAfterModelClear(t *testing.T) {
	state, info := readyUploadState()
	script := &scriptedStart{state: state, info: info}
	ctrl := printController(t, script)
	prepareTranslated(t, ctrl)
	script.names = []string{ctrl.preparedName}
	script.download = append([]byte(nil), ctrl.preparedBytes...)
	if _, err := ctrl.CheckPrintReadiness(); err != nil {
		t.Fatal(err)
	}
	if _, err := ctrl.AuthorizePrint(ctrl.Snapshot().PrintPreflight, true); err != nil {
		t.Fatal(err)
	}
	ctrl.ClearModel()
	if _, err := ctrl.BeginAuthorizedPrint(); err == nil {
		t.Fatal("cleared model remained authorized")
	}
}

func TestPrintStartUncertainDoesNotRetry(t *testing.T) {
	state, info := readyUploadState()
	script := &scriptedStart{state: state, info: info, ack: printer.StartAck{Outcome: printer.StartAckUncertain}, startErr: context.DeadlineExceeded}
	ctrl := printController(t, script)
	prepareTranslated(t, ctrl)
	script.names = []string{ctrl.preparedName}
	script.download = append([]byte(nil), ctrl.preparedBytes...)
	if _, err := ctrl.CheckPrintReadiness(); err != nil {
		t.Fatal(err)
	}
	if _, err := ctrl.AuthorizePrint(ctrl.Snapshot().PrintPreflight, true); err != nil {
		t.Fatal(err)
	}
	view, err := ctrl.BeginAuthorizedPrint()
	if err != nil || view.PrintState != "uncertain" || script.starts != 1 {
		t.Fatalf("uncertain %+v starts %d %v", view.PrintLabel, script.starts, err)
	}
	if _, err := ctrl.BeginAuthorizedPrint(); err == nil || script.starts != 1 {
		t.Fatalf("retried uncertain start: %v starts %d", err, script.starts)
	}
}

func TestShutdownWaitsForPrintStart(t *testing.T) {
	state, info := readyUploadState()
	script := &scriptedStart{state: state, info: info, ack: printer.StartAck{Outcome: printer.StartAckAcknowledged}, block: make(chan struct{})}
	ctrl := printController(t, script)
	prepareTranslated(t, ctrl)
	script.names = []string{ctrl.preparedName}
	script.download = append([]byte(nil), ctrl.preparedBytes...)
	if _, err := ctrl.CheckPrintReadiness(); err != nil {
		t.Fatal(err)
	}
	if _, err := ctrl.AuthorizePrint(ctrl.Snapshot().PrintPreflight, true); err != nil {
		t.Fatal(err)
	}
	done := make(chan struct{})
	go func() {
		_, _ = ctrl.BeginAuthorizedPrint()
		close(done)
	}()
	time.Sleep(50 * time.Millisecond)
	close(script.block)
	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Fatal("print start did not finish")
	}
	ctrl.Shutdown()
}

func TestPrintFinalInventoryRejectsDuplicate(t *testing.T) {
	state, info := readyUploadState()
	script := &scriptedStart{state: state, info: info, ack: printer.StartAck{Outcome: printer.StartAckAcknowledged}}
	ctrl := printController(t, script)
	prepareTranslated(t, ctrl)
	script.listSeq = [][]string{{ctrl.preparedName}, {ctrl.preparedName, ctrl.preparedName}}
	script.download = append([]byte(nil), ctrl.preparedBytes...)
	view, err := ctrl.CheckPrintReadiness()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ctrl.AuthorizePrint(view.PrintPreflight, true); err != nil {
		t.Fatal(err)
	}
	view, err = ctrl.BeginAuthorizedPrint()
	if err == nil || script.starts != 0 || view.PrintState == "acknowledged" {
		t.Fatalf("duplicate inventory started: %+v starts %d %v", view.PrintLabel, script.starts, err)
	}
}

func TestUncertainStartRequiresInspection(t *testing.T) {
	state, info := readyUploadState()
	script := &scriptedStart{state: state, info: info, ack: printer.StartAck{Outcome: printer.StartAckUncertain}, startErr: context.DeadlineExceeded}
	ctrl := printController(t, script)
	prepareTranslated(t, ctrl)
	name := ctrl.preparedName
	script.names = []string{name}
	script.download = append([]byte(nil), ctrl.preparedBytes...)
	view, err := ctrl.CheckPrintReadiness()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ctrl.AuthorizePrint(view.PrintPreflight, true); err != nil {
		t.Fatal(err)
	}
	view, err = ctrl.BeginAuthorizedPrint()
	if err != nil || view.PrintState != "uncertain" || !view.PrintUncertain {
		t.Fatalf("uncertain %+v %v", view.PrintState, err)
	}
	if _, err := ctrl.CheckPrintReadiness(); err == nil || !strings.Contains(err.Error(), "uncertain") {
		t.Fatalf("preflight replaced an uncertain start: %v", err)
	}
	ctrl.ClearModel()
	cleared := ctrl.Snapshot()
	if cleared.PrintFile != name || !cleared.PrintUncertain {
		t.Fatalf("clear replaced the uncertain file: %+v", cleared.PrintFile)
	}
	ctrl.session = 2
	ctrl.view.Address = "printer.local"
	ctrl.view.Connection = ConnectionConnected
	if _, err := ctrl.CheckPrintReadiness(); err == nil || !strings.Contains(err.Error(), "uncertain") {
		t.Fatalf("reconnect cleared uncertainty: %v", err)
	}
	if _, err := ctrl.ResolvePrintUncertainty(false); err == nil {
		t.Fatal("resolution without inspection")
	}
	view, err = ctrl.ResolvePrintUncertainty(true)
	if err != nil || view.PrintUncertain || view.PrintCanStart {
		t.Fatalf("resolve %+v %v", view.PrintMessage, err)
	}
	if script.starts != 1 {
		t.Fatalf("resolution retried start: %d", script.starts)
	}
}

func TestHistoricalPrintFileSurvivesReplacement(t *testing.T) {
	state, info := readyUploadState()
	script := &scriptedStart{state: state, info: info, ack: printer.StartAck{Outcome: printer.StartAckAcknowledged}}
	ctrl := printController(t, script)
	prepareTranslated(t, ctrl)
	name := ctrl.preparedName
	script.names = []string{name}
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
	ctrl.ClearModel()
	prepareTranslated(t, ctrl)
	view = ctrl.Snapshot()
	if view.PrintFile != name || !view.PrintHistorical {
		t.Fatalf("historical identity %+v historical %v", view.PrintFile, view.PrintHistorical)
	}
	if view.PrintVerified == "Stored and verified" || view.PrintCanStart {
		t.Fatalf("old verification still current: %s", view.PrintVerified)
	}
}

func TestDisconnectKeepsUncertainStartIdentity(t *testing.T) {
	state, info := readyUploadState()
	script := &scriptedStart{state: state, info: info, ack: printer.StartAck{Outcome: printer.StartAckAcknowledged}, block: make(chan struct{})}
	ctrl := printController(t, script)
	prepareTranslated(t, ctrl)
	script.names = []string{ctrl.preparedName}
	script.download = append([]byte(nil), ctrl.preparedBytes...)
	view, err := ctrl.CheckPrintReadiness()
	if err != nil {
		t.Fatal(err)
	}
	preflight := view.PrintPreflight
	if _, err := ctrl.AuthorizePrint(preflight, true); err != nil {
		t.Fatal(err)
	}
	name, size, sum, gen := ctrl.preparedName, ctrl.preparedSize, ctrl.preparedSHA256, ctrl.prepareGen
	done := make(chan struct{})
	go func() {
		_, _ = ctrl.BeginAuthorizedPrint()
		close(done)
	}()
	time.Sleep(50 * time.Millisecond)
	ctrl.Disconnect()
	close(script.block)
	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Fatal("start did not return after disconnect")
	}
	attempt := ctrl.printAttempt
	if attempt == nil || attempt.state != "uncertain" || attempt.name != name || attempt.size != size || attempt.sha256 != sum || attempt.prepareGen != gen || attempt.endpoint != "printer.local" {
		t.Fatalf("uncertain identity %+v", attempt)
	}
	ctrl.sessionCtx = context.Background()
	ctrl.view.Connection = ConnectionConnected
	ctrl.view.Address = "printer.local"
	ctrl.view.ModelState = ModelPassed
	if _, err := ctrl.AuthorizePrint(preflight, true); err == nil {
		t.Fatal("reconnect authorized another start")
	}
	view, err = ctrl.ResolvePrintUncertainty(true)
	if err != nil || view.PrintUncertain {
		t.Fatalf("resolve %+v %v", view.PrintMessage, err)
	}
	if _, err := ctrl.AuthorizePrint(preflight, true); err == nil {
		t.Fatal("consumed preflight was authorized again")
	}
}

func TestStartConsumesPreflight(t *testing.T) {
	state, info := readyUploadState()
	script := &scriptedStart{state: state, info: info, ack: printer.StartAck{Outcome: printer.StartAckRejected}}
	ctrl := printController(t, script)
	prepareTranslated(t, ctrl)
	script.names = []string{ctrl.preparedName}
	script.download = append([]byte(nil), ctrl.preparedBytes...)
	view, err := ctrl.CheckPrintReadiness()
	if err != nil {
		t.Fatal(err)
	}
	id := view.PrintPreflight
	if _, err := ctrl.AuthorizePrint(id, true); err != nil {
		t.Fatal(err)
	}
	if _, err := ctrl.BeginAuthorizedPrint(); err == nil {
		t.Fatal("rejected start returned success")
	}
	if _, err := ctrl.AuthorizePrint(id, true); err == nil {
		t.Fatal("consumed preflight identifier was reused")
	}
	if script.starts != 1 {
		t.Fatalf("starts %d", script.starts)
	}
}

func TestUncertaintyResolutionRequiresFreshReadyStatus(t *testing.T) {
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
	script.statusErr = context.DeadlineExceeded
	if _, err := ctrl.ResolvePrintUncertainty(true); err == nil || !ctrl.Snapshot().PrintUncertain {
		t.Fatal("unavailable status cleared uncertainty")
	}
	script.statusErr = nil
	script.state = []byte(`{"func":"getState"`)
	script.info = []byte(`not-json`)
	if _, err := ctrl.ResolvePrintUncertainty(true); err == nil || !ctrl.Snapshot().PrintUncertain {
		t.Fatal("malformed status cleared uncertainty")
	}
	state, info = readyUploadState()
	script.state, script.info = state, info
	script.onStatus = func() { ctrl.session++ }
	if _, err := ctrl.ResolvePrintUncertainty(true); err == nil || !ctrl.Snapshot().PrintUncertain {
		t.Fatal("changed connection cleared uncertainty")
	}
	script.onStatus = nil
	view, err = ctrl.ResolvePrintUncertainty(true)
	if err != nil || view.PrintUncertain || view.PrintCanStart {
		t.Fatalf("valid resolution %+v %v", view.PrintMessage, err)
	}
	if script.starts != 1 {
		t.Fatalf("resolution sent another start: %d", script.starts)
	}
}
