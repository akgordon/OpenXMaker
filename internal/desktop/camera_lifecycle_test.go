package desktop

import (
	"fmt"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"openxmaker/internal/printer"
)

func gatedCamera(t *testing.T, ctrl *Controller) (*cameraMock, func()) {
	t.Helper()
	cam := newCameraMock(t, testJPEG(t, 24, 18))
	cam.entered = make(chan struct{}, 8)
	cam.release = make(chan struct{})
	attachCamera(ctrl, cam)
	var once sync.Once
	release := func() { once.Do(func() { close(cam.release) }) }
	t.Cleanup(release)
	return cam, release
}

func waitEntered(t *testing.T, entered <-chan struct{}) {
	t.Helper()
	select {
	case <-entered:
	case <-time.After(2 * time.Second):
		t.Fatal("camera request did not start")
	}
}

func assertNoCameraWorker(t *testing.T, ctrl *Controller) {
	t.Helper()
	ctrl.mu.Lock()
	workers := ctrl.cameraWorkers
	enabled := ctrl.view.CameraEnabled
	cancel := ctrl.cameraCancel
	ctrl.mu.Unlock()
	if workers != 0 || enabled || cancel != nil {
		t.Fatalf("camera worker still active workers=%d enabled=%v cancel=%v", workers, enabled, cancel != nil)
	}
}

func waitDone(t *testing.T, done <-chan struct{}, label string) {
	t.Helper()
	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Fatalf("%s deadlocked", label)
	}
}

func TestConcurrentCameraEnableAndDisable(t *testing.T) {
	printer := newMockPrinter(t, readyBodies())
	ctrl := testController(t, printer)
	cam, release := gatedCamera(t, ctrl)
	if _, err := ctrl.Connect(printer.host); err != nil {
		t.Fatal(err)
	}
	ctrl.SetCameraEnabled(true)
	waitEntered(t, cam.entered)

	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		ctrl.SetCameraEnabled(false)
	}()
	go func() {
		defer wg.Done()
		ctrl.SetCameraEnabled(true)
	}()
	release()
	done := make(chan struct{})
	go func() {
		wg.Wait()
		close(done)
	}()
	waitDone(t, done, "concurrent enable and disable")
	if cam.maxFlight.Load() > 1 {
		t.Fatalf("overlapping camera requests %d", cam.maxFlight.Load())
	}
	ctrl.mu.Lock()
	workers := ctrl.cameraWorkers
	peak := ctrl.cameraPeak
	ctrl.mu.Unlock()
	if workers > 1 || peak > 1 {
		t.Fatalf("overlapping camera workers workers=%d peak=%d", workers, peak)
	}
	ctrl.SetCameraEnabled(false)
	assertNoCameraWorker(t, ctrl)
}

