package desktop

import (
	"bytes"
	"context"
	"fmt"
	"image/jpeg"
	"io"
	"net"
	"net/http"
	"strconv"
	"time"
)

const (
	cameraPort         = 10000
	cameraMaxBytes     = 1 << 20
	cameraMaxDimension = 1920
	cameraDefaultFPS   = 2
	cameraTimeout      = 5 * time.Second
	cameraMinBackoff   = time.Second
	cameraMaxBackoff   = 8 * time.Second
)

// CameraFrame is the latest validated snapshot. It is not part of the status view.
// Activation identifies one camera enablement and is independent of the printer session
// and the resettable frame generation.
type CameraFrame struct {
	Session    uint64 `json:"session"`
	Activation uint64 `json:"activation"`
	Generation uint64 `json:"generation"`
	MIME       string `json:"mime"`
	Width      int    `json:"width"`
	Height     int    `json:"height"`
	CapturedAt string `json:"capturedAt"`
	Live       bool   `json:"live"`
	Data       []byte `json:"data"`
}

// CameraSnapshot is one bounded camera response.
type CameraSnapshot struct {
	Body   []byte
	Format string
	Width  int
	Height int
}

func newCameraClient(timeout time.Duration) *http.Client {
	if timeout <= 0 {
		timeout = cameraTimeout
	}
	return &http.Client{
		Timeout: timeout,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return fmt.Errorf("camera redirect rejected")
		},
	}
}

func cameraSnapshotURL(host string, port int) string {
	if port <= 0 {
		port = cameraPort
	}
	return "http://" + net.JoinHostPort(host, strconv.Itoa(port)) + "/?action=snapshot"
}

func fetchCameraSnapshot(ctx context.Context, client *http.Client, url string) (CameraSnapshot, error) {
	if client == nil {
		return CameraSnapshot{}, fmt.Errorf("camera client is unavailable")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return CameraSnapshot{}, err
	}
	resp, err := client.Do(req)
	if err != nil {
		return CameraSnapshot{}, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return CameraSnapshot{}, fmt.Errorf("camera response status %d", resp.StatusCode)
	}
	if resp.ContentLength > cameraMaxBytes {
		return CameraSnapshot{}, fmt.Errorf("camera response exceeds %d bytes", cameraMaxBytes)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, cameraMaxBytes+1))
	if err != nil {
		return CameraSnapshot{}, err
	}
	if int64(len(body)) > cameraMaxBytes {
		return CameraSnapshot{}, fmt.Errorf("camera response exceeds %d bytes", cameraMaxBytes)
	}
	if resp.ContentLength >= 0 && int64(len(body)) != resp.ContentLength {
		return CameraSnapshot{}, fmt.Errorf("camera response is truncated")
	}
	width, height, err := validateCameraJPEG(body)
	if err != nil {
		return CameraSnapshot{}, err
	}
	return CameraSnapshot{Body: body, Format: "jpeg", Width: width, Height: height}, nil
}

func validateCameraJPEG(body []byte) (int, int, error) {
	if imageFormat(body) != "jpeg" {
		return 0, 0, fmt.Errorf("camera response is not a JPEG image")
	}
	if len(body) < 4 || body[len(body)-2] != 0xff || body[len(body)-1] != 0xd9 {
		return 0, 0, fmt.Errorf("camera JPEG is truncated")
	}
	cfg, err := jpeg.DecodeConfig(bytes.NewReader(body))
	if err != nil {
		return 0, 0, fmt.Errorf("camera JPEG header is invalid")
	}
	if cfg.Width < 1 || cfg.Height < 1 {
		return 0, 0, fmt.Errorf("camera JPEG dimensions are invalid")
	}
	if cfg.Width > cameraMaxDimension || cfg.Height > cameraMaxDimension {
		return 0, 0, fmt.Errorf("camera JPEG dimensions %dx%d exceed %d", cfg.Width, cfg.Height, cameraMaxDimension)
	}
	img, err := jpeg.Decode(bytes.NewReader(body))
	if err != nil {
		return 0, 0, fmt.Errorf("camera JPEG content is invalid")
	}
	bounds := img.Bounds()
	if bounds.Dx() != cfg.Width || bounds.Dy() != cfg.Height {
		return 0, 0, fmt.Errorf("camera JPEG dimensions do not match the decoded image")
	}
	return cfg.Width, cfg.Height, nil
}

