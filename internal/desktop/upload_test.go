package desktop

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"openxmaker/internal/app"
	"openxmaker/internal/printer"
)

type scriptedUpload struct {
	mu         sync.Mutex
	payload    []byte
	download   []byte
	state      []byte
	info       []byte
	postState  []byte
	postInfo   []byte
	names      []string
	listSeq    [][]string
	listN      int
	statusErr  error
	listErr    error
	downErr    error
	statusCall int
	writes     [][]byte
	dials      int
	downloads  int
	afterDial  bool
	onStatus   func()
}

func (s *scriptedUpload) deps() app.TranslatedUploadDeps {
	chunks, err := printer.ChunkLengths(int64(len(s.payload)), app.TranslatedUploadDefaultMaxLen)
	if err != nil {
		panic(err)
	}
	reads := [][]byte{
		[]byte(`{"func":"fileUpload","seq":-1,"result":0}`),
		[]byte(fmt.Sprintf(`{"func":"fileUpload","seq":-2,"totalSeq":%d,"maxLen":%d,"result":0}`, len(chunks), app.TranslatedUploadDefaultMaxLen)),
	}
	for i := range chunks {
		reads = append(reads, []byte(fmt.Sprintf(`{"func":"fileUpload","seq":%d,"totalSeq":%d,"result":0}`, i+1, len(chunks))))
	}
	sock := &uploadScriptSocket{reads: reads, owner: s}
	return app.TranslatedUploadDeps{
		Status: func(context.Context) ([]byte, []byte, error) {
			if s.onStatus != nil {
				s.onStatus()
			}
			s.mu.Lock()
			defer s.mu.Unlock()
			s.statusCall++
			if s.statusErr != nil {
				return nil, nil, s.statusErr
			}
			if s.afterDial {
				s.afterDial = false
				if s.postState != nil {
					return append([]byte(nil), s.postState...), append([]byte(nil), s.postInfo...), nil
				}
			}
			return append([]byte(nil), s.state...), append([]byte(nil), s.info...), nil
		},
		List: func(context.Context) ([]string, error) {
			s.mu.Lock()
			defer s.mu.Unlock()
			if s.listErr != nil {
				return nil, s.listErr
			}
			if s.listN < len(s.listSeq) {
				names := append([]string(nil), s.listSeq[s.listN]...)
				s.listN++
				return names, nil
			}
			return append([]string(nil), s.names...), nil
		},
		Dial: func(context.Context) (printer.TextSocket, error) {
			s.mu.Lock()
			s.dials++
			s.afterDial = true
			s.mu.Unlock()
			return sock, nil
		},
		Download: func(_ context.Context, name string, _ int64) ([]byte, error) {
			s.mu.Lock()
			defer s.mu.Unlock()
			s.downloads++
			if s.downErr != nil {
				return nil, s.downErr
			}
			if name == "" {
				return nil, fmt.Errorf("missing stored name")
			}
			return append([]byte(nil), s.download...), nil
		},
	}
}

type uploadScriptSocket struct {
	mu    sync.Mutex
	reads [][]byte
	owner *scriptedUpload
}

func (s *uploadScriptSocket) WriteMessage(_ int, data []byte) error {
	s.owner.mu.Lock()
	s.owner.writes = append(s.owner.writes, append([]byte(nil), data...))
	s.owner.mu.Unlock()
	return nil
}

func (s *uploadScriptSocket) ReadMessage() (int, []byte, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.reads) == 0 {
		return 0, nil, fmt.Errorf("no ack")
	}
	raw := s.reads[0]
	s.reads = s.reads[1:]
	return 1, raw, nil
}

func (s *uploadScriptSocket) Close() error { return nil }

func translatedGcode(t *testing.T) string {
	t.Helper()
	return publicValidBarPath(t)
}

func readyUploadState() ([]byte, []byte) {
	return []byte(`{"func":"getState","result":1}`),
		[]byte(`{"func":"getPrintInfo","result":{"Status":1,"Print_Status":1,"RecoveryPrint":false,"Message":"Printer is ready."}}`)
}

func status5State() ([]byte, []byte) {
	return []byte(`{"func":"getState","result":5}`),
		[]byte(`{"func":"getPrintInfo","result":{"Status":5,"Print_Status":5,"RecoveryPrint":false,"Message":"Status 5"}}`)
}

