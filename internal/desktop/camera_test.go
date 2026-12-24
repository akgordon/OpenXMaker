package desktop

import (
	"bytes"
	"context"
	"image"
	"image/color"
	"image/jpeg"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func testJPEG(t *testing.T, width, height int) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, width, height))
	for y := 0; y < height; y++ {
		for x := 0; x < width; x++ {
			img.Set(x, y, color.RGBA{R: uint8(x), G: uint8(y), B: 80, A: 255})
		}
	}
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: 70}); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

type cameraMock struct {
	server    *httptest.Server
	body      []byte
	status    int
	delay     time.Duration
	redirect  string
	truncate  bool
	calls     atomic.Int32
	inflight  atomic.Int32
	maxFlight atomic.Int32
	mu        sync.Mutex
	paths     []string
	entered   chan struct{}
	release   chan struct{}
}

func newCameraMock(t *testing.T, body []byte) *cameraMock {
	t.Helper()
	mock := &cameraMock{body: body, status: http.StatusOK}
	mock.server = httptest.NewServer(http.HandlerFunc(mock.serve))
	t.Cleanup(mock.server.Close)
	return mock
}

func (m *cameraMock) serve(w http.ResponseWriter, r *http.Request) {
	n := m.inflight.Add(1)
	for {
		cur := m.maxFlight.Load()
		if n <= cur || m.maxFlight.CompareAndSwap(cur, n) {
			break
		}
	}
	defer m.inflight.Add(-1)
	m.calls.Add(1)
	m.mu.Lock()
	m.paths = append(m.paths, r.URL.RequestURI())
	delay := m.delay
	status := m.status
	body := append([]byte{}, m.body...)
	redirect := m.redirect
	truncate := m.truncate
	entered := m.entered
	release := m.release
	m.mu.Unlock()
	if entered != nil {
		select {
		case entered <- struct{}{}:
		default:
		}
	}
	if release != nil {
		<-release
	}
	if delay > 0 {
		time.Sleep(delay)
	}
	if redirect != "" {
		http.Redirect(w, r, redirect, http.StatusFound)
		return
	}
	if status == 0 {
		status = http.StatusOK
	}
	w.Header().Set("Content-Type", "image/jpeg")
	w.WriteHeader(status)
	if truncate && len(body) > 8 {
		body = body[:len(body)/2]
	}
	_, _ = w.Write(body)
}

func attachCamera(ctrl *Controller, mock *cameraMock) {
	ctrl.cameraURL = mock.server.URL + "/?action=snapshot"
	ctrl.cameraTimeout = time.Second
	ctrl.cameraClient = newCameraClient(time.Second)
}

func waitFor(t *testing.T, timeout time.Duration, ok func() bool) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if ok() {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal("condition not reached")
}

func TestCameraSnapshotSuccessAndDisabledByDefault(t *testing.T) {
	printer := newMockPrinter(t, readyBodies())
	ctrl := testController(t, printer)
	cam := newCameraMock(t, testJPEG(t, 64, 48))
	attachCamera(ctrl, cam)
	if _, err := ctrl.Connect(printer.host); err != nil {
		t.Fatal(err)
	}
	view := ctrl.Snapshot()
	if view.CameraEnabled || view.CameraState != "disabled" || cam.calls.Load() != 0 {
		t.Fatalf("camera started automatically %+v calls %d", view, cam.calls.Load())
	}
	view = ctrl.SetCameraEnabled(true)
	if !view.CameraEnabled {
		t.Fatalf("enable %+v", view)
	}
	waitFor(t, 2*time.Second, func() bool {
		frame := ctrl.GetCameraFrame()
		return frame.Live && frame.Width == 64 && frame.Height == 48 && len(frame.Data) > 0
	})
	view = ctrl.Snapshot()
	if view.CameraState != "live" || view.Ready != ReadyReady {
		t.Fatalf("live %+v", view)
	}
	cam.mu.Lock()
	path := ""
	if len(cam.paths) > 0 {
		path = cam.paths[0]
	}
	cam.mu.Unlock()
	if path != "/?action=snapshot" {
		t.Fatalf("path %q", path)
	}
	ctrl.SetCameraEnabled(false)
	if ctrl.Snapshot().CameraEnabled || len(ctrl.GetCameraFrame().Data) != 0 {
		t.Fatal("disable retained the frame")
	}
}