func imageFormat(body []byte) string {
	if len(body) >= 3 && body[0] == 0xff && body[1] == 0xd8 && body[2] == 0xff {
		return "jpeg"
	}
	return ""
}

func cameraInterval(fps int) time.Duration {
	switch fps {
	case 1:
		return time.Second
	case 5:
		return 200 * time.Millisecond
	default:
		return 500 * time.Millisecond
	}
}

func normalizeCameraFPS(fps int) int {
	switch fps {
	case 1, 2, 5:
		return fps
	default:
		return cameraDefaultFPS
	}
}

func cameraStaleAfter(fps int) time.Duration {
	wait := 3 * cameraInterval(fps)
	if wait < 2*time.Second {
		return 2 * time.Second
	}
	return wait
}

func cameraBackoff(failures int) time.Duration {
	if failures < 1 {
		return cameraMinBackoff
	}
	wait := cameraMinBackoff
	for i := 1; i < failures; i++ {
		wait *= 2
		if wait >= cameraMaxBackoff {
			return cameraMaxBackoff
		}
	}
	return wait
}

// SetCameraEnabled starts or stops snapshot retrieval for the current connection.
// It shares lifeMu with Connect, Disconnect, and Shutdown. It does not wait for a
// worker while holding the controller mutex.
func (c *Controller) SetCameraEnabled(enabled bool) View {
	c.lifeMu.Lock()
	defer c.lifeMu.Unlock()
	if !enabled {
		c.stopCamera("disabled", "Camera is disabled.")
		c.mu.Lock()
		if c.view.Connection != ConnectionConnected {
			c.setCameraDisconnectedLocked()
		}
		view := cloneView(c.view)
		c.mu.Unlock()
		return view
	}
	return c.startCamera()
}

// startCamera registers one camera worker. The caller holds lifeMu.
func (c *Controller) startCamera() View {
	c.mu.Lock()
	if c.closed || c.sessionCtx == nil {
		view := cloneView(c.view)
		c.mu.Unlock()
		return view
	}
	if c.view.Connection != ConnectionConnected || c.view.Address == "" {
		c.setCameraDisconnectedLocked()
		c.bumpLocked()
		view := cloneView(c.view)
		c.mu.Unlock()
		return view
	}
	if c.cameraCancel != nil {
		view := cloneView(c.view)
		c.mu.Unlock()
		return view
	}
	c.cameraGen++
	gen := c.cameraGen
	session := c.session
	address := c.view.Address
	parent := c.sessionCtx
	ctx, cancel := context.WithCancel(parent)
	c.cameraCancel = cancel
	c.clearCameraFrameLocked()
	c.view.CameraEnabled = true
	c.view.CameraFPS = c.cameraFPS
	c.view.CameraActivation = gen
	c.view.CameraState = "connecting"
	c.view.CameraMessage = "Connecting to the printer camera."
	c.view.CameraLastFrame = unavailable
	c.view.CameraFrameGeneration = 0
	c.view.CameraWidth = 0
	c.view.CameraHeight = 0
	c.bumpLocked()
	c.cameraWG.Add(1)
	view := cloneView(c.view)
	c.mu.Unlock()
	go c.cameraLoop(ctx, session, address, gen)
	return view
}

// SetCameraFPS changes the snapshot interval without starting another worker.
func (c *Controller) SetCameraFPS(fps int) View {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.cameraFPS = normalizeCameraFPS(fps)
	c.view.CameraFPS = c.cameraFPS
	c.bumpLocked()
	return cloneView(c.view)
}