func uploadController(t *testing.T, script *scriptedUpload) *Controller {
	t.Helper()
	ctrl := prepareController(t)
	ctrl.uploadFactory = func(string) app.TranslatedUploadDeps { return script.deps() }
	ctrl.session = 1
	ctrl.sessionCtx = context.Background()
	ctrl.view.Connection = ConnectionConnected
	ctrl.view.Address = "printer.local"
	return ctrl
}

func prepareTranslated(t *testing.T, ctrl *Controller) {
	t.Helper()
	if _, err := ctrl.SelectModel(translatedGcode(t)); err != nil {
		t.Fatal(err)
	}
	if _, err := ctrl.ConvertAndValidate(); err != nil {
		t.Fatal(err)
	}
}

func TestUploadPreflightAndSuccessfulVerification(t *testing.T) {
	ctrl := prepareController(t)
	_, err := ctrl.RefreshUpload()
	if err == nil || !strings.Contains(err.Error(), "not connected") {
		t.Fatalf("offline upload allowed: %v", err)
	}
	state, info := readyUploadState()
	script := &scriptedUpload{state: state, info: info}
	ctrl = uploadController(t, script)
	if _, err := ctrl.RefreshUpload(); err == nil {
		t.Fatal("missing payload accepted")
	}
	prepareTranslated(t, ctrl)
	script.payload = append([]byte(nil), ctrl.preparedBytes...)
	script.download = append([]byte(nil), ctrl.preparedBytes...)
	view, err := ctrl.RefreshUpload()
	if err != nil || !view.UploadCanAuthorize || view.UploadReady != "Ready" || view.UploadStorageWarning {
		t.Fatalf("preflight %+v %v", view, err)
	}
	if _, err := ctrl.AuthorizeUpload(false); err != nil {
		t.Fatal(err)
	}
	view, err = ctrl.RunAuthorizedUpload()
	if err != nil || view.UploadState != UploadVerified || view.UploadLabel != "Stored file verified" {
		t.Fatalf("upload %+v %v", view, err)
	}
	if script.dials != 1 || string(script.writes[0]) != "fileUpload,-1,0" {
		t.Fatalf("dials %d init %q", script.dials, script.writes[0])
	}
	if _, err := ctrl.RunAuthorizedUpload(); err == nil {
		t.Fatal("authorization was reused")
	}
	if script.dials != 1 {
		t.Fatal("upload was retried")
	}
}

func TestUploadRejectsReadinessInventoryAndDuplicates(t *testing.T) {
	state, info := readyUploadState()
	script := &scriptedUpload{state: []byte(`{"func":"getState","result":2}`), info: info}
	ctrl := uploadController(t, script)
	prepareTranslated(t, ctrl)
	if _, err := ctrl.RefreshUpload(); err == nil {
		t.Fatal("non-ready printer authorized")
	}
	script.state = state
	script.listErr = fmt.Errorf("inventory unavailable")
	if _, err := ctrl.RefreshUpload(); err == nil || !strings.Contains(err.Error(), "inventory") {
		t.Fatalf("inventory failure: %v", err)
	}
	script.listErr = nil
	script.names = []string{ctrl.preparedName}
	if _, err := ctrl.RefreshUpload(); err == nil || !strings.Contains(err.Error(), "already stored") {
		t.Fatalf("duplicate: %v", err)
	}
}

