package printer

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gorilla/websocket"
)

type uploadCloseProbe struct {
	mu            sync.Mutex
	textReads     int
	clientClose   bool
	closeNormal   bool
	forcedDrop    bool
	handlerDone   chan struct{}
	afterFinalAck chan struct{}
}

func (p *uploadCloseProbe) noteText() {
	p.mu.Lock()
	p.textReads++
	p.mu.Unlock()
}

func (p *uploadCloseProbe) noteClose(err error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	var closeErr *websocket.CloseError
	if errors.As(err, &closeErr) && closeErr.Code != websocket.CloseAbnormalClosure {
		p.clientClose = true
		p.closeNormal = closeErr.Code == websocket.CloseNormalClosure
		return
	}
	if err != nil {
		p.forcedDrop = true
	}
}

func (p *uploadCloseProbe) snapshot() (texts int, clientClose, closeNormal, forcedDrop bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.textReads, p.clientClose, p.closeNormal, p.forcedDrop
}

func serveCountZeroUpload(conn *websocket.Conn, file []byte, probe *uploadCloseProbe, failAck bool, afterAck func(*websocket.Conn)) {
	_, init, err := conn.ReadMessage()
	if err != nil {
		return
	}
	probe.noteText()
	if string(init) != UploadInitText {
		return
	}
	_ = conn.WriteMessage(websocket.TextMessage, []byte(`{"func":"fileUpload","seq":-1,"result":0}`))
	_, _, err = conn.ReadMessage()
	if err != nil {
		return
	}
	probe.noteText()
	if failAck {
		_ = conn.WriteMessage(websocket.TextMessage, []byte(`{`))
		_, _, readErr := conn.ReadMessage()
		probe.noteClose(readErr)
		return
	}
	_ = conn.WriteMessage(websocket.TextMessage, []byte(fmt.Sprintf(`{"func":"fileUpload","seq":-2,"totalSeq":1,"maxLen":%d,"result":0}`, len(file))))
	_, chunk, err := conn.ReadMessage()
	if err != nil {
		return
	}
	probe.noteText()
	seq, payload, err := SplitChunkMessage(chunk)
	if err != nil || seq != 1 || string(payload) != string(file) {
		return
	}
	_ = conn.WriteMessage(websocket.TextMessage, []byte(`{"func":"fileUpload","seq":1,"totalSeq":1,"result":0}`))
	if probe.afterFinalAck != nil {
		close(probe.afterFinalAck)
	}
	if afterAck != nil {
		afterAck(conn)
	}
	_, _, readErr := conn.ReadMessage()
	probe.noteClose(readErr)
}

func startUploadCloseServer(t *testing.T, file []byte, failAck bool, afterAck func(*websocket.Conn)) (string, int, *uploadCloseProbe) {
	t.Helper()
	probe := &uploadCloseProbe{
		handlerDone:   make(chan struct{}),
		afterFinalAck: make(chan struct{}),
	}
	upgrader := websocket.Upgrader{CheckOrigin: func(*http.Request) bool { return true }}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := upgrader.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		defer conn.Close()
		defer close(probe.handlerDone)
		serveCountZeroUpload(conn, file, probe, failAck, afterAck)
	}))
	t.Cleanup(server.Close)
	host, portText, err := net.SplitHostPort(server.Listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	port, err := strconv.Atoi(portText)
	if err != nil {
		t.Fatal(err)
	}
	return host, port, probe
}

func waitUploadCloseHandler(t *testing.T, probe *uploadCloseProbe) {
	t.Helper()
	select {
	case <-probe.handlerDone:
	case <-time.After(3 * time.Second):
		t.Fatal("upload handler did not finish")
	}
}

