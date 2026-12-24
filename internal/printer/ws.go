package printer

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"time"

	"github.com/gorilla/websocket"
)

const (
	// DefaultWSPort is the observed WebSocket port.
	DefaultWSPort = 8001
	// wsCloseBudget bounds the best-effort close handshake. It is not part of
	// the status result: a decoded getState still succeeds when the peer does
	// not acknowledge the close.
	wsCloseBudget = 200 * time.Millisecond
	wsPath        = "/ws_api"
)

// WSExchange is one WebSocket getState attempt. CloseErr is diagnostic only.
type WSExchange struct {
	URL      string
	Sent     string
	Received int
	Elapsed  time.Duration
	Raw      []byte
	CloseErr error
}

// WSSession sends the verified plain-text getState command. It does not expose
// a general command writer. Concurrent GetState calls are serialized.
type WSSession struct {
	url         string
	timeout     time.Duration
	dialer      *websocket.Dialer
	sem         chan struct{}
	closeBudget time.Duration
}

// NewWS builds a session for a hostname or IP address. host must not include a
// scheme, path, space, or port.
func NewWS(host string, port int, timeout time.Duration) (*WSSession, error) {
	normalized, err := normalizeHost(host)
	if err != nil {
		return nil, err
	}
	if port < 1 || port > 65535 {
		return nil, &Error{Kind: KindConfig, Err: fmt.Errorf("port %d is outside 1-65535", port)}
	}
	if timeout <= 0 {
		return nil, &Error{Kind: KindConfig, Err: errors.New("timeout must be positive")}
	}
	return &WSSession{
		url:     "ws://" + net.JoinHostPort(normalized, fmt.Sprintf("%d", port)) + wsPath,
		timeout: timeout,
		dialer: &websocket.Dialer{
			Proxy:            http.ProxyFromEnvironment,
			HandshakeTimeout: timeout,
		},
		sem:         make(chan struct{}, 1),
		closeBudget: wsCloseBudget,
	}, nil
}

// URL is the normalized ws://host:port/ws_api address.
func (s *WSSession) URL() string {
	return s.url
}

// GetState dials, sends the literal text getState, reads one reassembled
// message, and closes. The timeout covers waiting for another exchange, the
// dial, the write, the read, and the close attempt. A close-handshake failure
// is recorded on WSExchange.CloseErr and does not replace a decoded response.
func (s *WSSession) GetState(ctx context.Context) (state *State, ex WSExchange, err error) {
	start := time.Now()
	defer func() { ex.Elapsed = time.Since(start) }()

	ex.URL = s.url
	ex.Sent = opState
	opCtx, cancel := context.WithTimeout(ctx, s.timeout)
	defer cancel()

	if err = s.acquire(opCtx); err != nil {
		return nil, ex, err
	}
	defer s.release()

	conn, resp, dialErr := s.dialer.DialContext(opCtx, s.url, nil)
	if resp != nil && resp.Body != nil {
		resp.Body.Close()
	}
	if dialErr != nil {
		return nil, ex, &Error{Kind: classifyTransport(opCtx, dialErr), Op: opState, URL: s.url, Err: dialErr}
	}

	stop := make(chan struct{})
	done := make(chan struct{})
	go func() {
		defer close(done)
		select {
		case <-opCtx.Done():
			_ = conn.Close()
		case <-stop:
		}
	}()
	defer func() {
		close(stop)
		<-done
	}()
	defer s.finishClose(conn, opCtx, &ex)

	writeDeadline := deadlineOf(opCtx)
	if err = conn.SetWriteDeadline(writeDeadline); err != nil {
		return nil, ex, wsProtocol(s.url, err)
	}
	if err = conn.WriteMessage(websocket.TextMessage, []byte(opState)); err != nil {
		return nil, ex, s.exchangeErr(opCtx, err)
	}

	// MaxBody bounds a status message. A later file transfer needs its own limit.
	conn.SetReadLimit(MaxBody)
	if err = conn.SetReadDeadline(writeDeadline); err != nil {
		return nil, ex, wsProtocol(s.url, err)
	}
	messageType, payload, readErr := conn.ReadMessage()
	if readErr != nil {
		return nil, ex, s.exchangeErr(opCtx, readErr)
	}
	if messageType != websocket.TextMessage {
		return nil, ex, wsProtocol(s.url, errors.New("response is not a text message"))
	}
	if len(payload) == 0 {
		return nil, ex, wsProtocol(s.url, errors.New("empty response"))
	}
	ex.Raw = append([]byte(nil), payload...)
	ex.Received = len(payload)
	state, err = decodeState(payload)
	if err != nil {
		var pe *Error
		if errors.As(err, &pe) {
			pe.Op = opState
			pe.URL = s.url
			pe.Raw = ex.Raw
		}
		return nil, ex, err
	}
	return state, ex, nil
}