func TestUploadStorageWarningAndChangedAuthorization(t *testing.T) {
	state, info := readyUploadState()
	names := make([]string, 0, 9)
	for i := 0; i < 9; i++ {
		names = append(names, fmt.Sprintf("file-%d.xcode", i))
	}
	script := &scriptedUpload{state: state, info: info, names: names}
	ctrl := uploadController(t, script)
	prepareTranslated(t, ctrl)
	script.payload = append([]byte(nil), ctrl.preparedBytes...)
	script.download = append([]byte(nil), script.payload...)
	view, err := ctrl.RefreshUpload()
	if err != nil || view.UploadStorageWarning {
		t.Fatalf("nine files warned %+v %v", view.UploadStorageWarning, err)
	}
	script.names = append(script.names, "tenth.xcode")
	view, err = ctrl.RefreshUpload()
	if err != nil || !view.UploadStorageWarning || !strings.Contains(view.UploadStorageText, "may automatically remove") {
		t.Fatalf("threshold %+v %v", view, err)
	}
	if _, err := ctrl.AuthorizeUpload(false); err == nil {
		t.Fatal("full storage authorized without acknowledgment")
	}
	if _, err := ctrl.AuthorizeUpload(true); err != nil {
		t.Fatal(err)
	}
	script.names = append(script.names, "eleventh.xcode")
	if _, err := ctrl.RunAuthorizedUpload(); err == nil || script.dials != 0 {
		t.Fatalf("changed inventory transmitted dials %d err %v", script.dials, err)
	}
	if _, err := ctrl.AuthorizeUpload(true); err == nil || !strings.Contains(err.Error(), "inventory changed") {
		t.Fatalf("stale acknowledgment authorized a changed inventory: %v", err)
	}
	if _, err := ctrl.AuthorizeUpload(true); err != nil {
		t.Fatal(err)
	}
	ctrl.ClearModel()
	if _, err := ctrl.RunAuthorizedUpload(); err == nil {
		t.Fatal("cleared model remained authorized")
	}

	prepareTranslated(t, ctrl)
	script.payload = append([]byte(nil), ctrl.preparedBytes...)
	script.download = append([]byte(nil), script.payload...)
	if _, err := ctrl.RefreshUpload(); err != nil {
		t.Fatal(err)
	}
	if _, err := ctrl.AuthorizeUpload(true); err != nil {
		t.Fatal(err)
	}
	ctrl.session++
	if _, err := ctrl.RunAuthorizedUpload(); err == nil {
		t.Fatal("changed session remained authorized")
	}
}

func TestUploadVerificationMismatchRecoveryAndStaleCompletion(t *testing.T) {
	state, info := readyUploadState()
	script := &scriptedUpload{state: state, info: info}
	ctrl := uploadController(t, script)
	prepareTranslated(t, ctrl)
	script.payload = append([]byte(nil), ctrl.preparedBytes...)
	script.download = []byte("different")
	if _, err := ctrl.RefreshUpload(); err != nil {
		t.Fatal(err)
	}
	if _, err := ctrl.AuthorizeUpload(false); err != nil {
		t.Fatal(err)
	}
	view, err := ctrl.RunAuthorizedUpload()
	if err == nil || view.UploadState != UploadVerifyFailed {
		t.Fatalf("mismatch %+v %v", view, err)
	}
	script.download = nil
	script.downErr = fmt.Errorf("stored file missing")
	if _, err := ctrl.AuthorizeUpload(false); err != nil {
		t.Fatal(err)
	}
	view, err = ctrl.RunAuthorizedUpload()
	if err == nil || view.UploadState != UploadVerifyFailed {
		t.Fatalf("missing %+v %v", view, err)
	}

	postState, postInfo := status5State()
	script.downErr = nil
	script.download = append([]byte(nil), script.payload...)
	script.postState = postState
	script.postInfo = postInfo
	if _, err := ctrl.AuthorizeUpload(false); err != nil {
		t.Fatal(err)
	}
	view, err = ctrl.RunAuthorizedUpload()
	if err != nil || view.UploadState != UploadRecovery || !view.UploadCanRecover || !strings.Contains(view.UploadMessage, "Turn the printer off") {
		t.Fatalf("status 5 %+v %v", view, err)
	}
	script.postState = nil
	script.postInfo = nil
	script.names = []string{ctrl.preparedName}
	script.statusErr = fmt.Errorf("connection lost")
	if _, err := ctrl.CheckUploadRecovery(); err == nil || !strings.Contains(ctrl.Snapshot().UploadMessage, "does not mean recovery succeeded") {
		t.Fatal(err)
	}
	script.statusErr = nil
	script.state = []byte(`{"func":"getState","result":2}`)
	if _, err := ctrl.CheckUploadRecovery(); err == nil {
		t.Fatal("non-ready recovery accepted")
	}
	script.state = state
	view, err = ctrl.CheckUploadRecovery()
	if err != nil || view.UploadState != UploadVerified || strings.Contains(view.UploadMessage, "recovery is required") {
		t.Fatalf("recovery %+v %v", view, err)
	}
	script.download = []byte("changed-after-recovery")
	ctrl.recovery = &recoveryRecord{host: "printer.local", name: ctrl.preparedName, size: ctrl.preparedSize, sha256: ctrl.preparedSHA256, prepareGen: ctrl.prepareGen}
	ctrl.view.UploadState = UploadRecovery
	ctrl.view.UploadCanRecover = true
	view, err = ctrl.CheckUploadRecovery()
	if err == nil || view.UploadState != UploadVerifyFailed {
		t.Fatalf("changed after recovery %+v %v", view, err)
	}

	script.download = append([]byte(nil), script.payload...)
	script.names = nil
	if _, err := ctrl.RefreshUpload(); err != nil {
		t.Fatal(err)
	}
	if _, err := ctrl.AuthorizeUpload(false); err != nil {
		t.Fatal(err)
	}
	started := make(chan struct{})
	release := make(chan struct{})
	ctrl.uploadHook = func() {
		close(started)
		<-release
	}
	done := make(chan error, 1)
	go func() {
		_, err := ctrl.RunAuthorizedUpload()
		done <- err
	}()
	<-started
	if _, err := ctrl.RunAuthorizedUpload(); err == nil {
		t.Fatal("overlapping upload accepted")
	}
	ctrl.prepareGen++
	close(release)
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("stale upload did not finish")
	}
	if ctrl.Snapshot().ModelState == ModelPassed && ctrl.Snapshot().UploadState == UploadVerified && ctrl.Snapshot().UploadPrepareGen == ctrl.prepareGen {
		t.Fatal("stale upload applied to the newer model generation")
	}
}