// GetCameraFrame returns a copy of the latest valid frame for the current session.
func (c *Controller) GetCameraFrame() CameraFrame {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.refreshCameraStaleLocked()
	if !c.view.CameraEnabled || len(c.cameraFrame) == 0 || c.cameraFrameSession != c.session || c.cameraFrameAct != c.cameraGen || c.view.CameraActivation != c.cameraGen {
		return CameraFrame{Session: c.session, Activation: c.cameraGen}
	}
	return CameraFrame{
		Session:    c.session,
		Activation: c.cameraFrameAct,
		Generation: c.cameraFrameGen,
		MIME:       "image/jpeg",
		Width:      c.cameraWidth,
		Height:     c.cameraHeight,
		CapturedAt: formatUpdate(c.cameraFrameAt),
		Live:       c.view.CameraState == "live",
		Data:       append([]byte{}, c.cameraFrame...),
	}
}

func (c *Controller) cameraLoop(ctx context.Context, session uint64, address string, gen uint64) {
	defer c.cameraWG.Done()
	c.mu.Lock()
	c.cameraWorkers++
	if c.cameraWorkers > c.cameraPeak {
		c.cameraPeak = c.cameraWorkers
	}
	c.mu.Unlock()
	defer func() {
		c.mu.Lock()
		c.cameraWorkers--
		c.mu.Unlock()
	}()
	failures := 0
	for {
		if ctx.Err() != nil {
			return
		}
		started := c.now()
		snap, err := c.retrieveCameraSnapshot(ctx, address)
		c.mu.Lock()
		if c.closed || c.session != session || c.cameraGen != gen || c.view.Address != address || !c.view.CameraEnabled {
			c.mu.Unlock()
			return
		}
		if err != nil {
			if ctx.Err() != nil {
				c.mu.Unlock()
				return
			}
			failures++
			c.applyCameraFailureLocked(err)
			wait := cameraBackoff(failures)
			notify := c.cameraChanged
			c.mu.Unlock()
			if notify != nil {
				notify()
			}
			if !c.waitCamera(ctx, wait) {
				return
			}
			continue
		}
		failures = 0
		c.applyCameraFrameLocked(session, gen, snap)
		fps := c.cameraFPS
		notify := c.cameraChanged
		c.mu.Unlock()
		if notify != nil {
			notify()
		}

		elapsed := c.now().Sub(started)
		wait := cameraInterval(fps) - elapsed
		if wait < 0 {
			wait = 0
		}
		if wait == 0 {
			continue
		}
		if !c.waitCamera(ctx, wait) {
			return
		}
	}
}

func (c *Controller) retrieveCameraSnapshot(ctx context.Context, address string) (CameraSnapshot, error) {
	c.mu.Lock()
	client := c.cameraClient
	timeout := c.cameraTimeout
	url := c.cameraURL
	port := c.cameraPort
	c.cameraRequests++
	c.mu.Unlock()
	if client == nil {
		client = newCameraClient(timeout)
	}
	if url == "" {
		url = cameraSnapshotURL(address, port)
	}
	reqCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	return fetchCameraSnapshot(reqCtx, client, url)
}

func (c *Controller) applyCameraFrameLocked(session, activation uint64, snap CameraSnapshot) {
	if c.cameraGen != activation || c.session != session {
		return
	}
	c.cameraFrame = append([]byte{}, snap.Body...)
	c.cameraFrameGen++
	c.cameraFrameSession = session
	c.cameraFrameAct = activation
	c.cameraFrameAt = c.now()
	c.cameraWidth = snap.Width
	c.cameraHeight = snap.Height
	c.view.CameraEnabled = true
	c.view.CameraActivation = activation
	c.view.CameraState = "live"
	c.view.CameraMessage = "Camera live."
	c.view.CameraLastFrame = formatUpdate(c.cameraFrameAt)
	c.view.CameraFrameGeneration = c.cameraFrameGen
	c.view.CameraWidth = snap.Width
	c.view.CameraHeight = snap.Height
	c.bumpLocked()
}