func TestCameraRejectsInvalidOversizedAndBadDimensions(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	client := newCameraClient(time.Second)

	bad := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("not-a-jpeg"))
	}))
	defer bad.Close()
	if _, err := fetchCameraSnapshot(ctx, client, bad.URL); err == nil {
		t.Fatal("invalid JPEG accepted")
	}

	huge := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write(bytes.Repeat([]byte{0xff}, cameraMaxBytes+8))
	}))
	defer huge.Close()
	if _, err := fetchCameraSnapshot(ctx, client, huge.URL); err == nil {
		t.Fatal("oversized response accepted")
	}

	wide := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write(testJPEG(t, cameraMaxDimension+1, 16))
	}))
	defer wide.Close()
	if _, err := fetchCameraSnapshot(ctx, client, wide.URL); err == nil {
		t.Fatal("excessive dimensions accepted")
	}
}

func TestCameraHTTPErrorsRedirectTimeoutAndTruncation(t *testing.T) {
	client := newCameraClient(200 * time.Millisecond)
	ctx := context.Background()

	errServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "no camera", http.StatusBadGateway)
	}))
	defer errServer.Close()
	if _, err := fetchCameraSnapshot(ctx, client, errServer.URL); err == nil {
		t.Fatal("HTTP error accepted")
	}

	redirect := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "http://example.invalid/camera", http.StatusFound)
	}))
	defer redirect.Close()
	if _, err := fetchCameraSnapshot(ctx, client, redirect.URL); err == nil {
		t.Fatal("redirect accepted")
	}

	slow := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(400 * time.Millisecond)
		_, _ = w.Write(testJPEG(t, 16, 16))
	}))
	defer slow.Close()
	if _, err := fetchCameraSnapshot(ctx, client, slow.URL); err == nil {
		t.Fatal("timeout accepted")
	}

	trunc := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body := testJPEG(t, 24, 24)
		w.Header().Set("Content-Length", "9999")
		_, _ = w.Write(body[:len(body)/3])
	}))
	defer trunc.Close()
	if _, err := fetchCameraSnapshot(ctx, newCameraClient(time.Second), trunc.URL); err == nil {
		t.Fatal("truncated response accepted")
	}
}

func TestCameraSlowResponseDoesNotOverlap(t *testing.T) {
	printer := newMockPrinter(t, readyBodies())
	ctrl := testController(t, printer)
	cam := newCameraMock(t, testJPEG(t, 32, 24))
	cam.delay = 350 * time.Millisecond
	attachCamera(ctrl, cam)
	if _, err := ctrl.Connect(printer.host); err != nil {
		t.Fatal(err)
	}
	ctrl.SetCameraFPS(5)
	ctrl.SetCameraEnabled(true)
	waitFor(t, 2*time.Second, func() bool { return cam.calls.Load() >= 2 })
	if cam.maxFlight.Load() != 1 {
		t.Fatalf("overlapping camera requests %d", cam.maxFlight.Load())
	}
	ctrl.SetCameraEnabled(false)
}

func TestCameraRefreshRateChangeKeepsOneWorker(t *testing.T) {
	printer := newMockPrinter(t, readyBodies())
	ctrl := testController(t, printer)
	cam := newCameraMock(t, testJPEG(t, 20, 16))
	attachCamera(ctrl, cam)
	if _, err := ctrl.Connect(printer.host); err != nil {
		t.Fatal(err)
	}
	ctrl.SetCameraEnabled(true)
	waitFor(t, 2*time.Second, func() bool { return ctrl.GetCameraFrame().Live })
	ctrl.SetCameraFPS(5)
	ctrl.SetCameraFPS(1)
	time.Sleep(300 * time.Millisecond)
	if cam.maxFlight.Load() != 1 {
		t.Fatalf("rate change overlapped requests %d", cam.maxFlight.Load())
	}
	if ctrl.Snapshot().CameraFPS != 1 {
		t.Fatalf("fps %d", ctrl.Snapshot().CameraFPS)
	}
}