func TestExchangeUploadGracefulCloseHandshake(t *testing.T) {
	file := []byte("abc,def\r\n\x00")
	host, port, probe := startUploadCloseServer(t, file, false, nil)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	conn, err := DialUpload(ctx, host, port, 2*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	if err := ExchangeUpload(ctx, true, conn, "close.xcode", file, nil); err != nil {
		t.Fatal(err)
	}
	waitUploadCloseHandler(t, probe)
	texts, clientClose, closeNormal, _ := probe.snapshot()
	if texts != 3 {
		t.Fatalf("application messages %d", texts)
	}
	if !clientClose || !closeNormal {
		t.Fatalf("client close seen=%t normal=%t", clientClose, closeNormal)
	}
}

func TestExchangeUploadCloseSilentPeer(t *testing.T) {
	file := []byte("01234567")
	hold := make(chan struct{})
	t.Cleanup(func() { close(hold) })
	host, port, probe := startUploadCloseServer(t, file, false, func(conn *websocket.Conn) {
		conn.SetCloseHandler(func(int, string) error { return nil })
		_, _, _ = conn.ReadMessage()
		<-hold
	})
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	conn, err := DialUpload(ctx, host, port, 2*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	started := time.Now()
	if err := ExchangeUpload(ctx, true, conn, "close.xcode", file, nil); err != nil {
		t.Fatal(err)
	}
	elapsed := time.Since(started)
	if elapsed > 3*time.Second {
		t.Fatalf("silent close wait took %s", elapsed)
	}
	if elapsed < 500*time.Millisecond {
		t.Fatalf("silent close returned too quickly: %s", elapsed)
	}
	texts, _, _, _ := probe.snapshot()
	if texts != 3 {
		t.Fatalf("application messages %d", texts)
	}
}

func TestExchangeUploadCloseTCPDrop(t *testing.T) {
	file := []byte("01234567")
	host, port, probe := startUploadCloseServer(t, file, false, func(conn *websocket.Conn) {
		_ = conn.Close()
	})
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	conn, err := DialUpload(ctx, host, port, 2*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	if err := ExchangeUpload(ctx, true, conn, "close.xcode", file, nil); err != nil {
		t.Fatal(err)
	}
	waitUploadCloseHandler(t, probe)
	texts, clientClose, _, _ := probe.snapshot()
	if texts != 3 {
		t.Fatalf("application messages %d", texts)
	}
	if clientClose {
		t.Fatal("TCP drop recorded as a received close frame")
	}
}

func TestExchangeUploadCloseServerInitiated(t *testing.T) {
	file := []byte("01234567")
	host, port, probe := startUploadCloseServer(t, file, false, func(conn *websocket.Conn) {
		_ = conn.WriteControl(websocket.CloseMessage, websocket.FormatCloseMessage(websocket.CloseNormalClosure, ""), time.Now().Add(time.Second))
	})
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	conn, err := DialUpload(ctx, host, port, 2*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	if err := ExchangeUpload(ctx, true, conn, "close.xcode", file, nil); err != nil {
		t.Fatal(err)
	}
	waitUploadCloseHandler(t, probe)
	texts, _, _, _ := probe.snapshot()
	if texts != 3 {
		t.Fatalf("application messages %d", texts)
	}
}

func TestExchangeUploadCloseMalformedReply(t *testing.T) {
	file := []byte("01234567")
	host, port, probe := startUploadCloseServer(t, file, false, func(conn *websocket.Conn) {
		_ = conn.WriteMessage(websocket.TextMessage, []byte(`{"func":"fileUpload","seq":99,"result":0}`))
	})
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	conn, err := DialUpload(ctx, host, port, 2*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	if err := ExchangeUpload(ctx, true, conn, "close.xcode", file, nil); err != nil {
		t.Fatal(err)
	}
	waitUploadCloseHandler(t, probe)
	texts, _, _, _ := probe.snapshot()
	if texts != 3 {
		t.Fatalf("application messages %d", texts)
	}
}

func TestExchangeUploadCloseCanceled(t *testing.T) {
	file := []byte("01234567")
	hold := make(chan struct{})
	t.Cleanup(func() { close(hold) })
	host, port, probe := startUploadCloseServer(t, file, false, func(conn *websocket.Conn) {
		<-hold
	})
	ctx, cancel := context.WithCancel(context.Background())
	conn, err := DialUpload(ctx, host, port, 2*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() {
		done <- ExchangeUpload(ctx, true, conn, "close.xcode", file, nil)
	}()
	select {
	case <-probe.afterFinalAck:
	case <-time.After(2 * time.Second):
		t.Fatal("final acknowledgement not observed")
	}
	time.Sleep(20 * time.Millisecond)
	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("canceled close did not return")
	}
}

func TestExchangeUploadCloseDeadline(t *testing.T) {
	file := []byte("01234567")
	hold := make(chan struct{})
	t.Cleanup(func() { close(hold) })
	host, port, probe := startUploadCloseServer(t, file, false, func(conn *websocket.Conn) {
		<-hold
	})
	ctx, cancel := context.WithTimeout(context.Background(), 250*time.Millisecond)
	defer cancel()
	conn, err := DialUpload(ctx, host, port, 2*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	started := time.Now()
	if err := ExchangeUpload(ctx, true, conn, "close.xcode", file, nil); err != nil {
		t.Fatal(err)
	}
	elapsed := time.Since(started)
	if elapsed > 2*time.Second {
		t.Fatalf("deadline close took %s", elapsed)
	}
	texts, _, _, _ := probe.snapshot()
	if texts != 3 {
		t.Fatalf("application messages %d", texts)
	}
}

func TestExchangeUploadAckFailureForcedClose(t *testing.T) {
	file := []byte("01234567")
	host, port, probe := startUploadCloseServer(t, file, true, nil)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	conn, err := DialUpload(ctx, host, port, 2*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	if err := ExchangeUpload(ctx, true, conn, "close.xcode", file, nil); err == nil {
		t.Fatal("malformed acknowledgement accepted")
	}
	waitUploadCloseHandler(t, probe)
	texts, clientClose, closeNormal, forcedDrop := probe.snapshot()
	if texts != 2 {
		t.Fatalf("application messages %d", texts)
	}
	if clientClose || closeNormal {
		t.Fatal("failed acknowledgement recorded a received close frame")
	}
	if !forcedDrop {
		t.Fatal("failed acknowledgement did not release the connection")
	}
}

func TestCloseUploadSocketAlwaysReleases(t *testing.T) {
	file := []byte("01234567")
	host, port, probe := startUploadCloseServer(t, file, false, func(conn *websocket.Conn) {
		_ = conn.Close()
	})
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	conn, err := DialUpload(ctx, host, port, 2*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	if err := conn.WriteMessage(websocket.TextMessage, []byte(UploadInitText)); err != nil {
		t.Fatal(err)
	}
	if _, err := readUploadAck(ctx, conn, -1, false); err != nil {
		t.Fatal(err)
	}
	declare, err := DeclareText("close.xcode", int64(len(file)))
	if err != nil {
		t.Fatal(err)
	}
	if err := conn.WriteMessage(websocket.TextMessage, []byte(declare)); err != nil {
		t.Fatal(err)
	}
	if _, err := readUploadAck(ctx, conn, -2, true); err != nil {
		t.Fatal(err)
	}
	msg, err := ChunkMessage(1, file)
	if err != nil {
		t.Fatal(err)
	}
	if err := conn.WriteMessage(websocket.TextMessage, msg); err != nil {
		t.Fatal(err)
	}
	if _, err := readUploadAck(ctx, conn, 1, true); err != nil {
		t.Fatal(err)
	}
	_ = CloseUploadSocket(ctx, conn, true)
	if err := conn.WriteMessage(websocket.TextMessage, []byte("fileUpload,-1,0")); err == nil {
		t.Fatal("released connection still accepted a write")
	}
	waitUploadCloseHandler(t, probe)
}

func TestCloseUploadSocketFakeSocketFallback(t *testing.T) {
	sock := &scriptSocket{}
	if err := CloseUploadSocket(context.Background(), sock, true); err != nil {
		t.Fatal(err)
	}
	if sock.closed != 1 {
		t.Fatalf("closed %d", sock.closed)
	}
}

func TestUploadCloseResultClassification(t *testing.T) {
	normal := &websocket.CloseError{Code: websocket.CloseNormalClosure}
	empty := &websocket.CloseError{Code: websocket.CloseNoStatusReceived}
	abnormal := &websocket.CloseError{Code: websocket.CloseAbnormalClosure, Text: "unexpected EOF"}
	writeFail := errors.New("write close failed")

	if err := uploadCloseResult(nil, normal); err != nil {
		t.Fatalf("normal close = %v", err)
	}
	if err := uploadCloseResult(nil, empty); err != nil {
		t.Fatalf("empty close = %v", err)
	}
	if err := uploadCloseResult(nil, abnormal); err == nil {
		t.Fatal("abnormal closure classified as success")
	}
	if err := uploadCloseResult(writeFail, normal); err == nil {
		t.Fatal("write failure classified as success")
	}
	if err := uploadCloseResult(nil, nil); err == nil {
		t.Fatal("unexpected data classified as success")
	}
	if err := uploadCloseResult(nil, context.Canceled); err == nil {
		t.Fatal("cancellation classified as success")
	}
	if err := uploadCloseResult(nil, context.DeadlineExceeded); err == nil {
		t.Fatal("timeout classified as success")
	}
}

func TestCloseUploadSocketNormalPeerClose(t *testing.T) {
	conn, probe := startClosePeer(t, func(peer *websocket.Conn, probe *closePeerProbe) {
		_, _, err := peer.ReadMessage()
		probeClose(probe, err)
	})
	if err := CloseUploadSocket(context.Background(), conn, true); err != nil {
		t.Fatalf("normal close = %v", err)
	}
	waitClosePeer(t, probe)
	if !probe.seenClose || probe.closeCode != websocket.CloseNormalClosure {
		t.Fatalf("peer close seen=%t code=%d", probe.seenClose, probe.closeCode)
	}
	assertConnReleased(t, conn)
}

func TestCloseUploadSocketEmptyPeerClose(t *testing.T) {
	conn, probe := startClosePeer(t, func(peer *websocket.Conn, probe *closePeerProbe) {
		peer.SetCloseHandler(func(int, string) error {
			return peer.WriteControl(websocket.CloseMessage, websocket.FormatCloseMessage(websocket.CloseNoStatusReceived, ""), time.Now().Add(time.Second))
		})
		_, _, err := peer.ReadMessage()
		probeClose(probe, err)
	})
	if err := CloseUploadSocket(context.Background(), conn, true); err != nil {
		t.Fatalf("empty close = %v", err)
	}
	waitClosePeer(t, probe)
	assertConnReleased(t, conn)
}

func TestGorillaEmptyCloseReportsNoStatus(t *testing.T) {
	conn, _ := startClosePeer(t, func(peer *websocket.Conn, _ *closePeerProbe) {
		_ = peer.WriteControl(websocket.CloseMessage, websocket.FormatCloseMessage(websocket.CloseNoStatusReceived, ""), time.Now().Add(time.Second))
		_, _, _ = peer.ReadMessage()
	})
	_, _, err := conn.ReadMessage()
	var closeErr *websocket.CloseError
	if !errors.As(err, &closeErr) || closeErr.Code != websocket.CloseNoStatusReceived {
		t.Fatalf("empty close error = %v", err)
	}
	_ = conn.Close()
}

func TestCloseUploadSocketAbnormalTCPDrop(t *testing.T) {
	conn, probe := startClosePeer(t, func(peer *websocket.Conn, _ *closePeerProbe) {
		_ = peer.Close()
	})
	err := CloseUploadSocket(context.Background(), conn, true)
	if err == nil {
		t.Fatal("abnormal TCP drop classified as success")
	}
	var closeErr *websocket.CloseError
	if errors.As(err, &closeErr) && closeErr.Code != websocket.CloseAbnormalClosure && closeErr.Code != websocket.CloseNormalClosure {
		t.Fatalf("abnormal drop error = %v", err)
	}
	waitClosePeer(t, probe)
	if probe.seenClose {
		t.Fatal("abnormal closure recorded as a received close frame")
	}
	assertConnReleased(t, conn)
}

func TestGorillaTCPDropReportsAbnormalClosure(t *testing.T) {
	conn, _ := startClosePeer(t, func(peer *websocket.Conn, _ *closePeerProbe) {
		_ = peer.Close()
	})
	_, _, err := conn.ReadMessage()
	var closeErr *websocket.CloseError
	if !errors.As(err, &closeErr) || closeErr.Code != websocket.CloseAbnormalClosure {
		t.Fatalf("TCP drop error = %v", err)
	}
	_ = conn.Close()
}

func TestCloseUploadSocketWriteFailure(t *testing.T) {
	conn, probe := startClosePeer(t, func(peer *websocket.Conn, probe *closePeerProbe) {
		_, _, err := peer.ReadMessage()
		probeClose(probe, err)
	})
	if err := conn.Close(); err != nil {
		t.Fatal(err)
	}
	if err := CloseUploadSocket(context.Background(), conn, true); err == nil {
		t.Fatal("write failure classified as success")
	}
	waitClosePeer(t, probe)
}

func TestCloseUploadSocketSilentPeerTimeout(t *testing.T) {
	hold := make(chan struct{})
	t.Cleanup(func() { close(hold) })
	conn, _ := startClosePeer(t, func(peer *websocket.Conn, _ *closePeerProbe) {
		peer.SetCloseHandler(func(int, string) error { return nil })
		_, _, _ = peer.ReadMessage()
		<-hold
	})
	started := time.Now()
	err := CloseUploadSocket(context.Background(), conn, true)
	elapsed := time.Since(started)
	if err == nil {
		t.Fatal("silent peer classified as success")
	}
	if elapsed < 500*time.Millisecond || elapsed > 3*time.Second {
		t.Fatalf("silent timeout elapsed %s", elapsed)
	}
	assertConnReleased(t, conn)
}

func TestCloseUploadSocketUnexpectedData(t *testing.T) {
	conn, probe := startClosePeer(t, func(peer *websocket.Conn, probe *closePeerProbe) {
		_ = peer.WriteMessage(websocket.TextMessage, []byte(`{"func":"fileUpload","seq":99}`))
		_, _, err := peer.ReadMessage()
		probeClose(probe, err)
	})
	if err := CloseUploadSocket(context.Background(), conn, true); err == nil {
		t.Fatal("unexpected data classified as success")
	}
	waitClosePeer(t, probe)
	assertConnReleased(t, conn)
}

func TestCloseUploadSocketCanceled(t *testing.T) {
	hold := make(chan struct{})
	t.Cleanup(func() { close(hold) })
	conn, _ := startClosePeer(t, func(peer *websocket.Conn, _ *closePeerProbe) {
		<-hold
	})
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		done <- CloseUploadSocket(ctx, conn, true)
	}()
	time.Sleep(30 * time.Millisecond)
	cancel()
	select {
	case err := <-done:
		if err == nil {
			t.Fatal("cancellation classified as success")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("canceled close did not return")
	}
	assertConnReleased(t, conn)
}

func TestCloseUploadSocketShorterDeadline(t *testing.T) {
	hold := make(chan struct{})
	t.Cleanup(func() { close(hold) })
	conn, _ := startClosePeer(t, func(peer *websocket.Conn, _ *closePeerProbe) {
		peer.SetCloseHandler(func(int, string) error { return nil })
		_, _, _ = peer.ReadMessage()
		<-hold
	})
	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()
	started := time.Now()
	err := CloseUploadSocket(ctx, conn, true)
	elapsed := time.Since(started)
	if err == nil {
		t.Fatal("short deadline classified as success")
	}
	if elapsed > time.Second {
		t.Fatalf("short deadline waited %s", elapsed)
	}
	assertConnReleased(t, conn)
}

type closePeerProbe struct {
	done      chan struct{}
	seenClose bool
	closeCode int
}

func startClosePeer(t *testing.T, handle func(*websocket.Conn, *closePeerProbe)) (*websocket.Conn, *closePeerProbe) {
	t.Helper()
	probe := &closePeerProbe{done: make(chan struct{})}
	upgrader := websocket.Upgrader{CheckOrigin: func(*http.Request) bool { return true }}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		peer, err := upgrader.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		defer peer.Close()
		defer close(probe.done)
		handle(peer, probe)
	}))
	t.Cleanup(server.Close)
	url := "ws" + strings.TrimPrefix(server.URL, "http")
	conn, _, err := websocket.DefaultDialer.Dial(url, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	return conn, probe
}

func probeClose(probe *closePeerProbe, err error) {
	var closeErr *websocket.CloseError
	if errors.As(err, &closeErr) && closeErr.Code != websocket.CloseAbnormalClosure {
		probe.seenClose = true
		probe.closeCode = closeErr.Code
	}
}

func waitClosePeer(t *testing.T, probe *closePeerProbe) {
	t.Helper()
	select {
	case <-probe.done:
	case <-time.After(3 * time.Second):
		t.Fatal("close peer did not finish")
	}
}

func assertConnReleased(t *testing.T, conn *websocket.Conn) {
	t.Helper()
	if err := conn.WriteMessage(websocket.TextMessage, []byte("fileUpload,-1,0")); err == nil {
		t.Fatal("released connection still accepted a write")
	}
}
