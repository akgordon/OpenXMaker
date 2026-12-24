package desktop

import (
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"openxmaker/internal/printer"
)

func TestValidateAddress(t *testing.T) {
	if _, err := ValidateAddress(""); err == nil {
		t.Fatal("empty address accepted")
	}
	if _, err := ValidateAddress("http://192.168.1.10"); err == nil {
		t.Fatal("scheme accepted")
	}
	if _, err := ValidateAddress("192.168.1.10:8000"); err == nil {
		t.Fatal("port accepted")
	}
	got, err := ValidateAddress("192.168.1.10")
	if err != nil || got != "192.168.1.10" {
		t.Fatalf("ipv4 %q %v", got, err)
	}
}

func TestConnectSuccessReady(t *testing.T) {
	mock := newMockPrinter(t, readyBodies())
	ctrl := testController(t, mock)
	view, err := ctrl.Connect(mock.host)
	if err != nil {
		t.Fatal(err)
	}
	if view.Connection != ConnectionConnected || view.Ready != ReadyReady {
		t.Fatalf("%+v", view)
	}
	if view.Identity != "X-MAKER JOY AI+" || view.NozzleCurrent != "22.1 °C" {
		t.Fatalf("identity/temp %+v", view)
	}
	ctrl.Disconnect()
	mock.assertReadOnly(t)
}

func TestConnectFailure(t *testing.T) {
	ctrl := NewController(filepath.Join(t.TempDir(), "settings.json"), func(string, int, time.Duration) (*printer.Client, error) {
		return printer.New("127.0.0.1", 1, 50*time.Millisecond)
	})
	ctrl.timeout = 50 * time.Millisecond
	view, err := ctrl.Connect("127.0.0.1")
	if err == nil {
		t.Fatal("unreachable printer accepted")
	}
	if view.Connection != ConnectionError || view.Ready == ReadyReady {
		t.Fatalf("%+v", view)
	}
	if view.Identity != unavailable || view.NozzleCurrent != unavailable {
		t.Fatalf("failed connect retained readings %+v", view)
	}
}

func TestFailedReconnectClearsPreviousReadings(t *testing.T) {
	mock := newMockPrinter(t, readyBodies())
	ctrl := NewController(filepath.Join(t.TempDir(), "settings.json"), func(host string, port int, timeout time.Duration) (*printer.Client, error) {
		if host == "unavailable" {
			return printer.New("127.0.0.1", 1, 50*time.Millisecond)
		}
		return printer.New(mock.host, mock.port, timeout)
	})
	ctrl.timeout = 200 * time.Millisecond
	ctrl.interval = time.Hour
	t.Cleanup(ctrl.Shutdown)

	view, err := ctrl.Connect(mock.host)
	if err != nil {
		t.Fatal(err)
	}
	if view.Identity != "X-MAKER JOY AI+" || view.NozzleCurrent != "22.1 °C" {
		t.Fatalf("first connect %+v", view)
	}
	savedLog := append([]string{}, view.Log...)
	view, err = ctrl.Connect("unavailable")
	if err == nil {
		t.Fatal("unavailable printer accepted")
	}
	if view.Identity != unavailable || view.NozzleCurrent != unavailable || view.Ready == ReadyReady {
		t.Fatalf("previous readings retained %+v", view)
	}
	if view.SavedAddress != mock.host {
		t.Fatalf("saved address %q", view.SavedAddress)
	}
	if len(view.Log) < len(savedLog) {
		t.Fatalf("activity log was cleared %+v", view.Log)
	}
}

func TestDisconnectDuringConnectIsResponsive(t *testing.T) {
	mock := newMockPrinter(t, readyBodies())
	started := make(chan struct{})
	mock.wrap = func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			select {
			case <-started:
			default:
				close(started)
			}
			time.Sleep(400 * time.Millisecond)
			next.ServeHTTP(w, r)
		})
	}
	mock.restart(t)
	ctrl := testController(t, mock)
	done := make(chan struct{})
	go func() {
		_, _ = ctrl.Connect(mock.host)
		close(done)
	}()
	<-started
	start := time.Now()
	view := ctrl.Disconnect()
	if time.Since(start) > 2*time.Second {
		t.Fatal("disconnect blocked too long")
	}
	if view.Connection != ConnectionDisconnected {
		t.Fatalf("%+v", view)
	}
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("connect did not finish after disconnect")
	}
	if ctrl.Snapshot().Connection != ConnectionDisconnected {
		t.Fatalf("stale connect overwrote disconnect %+v", ctrl.Snapshot())
	}
}