func TestUploadDisconnectAndPreparedPayloadBytes(t *testing.T) {
	state, info := readyUploadState()
	script := &scriptedUpload{state: state, info: info}
	ctrl := uploadController(t, script)
	prepareTranslated(t, ctrl)
	original := append([]byte(nil), ctrl.preparedBytes...)
	script.payload = append([]byte(nil), original...)
	script.download = append([]byte(nil), original...)
	if _, err := ctrl.RefreshUpload(); err != nil {
		t.Fatal(err)
	}
	if _, err := ctrl.AuthorizeUpload(false); err != nil {
		t.Fatal(err)
	}
	view, err := ctrl.RunAuthorizedUpload()
	if err != nil {
		t.Fatal(err)
	}
	var sent []byte
	for _, write := range script.writes {
		if bytes.HasPrefix(write, []byte("fileUpload,1,")) {
			_, chunk, splitErr := printer.SplitChunkMessage(write)
			if splitErr != nil {
				t.Fatal(splitErr)
			}
			sent = append(sent, chunk...)
		}
	}
	if !bytes.Equal(sent, original) {
		t.Fatalf("transmitted %d bytes", len(sent))
	}
	ctrl.Disconnect()
	if ctrl.Snapshot().UploadCanSend || ctrl.Snapshot().Connection != ConnectionDisconnected {
		t.Fatalf("disconnect %+v", ctrl.Snapshot())
	}
	_ = view
	raw, err := os.ReadFile(filepath.Join(".", "upload.go"))
	if err != nil {
		t.Fatal(err)
	}
	text := string(raw)
	for _, name := range []string{"StartPrint", "ExecuteTranslatedPrintStart", "PausePrint", "DeleteFile"} {
		if strings.Contains(text, name) {
			t.Fatalf("upload implementation references %s", name)
		}
	}
}

func nineNames() []string {
	names := make([]string, 9)
	for i := range names {
		names[i] = fmt.Sprintf("stored-%d.xcode", i)
	}
	return names
}