func TestCameraEnableDuringDisconnect(t *testing.T) {
	printer := newMockPrinter(t, readyBodies())
	ctrl := testController(t, printer)
	cam, release := gatedCamera(t, ctrl)
	if _, err := ctrl.Connect(printer.host); err != nil {
		t.Fatal(err)
	}
	ctrl.SetCameraEnabled(true)
	waitEntered(t, cam.entered)

	disconnected := make(chan View, 1)
	go func() { disconnected <- ctrl.Disconnect() }()
	enabled := make(chan View, 1)
	go func() { enabled <- ctrl.SetCameraEnabled(true) }()
	release()

	select {
	case view := <-disconnected:
		if view.CameraEnabled || view.Connection != ConnectionDisconnected {
			t.Fatalf("disconnect %+v", view)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("disconnect deadlocked")
	}
	select {
	case <-enabled:
	case <-time.After(3 * time.Second):
		t.Fatal("enable during disconnect deadlocked")
	}
	view := ctrl.Snapshot()
	if view.CameraEnabled || view.Connection != ConnectionDisconnected {
		t.Fatalf("disconnect left camera active %+v", view)
	}
	assertNoCameraWorker(t, ctrl)
}

func TestCameraEnableDuringEndpointReplacement(t *testing.T) {
	first := newMockPrinter(t, readyBodies())
	second := newMockPrinter(t, readyBodies())
	ctrl := NewController(filepath.Join(t.TempDir(), "settings.json"), func(host string, port int, timeout time.Duration) (*printer.Client, error) {
		switch host {
		case first.host:
			return printer.New(first.host, first.port, time.Second)
		case second.host:
			return printer.New(second.host, second.port, time.Second)
		default:
			return nil, fmt.Errorf("unknown camera test host %s", host)
		}
	})
	ctrl.timeout = time.Second
	ctrl.interval = time.Hour
	t.Cleanup(ctrl.Shutdown)
	cam, release := gatedCamera(t, ctrl)
	if _, err := ctrl.Connect(first.host); err != nil {
		t.Fatal(err)
	}
	firstAct := ctrl.SetCameraEnabled(true).CameraActivation
	waitEntered(t, cam.entered)

	replaced := make(chan error, 1)
	go func() {
		_, err := ctrl.Connect(second.host)
		replaced <- err
	}()
	enabled := make(chan View, 1)
	go func() { enabled <- ctrl.SetCameraEnabled(true) }()
	release()

	select {
	case err := <-replaced:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("endpoint replacement deadlocked")
	}
	select {
	case <-enabled:
	case <-time.After(3 * time.Second):
		t.Fatal("enable during endpoint replacement deadlocked")
	}
	view := ctrl.Snapshot()
	if view.CameraEnabled {
		if view.CameraActivation == firstAct {
			t.Fatal("replacement left previous activation")
		}
		waitFor(t, 2*time.Second, func() bool {
			frame := ctrl.GetCameraFrame()
			return frame.Activation == view.CameraActivation && frame.Session == view.Session
		})
		frame := ctrl.GetCameraFrame()
		if frame.Activation == firstAct {
			t.Fatal("stale activation frame published after replacement")
		}
	} else {
		assertNoCameraWorker(t, ctrl)
	}
	ctrl.mu.Lock()
	workers := ctrl.cameraWorkers
	peak := ctrl.cameraPeak
	ctrl.mu.Unlock()
	if workers > 1 || peak > 1 {
		t.Fatalf("overlapping camera workers workers=%d peak=%d", workers, peak)
	}
}

func TestCameraEnableDuringShutdown(t *testing.T) {
	printer := newMockPrinter(t, readyBodies())
	ctrl := testController(t, printer)
	cam, release := gatedCamera(t, ctrl)
	if _, err := ctrl.Connect(printer.host); err != nil {
		t.Fatal(err)
	}
	session := ctrl.Snapshot().Session
	activation := ctrl.SetCameraEnabled(true).CameraActivation
	waitEntered(t, cam.entered)

	shutdownDone := make(chan struct{})
	go func() {
		ctrl.Shutdown()
		close(shutdownDone)
	}()
	enableDone := make(chan View, 1)
	go func() { enableDone <- ctrl.SetCameraEnabled(true) }()
	release()

	waitDone(t, shutdownDone, "shutdown")
	select {
	case <-enableDone:
	case <-time.After(3 * time.Second):
		t.Fatal("enable during shutdown deadlocked")
	}
	assertNoCameraWorker(t, ctrl)
	frame := ctrl.GetCameraFrame()
	if frame.Activation == activation && len(frame.Data) != 0 {
		t.Fatal("shutdown published a stale activation frame")
	}
	if session == 0 {
		t.Fatal("missing session")
	}
}

func TestRapidCameraReenableChangesActivation(t *testing.T) {
	printer := newMockPrinter(t, readyBodies())
	ctrl := testController(t, printer)
	cam := newCameraMock(t, testJPEG(t, 20, 16))
	attachCamera(ctrl, cam)
	if _, err := ctrl.Connect(printer.host); err != nil {
		t.Fatal(err)
	}
	session := ctrl.Snapshot().Session
	first := ctrl.SetCameraEnabled(true)
	waitFor(t, 2*time.Second, func() bool { return ctrl.GetCameraFrame().Generation > 0 })
	old := ctrl.GetCameraFrame()
	ctrl.SetCameraEnabled(false)
	second := ctrl.SetCameraEnabled(true)
	if second.Session != session || first.Session != session {
		t.Fatal("printer session changed")
	}
	if second.CameraActivation == first.CameraActivation || second.CameraActivation == old.Activation {
		t.Fatalf("activation reused first=%d second=%d frame=%d", first.CameraActivation, second.CameraActivation, old.Activation)
	}
	waitFor(t, 2*time.Second, func() bool {
		frame := ctrl.GetCameraFrame()
		return frame.Activation == second.CameraActivation && frame.Generation > 0
	})
	if ctrl.GetCameraFrame().Activation == old.Activation {
		t.Fatal("stale activation frame published")
	}
	ctrl.mu.Lock()
	workers := ctrl.cameraWorkers
	peak := ctrl.cameraPeak
	ctrl.mu.Unlock()
	if workers != 1 || peak != 1 {
		t.Fatalf("camera workers workers=%d peak=%d", workers, peak)
	}
}