func TestConcurrentConnectAndDisconnect(t *testing.T) {
	mock := newMockPrinter(t, readyBodies())
	ctrl := testController(t, mock)
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(2)
		go func() {
			defer wg.Done()
			_, _ = ctrl.Connect(mock.host)
		}()
		go func() {
			defer wg.Done()
			ctrl.Disconnect()
		}()
	}
	wg.Wait()
	ctrl.Disconnect()
	if ctrl.Snapshot().Connection != ConnectionDisconnected {
		t.Fatalf("%+v", ctrl.Snapshot())
	}
}

func TestSnapshotGenerationIncreases(t *testing.T) {
	mock := newMockPrinter(t, readyBodies())
	ctrl := testController(t, mock)
	first := ctrl.Snapshot().Generation
	if _, err := ctrl.Connect(mock.host); err != nil {
		t.Fatal(err)
	}
	second := ctrl.Snapshot().Generation
	ctrl.Disconnect()
	third := ctrl.Snapshot().Generation
	if !(first < second && second < third) {
		t.Fatalf("generation %d %d %d", first, second, third)
	}
}

func TestConnectNotReadyAndStatus5(t *testing.T) {
	busy := readyBodies()
	busy.info = `{"func":"getPrintInfo","result":{"Model":"X-MAKER JOY AI+","Status":2,"Print_Status":2,"RecoveryPrint":false,"Message":"Printing.","LastName":"cube.xcode"}}`
	busy.state = `{"func":"getState","result":2}`
	mock := newMockPrinter(t, busy)
	ctrl := testController(t, mock)
	view, err := ctrl.Connect(mock.host)
	if err != nil {
		t.Fatal(err)
	}
	if view.Connection != ConnectionConnected || view.Ready != ReadyNotReady {
		t.Fatalf("busy %+v", view)
	}
	ctrl.Disconnect()

	status5 := readyBodies()
	status5.state = `{"func":"getState","result":5}`
	status5.info = `{"func":"getPrintInfo","result":{"Model":"X-MAKER JOY AI+","Status":5,"Print_Status":5,"RecoveryPrint":false,"Message":"File is uploading."}}`
	mock5 := newMockPrinter(t, status5)
	ctrl5 := testController(t, mock5)
	view, err = ctrl5.Connect(mock5.host)
	if err != nil {
		t.Fatal(err)
	}
	if view.Ready != ReadyRecovery || !strings.Contains(view.Recovery, "Status 5") {
		t.Fatalf("status5 %+v", view)
	}
	ctrl5.Disconnect()
}

func TestMalformedStatusIsNotReady(t *testing.T) {
	bodies := readyBodies()
	bodies.info = `{"func":"getPrintInfo","result":{"Status":1}}`
	mock := newMockPrinter(t, bodies)
	ctrl := testController(t, mock)
	view, err := ctrl.Connect(mock.host)
	if err != nil {
		t.Fatal(err)
	}
	if view.Ready == ReadyReady {
		t.Fatalf("malformed classified ready %+v", view)
	}
	ctrl.Disconnect()

	bodies.info = `{`
	mockBad := newMockPrinter(t, bodies)
	ctrlBad := testController(t, mockBad)
	view, err = ctrlBad.Connect(mockBad.host)
	if err == nil || view.Ready == ReadyReady {
		t.Fatalf("invalid JSON %+v %v", view, err)
	}
}

func TestPollingCancellationAndNoOverlap(t *testing.T) {
	mock := newMockPrinter(t, readyBodies())
	var inFlight atomic.Int32
	var maxFlight atomic.Int32
	mock.wrap = func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			n := inFlight.Add(1)
			for {
				old := maxFlight.Load()
				if n <= old || maxFlight.CompareAndSwap(old, n) {
					break
				}
			}
			time.Sleep(40 * time.Millisecond)
			next.ServeHTTP(w, r)
			inFlight.Add(-1)
		})
	}
	mock.restart(t)
	ctrl := testController(t, mock)
	ctrl.interval = 20 * time.Millisecond
	if _, err := ctrl.Connect(mock.host); err != nil {
		t.Fatal(err)
	}
	time.Sleep(180 * time.Millisecond)
	ctrl.Disconnect()
	if maxFlight.Load() > 1 {
		t.Fatalf("overlapping request depth %d", maxFlight.Load())
	}
	deadline := time.Now().Add(time.Second)
	for inFlight.Load() != 0 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	after := mock.calls.Load()
	time.Sleep(80 * time.Millisecond)
	if mock.calls.Load() != after {
		t.Fatalf("polling continued after disconnect: before %d after %d", after, mock.calls.Load())
	}
}