func TestFinalInventoryMustMatchAuthorization(t *testing.T) {
	state, info := readyUploadState()
	nine := nineNames()
	ten := append(append([]string{}, nine...), "extra.xcode")
	replaced := append([]string{}, nine...)
	replaced[0] = "replaced.xcode"
	script := &scriptedUpload{
		state: state,
		info:  info,
		listSeq: [][]string{
			nine, nine, nine, ten,
			nine, nine, nine, replaced,
		},
	}
	ctrl := uploadController(t, script)
	prepareTranslated(t, ctrl)
	script.payload = append([]byte(nil), ctrl.preparedBytes...)
	script.download = append([]byte(nil), script.payload...)
	if _, err := ctrl.RefreshUpload(); err != nil {
		t.Fatal(err)
	}
	if _, err := ctrl.AuthorizeUpload(false); err != nil {
		t.Fatal(err)
	}
	if _, err := ctrl.RunAuthorizedUpload(); err == nil || script.dials != 0 {
		t.Fatalf("final ten-file inventory dialed %d: %v", script.dials, err)
	}
	if _, err := ctrl.RefreshUpload(); err != nil {
		t.Fatal(err)
	}
	if _, err := ctrl.AuthorizeUpload(false); err != nil {
		t.Fatal(err)
	}
	if _, err := ctrl.RunAuthorizedUpload(); err == nil || script.dials != 0 {
		t.Fatalf("same-count replacement dialed %d: %v", script.dials, err)
	}
}

func TestRecoverySurvivesReconnectToSameEndpoint(t *testing.T) {
	state, info := readyUploadState()
	postState, postInfo := status5State()
	script := &scriptedUpload{state: state, info: info, postState: postState, postInfo: postInfo}
	ctrl := uploadController(t, script)
	prepareTranslated(t, ctrl)
	script.payload = append([]byte(nil), ctrl.preparedBytes...)
	script.download = append([]byte(nil), script.payload...)
	if _, err := ctrl.RefreshUpload(); err != nil {
		t.Fatal(err)
	}
	if _, err := ctrl.AuthorizeUpload(false); err != nil {
		t.Fatal(err)
	}
	view, err := ctrl.RunAuthorizedUpload()
	if err != nil || view.UploadState != UploadRecovery {
		t.Fatalf("status 5 %+v %v", view, err)
	}
	ctrl.Disconnect()
	if ctrl.recovery == nil || ctrl.Snapshot().UploadState != UploadRecovery {
		t.Fatal("disconnect discarded pending recovery")
	}
	ctrl.view.Connection = ConnectionConnected
	ctrl.view.Address = "other.printer"
	ctrl.noteRecoveryReconnectLocked()
	if _, err := ctrl.CheckUploadRecovery(); err == nil {
		t.Fatal("different endpoint completed recovery")
	}
	if ctrl.recovery == nil {
		t.Fatal("rejected endpoint discarded the recovery record")
	}
	ctrl.view.Address = "printer.local"
	ctrl.noteRecoveryReconnectLocked()
	if !ctrl.Snapshot().UploadCanRecover {
		t.Fatal("same endpoint did not offer recovery")
	}
	script.postState = nil
	script.names = []string{ctrl.preparedName}
	script.state = state
	view, err = ctrl.CheckUploadRecovery()
	if err != nil || view.UploadReady != "Ready" || view.UploadState != UploadVerified || ctrl.recovery != nil {
		t.Fatalf("recovery %+v %v record=%v", view, err, ctrl.recovery)
	}
}

func TestHistoricalUploadDoesNotBlockTheNextModel(t *testing.T) {
	state, info := readyUploadState()
	script := &scriptedUpload{state: state, info: info}
	ctrl := uploadController(t, script)
	prepareTranslated(t, ctrl)
	script.payload = append([]byte(nil), ctrl.preparedBytes...)
	script.download = append([]byte(nil), script.payload...)
	if _, err := ctrl.RefreshUpload(); err != nil {
		t.Fatal(err)
	}
	if _, err := ctrl.AuthorizeUpload(false); err != nil {
		t.Fatal(err)
	}
	if _, err := ctrl.RunAuthorizedUpload(); err != nil {
		t.Fatal(err)
	}
	if _, err := ctrl.SelectModel(translatedGcode(t)); err != nil {
		t.Fatal(err)
	}
	view := ctrl.Snapshot()
	if !view.UploadHistorical || view.UploadCanSend || !strings.Contains(view.UploadHistory, "does not apply") {
		t.Fatalf("history %+v", view)
	}
	if _, err := ctrl.ConvertAndValidate(); err != nil {
		t.Fatal(err)
	}
	script.payload = append([]byte(nil), ctrl.preparedBytes...)
	script.download = append([]byte(nil), script.payload...)
	view, err := ctrl.RefreshUpload()
	if err != nil || !view.UploadCanAuthorize {
		t.Fatalf("new model preflight %+v %v", view, err)
	}
	view, err = ctrl.AuthorizeUpload(false)
	if err != nil || !view.UploadCanSend || view.UploadHistorical {
		t.Fatalf("new model authorization %+v %v", view, err)
	}
}