func TestCameraDisconnectReconnectAndEndpointChange(t *testing.T) {
	printer := newMockPrinter(t, readyBodies())
	ctrl := testController(t, printer)
	cam := newCameraMock(t, testJPEG(t, 28, 20))
	cam.delay = 250 * time.Millisecond
	attachCamera(ctrl, cam)
	if _, err := ctrl.Connect(printer.host); err != nil {
		t.Fatal(err)
	}
	ctrl.SetCameraEnabled(true)
	waitFor(t, 2*time.Second, func() bool { return cam.calls.Load() >= 1 })
	view := ctrl.Disconnect()
	if view.CameraEnabled || view.CameraState != "disconnected" || len(ctrl.GetCameraFrame().Data) != 0 {
		t.Fatalf("disconnect %+v", view)
	}
	before := cam.calls.Load()
	if _, err := ctrl.Connect(printer.host); err != nil {
		t.Fatal(err)
	}
	time.Sleep(200 * time.Millisecond)
	if ctrl.Snapshot().CameraEnabled || cam.calls.Load() != before {
		t.Fatal("reconnect automatically enabled the camera")
	}
	ctrl.SetCameraEnabled(true)
	waitFor(t, 2*time.Second, func() bool { return ctrl.GetCameraFrame().Live })
	first := ctrl.GetCameraFrame()
	ctrl.Disconnect()
	other := newMockPrinter(t, readyBodies())
	if _, err := ctrl.Connect(other.host); err != nil {
		t.Fatal(err)
	}
	if ctrl.Snapshot().CameraEnabled || len(ctrl.GetCameraFrame().Data) != 0 {
		t.Fatal("endpoint change retained the camera session")
	}
	if first.Session == ctrl.Snapshot().Session {
		t.Fatal("session did not change")
	}
}

func TestCameraStaleResponseRejectedAfterSessionChange(t *testing.T) {
	printer := newMockPrinter(t, readyBodies())
	ctrl := testController(t, printer)
	cam := newCameraMock(t, testJPEG(t, 18, 12))
	cam.delay = 300 * time.Millisecond
	attachCamera(ctrl, cam)
	if _, err := ctrl.Connect(printer.host); err != nil {
		t.Fatal(err)
	}
	ctrl.SetCameraEnabled(true)
	waitFor(t, time.Second, func() bool { return cam.inflight.Load() == 1 })
	ctrl.Disconnect()
	if _, err := ctrl.Connect(printer.host); err != nil {
		t.Fatal(err)
	}
	time.Sleep(400 * time.Millisecond)
	if len(ctrl.GetCameraFrame().Data) != 0 || ctrl.Snapshot().CameraEnabled {
		t.Fatal("stale camera response appeared in a newer session")
	}
}

func TestCameraShutdownAndFailureIsolation(t *testing.T) {
	printer := newMockPrinter(t, readyBodies())
	ctrl := testController(t, printer)
	cam := newCameraMock(t, testJPEG(t, 22, 18))
	cam.status = http.StatusBadGateway
	attachCamera(ctrl, cam)
	view, err := ctrl.Connect(printer.host)
	if err != nil {
		t.Fatal(err)
	}
	ready := view.Ready
	ctrl.SetCameraEnabled(true)
	waitFor(t, 2*time.Second, func() bool { return ctrl.Snapshot().CameraState == "unavailable" })
	view = ctrl.Snapshot()
	if view.Ready != ready || view.Connection != ConnectionConnected {
		t.Fatalf("camera failure changed printer monitoring %+v", view)
	}
	if view.PrintCanStart || view.UploadCanSend {
		t.Fatalf("camera failure changed authorization %+v", view)
	}
	done := make(chan struct{})
	go func() {
		ctrl.Shutdown()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Fatal("shutdown did not wait for camera retrieval")
	}
}