func TestReconnectRejectsStaleResponse(t *testing.T) {
	slow := newMockPrinter(t, readyBodies())
	started := make(chan struct{})
	release := make(chan struct{})
	slow.wrap = func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			select {
			case <-started:
			default:
				close(started)
			}
			<-release
			next.ServeHTTP(w, r)
		})
	}
	slow.restart(t)

	fastBodies := readyBodies()
	fastBodies.info = `{"func":"getPrintInfo","result":{"Model":"SECOND","Status":1,"Print_Status":1,"RecoveryPrint":false,"Message":"Printer is ready.","LastName":""}}`
	fast := newMockPrinter(t, fastBodies)

	ctrl := NewController(filepath.Join(t.TempDir(), "settings.json"), func(host string, port int, timeout time.Duration) (*printer.Client, error) {
		if host == "slow" {
			return printer.New(slow.host, slow.port, timeout)
		}
		return printer.New(fast.host, fast.port, timeout)
	})
	ctrl.timeout = 2 * time.Second
	ctrl.interval = time.Hour

	done := make(chan struct{})
	go func() {
		_, _ = ctrl.Connect("slow")
		close(done)
	}()
	<-started
	if _, err := ctrl.Connect("fast"); err != nil {
		t.Fatal(err)
	}
	close(release)
	<-done
	view := ctrl.Snapshot()
	if view.Identity != "SECOND" {
		t.Fatalf("stale identity %+v", view)
	}
	ctrl.Disconnect()
}

func TestShutdownDuringStatusRequest(t *testing.T) {
	mock := newMockPrinter(t, readyBodies())
	started := make(chan struct{})
	mock.wrap = func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			select {
			case <-started:
			default:
				close(started)
			}
			time.Sleep(200 * time.Millisecond)
			next.ServeHTTP(w, r)
		})
	}
	mock.restart(t)
	ctrl := testController(t, mock)
	done := make(chan struct{})
	go func() {
		_, _ = ctrl.Connect(mock.host)
		close(done)
	}()
	<-started
	ctrl.Shutdown()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("shutdown did not finish")
	}
}