func TestUploadOperationLifecycle(t *testing.T) {
	state, info := readyUploadState()
	script := &scriptedUpload{state: state, info: info}
	ctrl := uploadController(t, script)
	prepareTranslated(t, ctrl)
	script.payload = append([]byte(nil), ctrl.preparedBytes...)
	started := make(chan struct{})
	release := make(chan struct{})
	hold := func(context.Context) ([]byte, []byte, error) {
		close(started)
		<-release
		return state, info, nil
	}
	ctrl.uploadFactory = func(string) app.TranslatedUploadDeps {
		deps := script.deps()
		deps.Status = hold
		return deps
	}
	done := make(chan error, 1)
	go func() {
		_, err := ctrl.RefreshUpload()
		done <- err
	}()
	<-started
	if _, err := ctrl.RefreshUpload(); err == nil {
		t.Fatal("overlapping preflight accepted")
	}
	if _, err := ctrl.SelectModel(translatedGcode(t)); err == nil {
		t.Fatal("model selection accepted during preflight")
	}
	cleared := ctrl.ClearModel()
	if cleared.ModelState != ModelPassed {
		t.Fatal("clear discarded the model during preflight")
	}
	close(release)
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("preflight did not finish")
	}
	if ctrl.Snapshot().UploadBusy {
		t.Fatal("busy flag remained set")
	}
}

func TestShutdownWaitsForActiveUploadOperations(t *testing.T) {
	for _, kind := range []string{"preflight", "authorize", "recovery"} {
		t.Run(kind, func(t *testing.T) {
			state, info := readyUploadState()
			script := &scriptedUpload{state: state, info: info}
			ctrl := uploadController(t, script)
			prepareTranslated(t, ctrl)
			started := make(chan struct{})
			var once sync.Once
			var statusCalls int
			ctrl.uploadFactory = func(string) app.TranslatedUploadDeps {
				deps := script.deps()
				deps.Status = func(ctx context.Context) ([]byte, []byte, error) {
					statusCalls++
					if kind == "authorize" && statusCalls == 1 {
						return state, info, nil
					}
					once.Do(func() { close(started) })
					<-ctx.Done()
					return nil, nil, ctx.Err()
				}
				return deps
			}
			if kind == "authorize" {
				if _, err := ctrl.RefreshUpload(); err != nil {
					t.Fatal(err)
				}
			}
			if kind == "recovery" {
				ctrl.recovery = &recoveryRecord{
					host: "printer.local", name: ctrl.preparedName, size: ctrl.preparedSize,
					sha256: ctrl.preparedSHA256, prepareGen: ctrl.prepareGen,
				}
				ctrl.view.UploadCanRecover = true
			}
			result := make(chan View, 1)
			go func() {
				var view View
				var err error
				switch kind {
				case "authorize":
					view, err = ctrl.AuthorizeUpload(false)
				case "recovery":
					view, err = ctrl.CheckUploadRecovery()
				default:
					view, err = ctrl.RefreshUpload()
				}
				if err == nil {
					t.Errorf("%s completed without cancellation", kind)
				}
				result <- view
			}()
			<-started
			busy := ctrl.Snapshot()
			if !busy.UploadBusy {
				t.Fatal("operation was not busy")
			}
			finished := make(chan struct{})
			go func() {
				ctrl.Shutdown()
				close(finished)
			}()
			select {
			case <-finished:
			case <-time.After(3 * time.Second):
				t.Fatal("shutdown did not wait for the operation")
			}
			view := <-result
			if view.UploadBusy || view.Generation <= busy.Generation {
				t.Fatalf("completion snapshot busy=%v generation %d after %d", view.UploadBusy, view.Generation, busy.Generation)
			}
		})
	}
}
