package printer

import (
	"context"
	"errors"
	"sync"
	"time"

	"github.com/gorilla/websocket"
)

// UploadCloseBudget is the preferred wait for a peer WebSocket close reply
// after a successful count-0 upload. The wait is also bounded by the remaining
// operation context deadline. A close-handshake result is diagnostic only: it
// is not an upload acknowledgement, stored-file proof, or printer-readiness
// result.
const UploadCloseBudget = time.Second

type uploadCloseConn interface {
	WriteControl(messageType int, data []byte, deadline time.Time) error
	SetReadDeadline(t time.Time) error
	ReadMessage() (messageType int, data []byte, err error)
	Close() error
}

// CloseUploadSocket releases conn. When graceful is true and conn supports a
// WebSocket close handshake, it sends a normal close frame and waits a bounded
// time for a peer reply. The underlying connection is always released,
// including timeout, cancellation, malformed reply, and transport failure.
// Test sockets that implement only TextSocket are closed without a handshake.
func CloseUploadSocket(ctx context.Context, conn TextSocket, graceful bool) error {
	if conn == nil {
		return nil
	}
	var once sync.Once
	release := func() {
		once.Do(func() { _ = conn.Close() })
	}
	defer release()
	if !graceful {
		return nil
	}
	hs, ok := conn.(uploadCloseConn)
	if !ok {
		return nil
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	budget := UploadCloseBudget
	if deadline, ok := ctx.Deadline(); ok {
		if remain := time.Until(deadline); remain < budget {
			budget = remain
		}
	}
	if budget <= 0 {
		return context.DeadlineExceeded
	}
	deadline := time.Now().Add(budget)
	stop := make(chan struct{})
	defer close(stop)
	go func() {
		select {
		case <-ctx.Done():
			release()
		case <-stop:
		}
	}()
	writeErr := hs.WriteControl(websocket.CloseMessage, websocket.FormatCloseMessage(websocket.CloseNormalClosure, ""), deadline)
	_ = hs.SetReadDeadline(deadline)
	_, _, readErr := hs.ReadMessage()
	if err := ctx.Err(); err != nil && !receivedUploadCloseFrame(readErr) {
		return err
	}
	return uploadCloseResult(writeErr, readErr)
}

// uploadCloseResult classifies the close handshake. Gorilla reports a received
// close frame as *websocket.CloseError. An empty close payload is reported as
// CloseNoStatusReceived (1005). TCP termination without a close frame is
// reported as CloseAbnormalClosure (1006) and is not a completed handshake.
func uploadCloseResult(writeErr, readErr error) error {
	if writeErr != nil {
		return writeErr
	}
	if readErr == nil {
		return errors.New("unexpected data during close")
	}
	if receivedUploadCloseFrame(readErr) {
		return nil
	}
	return readErr
}

func receivedUploadCloseFrame(err error) bool {
	var peerClose *websocket.CloseError
	if !errors.As(err, &peerClose) {
		return false
	}
	// 1006 is reserved and is not sent on the wire. Gorilla synthesizes it
	// when the TCP connection ends without a received close frame.
	return peerClose.Code != websocket.CloseAbnormalClosure
}