func (c *Controller) applyCameraFailureLocked(err error) {
	c.refreshCameraStaleLocked()
	if len(c.cameraFrame) > 0 && c.cameraFrameSession == c.session {
		c.view.CameraState = "stale"
		c.view.CameraMessage = "Camera frame is stale. " + err.Error()
	} else {
		c.view.CameraState = "unavailable"
		c.view.CameraMessage = "Camera is unavailable. " + err.Error()
		c.view.CameraLastFrame = unavailable
		c.view.CameraFrameGeneration = 0
	}
	c.bumpLocked()
}

func (c *Controller) refreshCameraStaleLocked() {
	if !c.view.CameraEnabled || len(c.cameraFrame) == 0 || c.cameraFrameAt.IsZero() {
		return
	}
	if c.now().Sub(c.cameraFrameAt) > cameraStaleAfter(c.cameraFPS) && c.view.CameraState == "live" {
		c.view.CameraState = "stale"
		c.view.CameraMessage = "Camera frame is stale."
	}
}

func (c *Controller) waitCamera(ctx context.Context, wait time.Duration) bool {
	timer := time.NewTimer(wait)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-timer.C:
		return true
	}
}

// stopCamera cancels the current activation and waits for its worker.
// The caller holds lifeMu. This function does not acquire lifeMu and does not
// hold the controller mutex while waiting.
func (c *Controller) stopCamera(state, message string) {
	c.mu.Lock()
	cancel := c.cameraCancel
	c.cameraCancel = nil
	if cancel != nil || c.view.CameraEnabled {
		c.cameraGen++
	}
	c.clearCameraFrameLocked()
	if c.view.Connection == ConnectionConnected {
		c.view.CameraEnabled = false
		c.view.CameraState = state
		c.view.CameraMessage = message
		c.view.CameraLastFrame = unavailable
		c.view.CameraActivation = c.cameraGen
		c.view.CameraFrameGeneration = 0
		c.view.CameraWidth = 0
		c.view.CameraHeight = 0
		c.view.CameraFPS = c.cameraFPS
	} else {
		c.setCameraDisconnectedLocked()
	}
	c.bumpLocked()
	c.mu.Unlock()
	if cancel != nil {
		cancel()
	}
	c.cameraWG.Wait()
}

func (c *Controller) stopCameraForSession() {
	c.stopCamera("disabled", "Camera is disabled.")
}

func (c *Controller) clearCameraFrameLocked() {
	c.cameraFrame = nil
	c.cameraFrameGen = 0
	c.cameraFrameSession = 0
	c.cameraFrameAct = 0
	c.cameraFrameAt = time.Time{}
	c.cameraWidth = 0
	c.cameraHeight = 0
}

func (c *Controller) setCameraDisconnectedLocked() {
	c.view.CameraEnabled = false
	c.view.CameraState = "disconnected"
	c.view.CameraMessage = "Camera is unavailable until a printer is connected."
	c.view.CameraLastFrame = unavailable
	c.view.CameraActivation = c.cameraGen
	c.view.CameraFrameGeneration = 0
	c.view.CameraWidth = 0
	c.view.CameraHeight = 0
	c.view.CameraFPS = c.cameraFPS
	c.clearCameraFrameLocked()
}

func (c *Controller) setCameraDisabledLocked() {
	c.view.CameraEnabled = false
	c.view.CameraState = "disabled"
	c.view.CameraMessage = "Camera is disabled."
	c.view.CameraLastFrame = unavailable
	c.view.CameraActivation = c.cameraGen
	c.view.CameraFrameGeneration = 0
	c.view.CameraWidth = 0
	c.view.CameraHeight = 0
	c.view.CameraFPS = c.cameraFPS
}

// OnCameraChanged registers a callback for a new snapshot or camera-state change.
// The callback runs without the controller mutex or lifecycle lock held.
func (c *Controller) OnCameraChanged(fn func()) {
	c.mu.Lock()
	c.cameraChanged = fn
	c.mu.Unlock()
}

func (c *Controller) noteCameraConnectedLocked() {
	if c.view.CameraEnabled {
		return
	}
	c.setCameraDisabledLocked()
}