func (s *WSSession) acquire(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return s.ctxErr(ctx, err)
	}
	select {
	case <-ctx.Done():
		return s.ctxErr(ctx, ctx.Err())
	case s.sem <- struct{}{}:
		if err := ctx.Err(); err != nil {
			s.release()
			return s.ctxErr(ctx, err)
		}
		return nil
	}
}

func (s *WSSession) release() {
	select {
	case <-s.sem:
	default:
	}
}

func (s *WSSession) ctxErr(ctx context.Context, err error) error {
	kind := KindNetwork
	switch {
	case errors.Is(ctx.Err(), context.Canceled) && !errors.Is(ctx.Err(), context.DeadlineExceeded):
		kind = KindCanceled
	case errors.Is(ctx.Err(), context.DeadlineExceeded):
		kind = KindTimeout
	default:
		kind = classifyTransport(ctx, err)
	}
	return &Error{Kind: kind, Op: opState, URL: s.url, Err: err}
}

func (s *WSSession) exchangeErr(ctx context.Context, err error) error {
	if errors.Is(err, websocket.ErrReadLimit) {
		return &Error{Kind: KindTooLarge, Op: opState, URL: s.url, Err: err}
	}
	if ctx.Err() != nil {
		return s.ctxErr(ctx, err)
	}
	var closeErr *websocket.CloseError
	if errors.As(err, &closeErr) || websocket.IsUnexpectedCloseError(err) || errors.Is(err, websocket.ErrCloseSent) {
		return wsProtocol(s.url, err)
	}
	var netErr net.Error
	if errors.As(err, &netErr) && netErr.Timeout() {
		return &Error{Kind: KindTimeout, Op: opState, URL: s.url, Err: err}
	}
	return &Error{Kind: classifyTransport(ctx, err), Op: opState, URL: s.url, Err: err}
}

func wsProtocol(url string, err error) error {
	return &Error{Kind: KindProtocol, Op: opState, URL: url, Err: err}
}

func (s *WSSession) finishClose(conn *websocket.Conn, ctx context.Context, ex *WSExchange) {
	budget := s.closeBudget
	if budget <= 0 {
		budget = wsCloseBudget
	}
	if deadline, ok := ctx.Deadline(); ok {
		if remain := time.Until(deadline); remain < budget {
			budget = remain
		}
	}
	if budget <= 0 {
		ex.CloseErr = errors.New("close budget exhausted")
		_ = conn.Close()
		return
	}
	deadline := time.Now().Add(budget)
	writeErr := conn.WriteControl(websocket.CloseMessage, websocket.FormatCloseMessage(websocket.CloseNormalClosure, ""), deadline)
	_ = conn.SetReadDeadline(deadline)
	_, _, readErr := conn.ReadMessage()
	_ = conn.Close()
	ex.CloseErr = closeResult(writeErr, readErr)
}

func closeResult(writeErr, readErr error) error {
	var peerClose *websocket.CloseError
	if errors.As(readErr, &peerClose) {
		return nil
	}
	if readErr == nil {
		return errors.New("unexpected data during close")
	}
	if writeErr != nil {
		return fmt.Errorf("close write: %w; close read: %v", writeErr, readErr)
	}
	return readErr
}

func deadlineOf(ctx context.Context) time.Time {
	if deadline, ok := ctx.Deadline(); ok {
		return deadline
	}
	return time.Now().Add(DefaultTimeout)
}