func TestCameraBackoffDoesNotRetryAtFrameRate(t *testing.T) {
	printer := newMockPrinter(t, readyBodies())
	ctrl := testController(t, printer)
	cam := newCameraMock(t, testJPEG(t, 16, 16))
	cam.status = http.StatusServiceUnavailable
	attachCamera(ctrl, cam)
	if _, err := ctrl.Connect(printer.host); err != nil {
		t.Fatal(err)
	}
	ctrl.SetCameraFPS(5)
	ctrl.SetCameraEnabled(true)
	time.Sleep(1200 * time.Millisecond)
	if cam.calls.Load() > 3 {
		t.Fatalf("camera retried too quickly: %d", cam.calls.Load())
	}
}

func TestCameraRetainsOnlyLatestFrame(t *testing.T) {
	printer := newMockPrinter(t, readyBodies())
	ctrl := testController(t, printer)
	cam := newCameraMock(t, testJPEG(t, 30, 20))
	attachCamera(ctrl, cam)
	if _, err := ctrl.Connect(printer.host); err != nil {
		t.Fatal(err)
	}
	ctrl.SetCameraFPS(5)
	ctrl.SetCameraEnabled(true)
	waitFor(t, 2*time.Second, func() bool { return ctrl.GetCameraFrame().Generation >= 3 })
	ctrl.mu.Lock()
	held := len(ctrl.cameraFrame)
	ctrl.mu.Unlock()
	frame := ctrl.GetCameraFrame()
	if held == 0 || held != len(frame.Data) {
		t.Fatalf("retained frame size %d %d", held, len(frame.Data))
	}
}

func TestCameraMarksOldFrameStale(t *testing.T) {
	printer := newMockPrinter(t, readyBodies())
	ctrl := testController(t, printer)
	cam := newCameraMock(t, testJPEG(t, 26, 18))
	attachCamera(ctrl, cam)
	now := time.Now()
	ctrl.now = func() time.Time { return now }
	if _, err := ctrl.Connect(printer.host); err != nil {
		t.Fatal(err)
	}
	ctrl.SetCameraEnabled(true)
	waitFor(t, 2*time.Second, func() bool { return ctrl.GetCameraFrame().Live })
	ctrl.SetCameraEnabled(false)
	ctrl.mu.Lock()
	ctrl.view.CameraEnabled = true
	ctrl.view.CameraActivation = ctrl.cameraGen
	ctrl.cameraFrame = testJPEG(t, 26, 18)
	ctrl.cameraFrameSession = ctrl.session
	ctrl.cameraFrameAct = ctrl.cameraGen
	ctrl.cameraFrameAt = now
	ctrl.view.CameraState = "live"
	ctrl.mu.Unlock()
	now = now.Add(3 * time.Second)
	view := ctrl.Snapshot()
	frame := ctrl.GetCameraFrame()
	if view.CameraState != "stale" || frame.Live {
		t.Fatalf("old frame still labeled live %+v %+v", view.CameraState, frame)
	}
}

func TestCameraURLUsesConnectedAddressAndPort(t *testing.T) {
	got := cameraSnapshotURL("192.168.1.10", 10000)
	if got != "http://192.168.1.10:10000/?action=snapshot" {
		t.Fatalf("url %s", got)
	}
}

func TestFetchCameraSnapshotHonorsCancel(t *testing.T) {
	started := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		close(started)
		time.Sleep(time.Second)
		_, _ = w.Write(testJPEG(t, 8, 8))
	}))
	defer server.Close()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		_, err := fetchCameraSnapshot(ctx, newCameraClient(2*time.Second), server.URL)
		done <- err
	}()
	<-started
	cancel()
	select {
	case err := <-done:
		if err == nil {
			t.Fatal("canceled request succeeded")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("cancel did not stop retrieval")
	}
}