func TestSettingsPersistenceAndMalformed(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "OpenXMaker", "settings.json")
	mock := newMockPrinter(t, readyBodies())
	ctrl := testControllerAt(t, mock, path)
	if _, err := ctrl.Connect(mock.host); err != nil {
		t.Fatal(err)
	}
	ctrl.Disconnect()
	loaded, err := LoadSettings(path)
	if err != nil || loaded.LastAddress != mock.host {
		t.Fatalf("saved %+v %v", loaded, err)
	}

	missing, err := LoadSettings(filepath.Join(dir, "missing.json"))
	if err != nil || missing.LastAddress != "" {
		t.Fatalf("missing %+v %v", missing, err)
	}
	bad := filepath.Join(dir, "bad.json")
	if err := os.WriteFile(bad, []byte("{"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadSettings(bad); err == nil {
		t.Fatal("malformed settings accepted")
	}
	ctrlBad := NewController(bad, printer.New)
	view := ctrlBad.Snapshot()
	if view.SavedAddress != "" || view.Connection != ConnectionDisconnected {
		t.Fatalf("startup used malformed settings %+v", view)
	}
	if len(view.Log) == 0 || !strings.Contains(strings.Join(view.Log, "\n"), "settings") {
		t.Fatalf("malformed settings not logged %+v", view.Log)
	}
}

func TestNoAutomaticConnectAndNoWrites(t *testing.T) {
	mock := newMockPrinter(t, readyBodies())
	path := filepath.Join(t.TempDir(), "settings.json")
	if err := SaveSettings(path, Settings{LastAddress: mock.host}); err != nil {
		t.Fatal(err)
	}
	ctrl := testControllerAt(t, mock, path)
	view := ctrl.Snapshot()
	if view.SavedAddress != mock.host || view.Connection != ConnectionDisconnected {
		t.Fatalf("%+v", view)
	}
	if mock.calls.Load() != 0 {
		t.Fatal("startup contacted the printer")
	}
	if _, err := ctrl.Connect(mock.host); err != nil {
		t.Fatal(err)
	}
	time.Sleep(30 * time.Millisecond)
	ctrl.Shutdown()
	mock.assertReadOnly(t)
}

type mockBodies struct {
	state    string
	info     string
	temp     string
	progress string
}

func readyBodies() mockBodies {
	return mockBodies{
		state:    `{"func":"getState","result":1}`,
		info:     `{"func":"getPrintInfo","result":{"Model":"X-MAKER JOY AI+","Status":1,"Print_Status":1,"RecoveryPrint":false,"Message":"Printer is ready.","LastName":""}}`,
		temp:     `{"func":"getPrintTemp","result":{"ExtCurrent":22.1,"ExtTarget":0}}`,
		progress: `{"func":"getPrintProgress","result":{"Status":1,"Progress":0,"TimeUsed":0,"TimeLeft":78272,"Z":0,"ExtTarget":0,"ExtCurrent":22.1}}`,
	}
}

type mockPrinter struct {
	host     string
	port     int
	server   *httptest.Server
	bodies   mockBodies
	wrap     func(http.Handler) http.Handler
	calls    atomic.Int32
	mu       sync.Mutex
	requests []string
}

func newMockPrinter(t *testing.T, bodies mockBodies) *mockPrinter {
	t.Helper()
	mock := &mockPrinter{bodies: bodies}
	mock.restart(t)
	return mock
}

func (m *mockPrinter) restart(t *testing.T) {
	t.Helper()
	if m.server != nil {
		m.server.Close()
	}
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		m.calls.Add(1)
		m.mu.Lock()
		m.requests = append(m.requests, r.Method+" "+r.URL.Path)
		m.mu.Unlock()
		var body string
		switch r.URL.Path {
		case "/api/getState":
			body = m.bodies.state
		case "/api/getPrintInfo":
			body = m.bodies.info
		case "/api/getPrintTemp":
			body = m.bodies.temp
		case "/api/getPrintProgress":
			body = m.bodies.progress
		default:
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(body))
	})
	var root http.Handler = handler
	if m.wrap != nil {
		root = m.wrap(handler)
	}
	m.server = httptest.NewServer(root)
	t.Cleanup(m.server.Close)
	host, portText, err := net.SplitHostPort(strings.TrimPrefix(m.server.URL, "http://"))
	if err != nil {
		t.Fatal(err)
	}
	m.host = host
	m.port = atoi(portText)
}

func (m *mockPrinter) assertReadOnly(t *testing.T) {
	t.Helper()
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, req := range m.requests {
		if !strings.HasPrefix(req, "GET /api/getState") &&
			!strings.HasPrefix(req, "GET /api/getPrintInfo") &&
			!strings.HasPrefix(req, "GET /api/getPrintTemp") &&
			!strings.HasPrefix(req, "GET /api/getPrintProgress") {
			t.Fatalf("unexpected printer request %s", req)
		}
	}
}

func testController(t *testing.T, mock *mockPrinter) *Controller {
	t.Helper()
	return testControllerAt(t, mock, filepath.Join(t.TempDir(), "settings.json"))
}

func testControllerAt(t *testing.T, mock *mockPrinter, path string) *Controller {
	t.Helper()
	ctrl := NewController(path, func(string, int, time.Duration) (*printer.Client, error) {
		return printer.New(mock.host, mock.port, time.Second)
	})
	ctrl.timeout = time.Second
	ctrl.interval = time.Hour
	t.Cleanup(ctrl.Shutdown)
	return ctrl
}

func atoi(text string) int {
	n := 0
	for _, c := range text {
		n = n*10 + int(c-'0')
	}
	return n
}

func TestDesktopPackageDoesNotReferenceWriteAPIs(t *testing.T) {
	entries, err := os.ReadDir(".")
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".go") || strings.HasSuffix(entry.Name(), "_test.go") {
			continue
		}
		raw, err := os.ReadFile(entry.Name())
		if err != nil {
			t.Fatal(err)
		}
		text := string(raw)
		for _, name := range []string{"ExecuteTranslatedUpload", "ExecuteTranslatedPrintStart", "StartPrint", "UploadFile", "PausePrint", "DeleteFile"} {
			if strings.Contains(text, name) {
				t.Fatalf("%s references %s", entry.Name(), name)
			}
		}
	}
}
