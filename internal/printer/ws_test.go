package printer

import (
	"context"
	"errors"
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

func TestWSGetStateSuccess(t *testing.T) {
	body := []byte(`{"func":"getState","result":1,"model":"X-MAKER JOY AI+","session":{"id":"abc"}}`)
	var gotType int
	var gotPayload string
	session := newTestWS(t, func(conn *websocket.Conn) {
		messageType, payload, err := conn.ReadMessage()
		if err != nil {
			t.Errorf("read: %v", err)
			return
		}
		gotType = messageType
		gotPayload = string(payload)
		if err := conn.WriteMessage(websocket.TextMessage, body); err != nil {
			t.Errorf("write: %v", err)
		}
		_, _, _ = conn.ReadMessage()
	})
	state, ex, err := session.GetState(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if gotType != websocket.TextMessage || gotPayload != "getState" {
		t.Fatalf("sent type %d payload %q", gotType, gotPayload)
	}
	if string(state.Raw) != string(body) || string(ex.Raw) != string(body) {
		t.Fatalf("raw = %s", state.Raw)
	}
	if state.Func == nil || *state.Func != "getState" || string(state.Result) != "1" {
		t.Fatalf("func/result = %v %s", state.Func, state.Result)
	}
	if string(state.Extra["model"]) != `"X-MAKER JOY AI+"` {
		t.Fatalf("model = %s", state.Extra["model"])
	}
	if !jsonRawEqual(state.Extra["session"], []byte(`{"id":"abc"}`)) {
		t.Fatalf("session = %s", state.Extra["session"])
	}
	if ex.CloseErr != nil {
		t.Fatalf("close = %v", ex.CloseErr)
	}
	if ex.Received != len(body) || !strings.HasSuffix(ex.URL, "/ws_api") {
		t.Fatalf("exchange = %+v", ex)
	}
}

func TestWSFragmentedMessage(t *testing.T) {
	part1 := []byte(`{"func":"getState","result":1,`)
	part2 := []byte(`"model":"JOY"}`)
	session := newTestWS(t, func(conn *websocket.Conn) {
		if _, _, err := conn.ReadMessage(); err != nil {
			t.Errorf("read: %v", err)
			return
		}
		if err := writeWSFrame(conn.UnderlyingConn(), 0x1, part1, false); err != nil {
			t.Errorf("frame: %v", err)
			return
		}
		if err := writeWSFrame(conn.UnderlyingConn(), 0x0, part2, true); err != nil {
			t.Errorf("frame: %v", err)
		}
	})
	state, _, err := session.GetState(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if string(state.Raw) != string(part1)+string(part2) {
		t.Fatalf("reassembled = %s", state.Raw)
	}
	if string(state.Extra["model"]) != `"JOY"` {
		t.Fatalf("model = %s", state.Extra["model"])
	}
}

func TestWSMalformedJSON(t *testing.T) {
	session := newTestWS(t, func(conn *websocket.Conn) {
		_, _, _ = conn.ReadMessage()
		_ = conn.WriteMessage(websocket.TextMessage, []byte(`{"func":`))
	})
	_, ex, err := session.GetState(context.Background())
	if !errors.Is(err, &Error{Kind: KindJSON}) {
		t.Fatalf("error = %v", err)
	}
	if string(ex.Raw) != `{"func":` {
		t.Fatalf("raw = %s", ex.Raw)
	}
}

func TestWSBinaryAndEmptyAndDisconnect(t *testing.T) {
	binary := newTestWS(t, func(conn *websocket.Conn) {
		_, _, _ = conn.ReadMessage()
		_ = conn.WriteMessage(websocket.BinaryMessage, []byte(`{"func":"getState","result":1}`))
	})
	if _, _, err := binary.GetState(context.Background()); !errors.Is(err, &Error{Kind: KindProtocol}) {
		t.Fatalf("binary error = %v", err)
	}

	empty := newTestWS(t, func(conn *websocket.Conn) {
		_, _, _ = conn.ReadMessage()
		_ = conn.WriteMessage(websocket.TextMessage, nil)
	})
	if _, _, err := empty.GetState(context.Background()); !errors.Is(err, &Error{Kind: KindProtocol}) {
		t.Fatalf("empty error = %v", err)
	}

	dropped := newTestWS(t, func(conn *websocket.Conn) {
		_, _, _ = conn.ReadMessage()
		_ = conn.Close()
	})
	if _, _, err := dropped.GetState(context.Background()); err == nil {
		t.Fatal("disconnect succeeded")
	} else if !errors.Is(err, &Error{Kind: KindProtocol}) && !errors.Is(err, &Error{Kind: KindNetwork}) {
		t.Fatalf("disconnect error = %v", err)
	}
}

func TestWSConnectionFailure(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := listener.Addr().(*net.TCPAddr).Port
	if err := listener.Close(); err != nil {
		t.Fatal(err)
	}
	session, err := NewWS("127.0.0.1", port, time.Second)
	if err != nil {
		t.Fatal(err)
	}
	_, _, err = session.GetState(context.Background())
	if !errors.Is(err, &Error{Kind: KindNetwork}) && !errors.Is(err, &Error{Kind: KindTimeout}) {
		t.Fatalf("error = %v", err)
	}
}

func TestWSTimeout(t *testing.T) {
	session := newTestWS(t, func(conn *websocket.Conn) {
		_, _, _ = conn.ReadMessage()
		time.Sleep(300 * time.Millisecond)
	})
	session.timeout = 40 * time.Millisecond
	session.dialer.HandshakeTimeout = session.timeout
	_, _, err := session.GetState(context.Background())
	if !errors.Is(err, &Error{Kind: KindTimeout}) {
		t.Fatalf("error = %v", err)
	}
}

func TestWSCanceled(t *testing.T) {
	started := make(chan struct{})
	session := newTestWS(t, func(conn *websocket.Conn) {
		_, _, _ = conn.ReadMessage()
		close(started)
		time.Sleep(300 * time.Millisecond)
	})
	ctx, cancel := context.WithCancel(context.Background())
	errc := make(chan error, 1)
	go func() {
		_, _, err := session.GetState(ctx)
		errc <- err
	}()
	<-started
	cancel()
	select {
	case err := <-errc:
		if !errors.Is(err, &Error{Kind: KindCanceled}) {
			t.Fatalf("error = %v", err)
		}
	case <-time.After(time.Second):
		t.Fatal("canceled call did not return")
	}
}

func TestWSCancelWhileWaiting(t *testing.T) {
	started := make(chan struct{})
	release := make(chan struct{})
	session := newTestWS(t, func(conn *websocket.Conn) {
		_, _, _ = conn.ReadMessage()
		select {
		case <-started:
		default:
			close(started)
		}
		<-release
		_ = conn.WriteMessage(websocket.TextMessage, []byte(`{"func":"getState","result":1}`))
	})
	first := make(chan error, 1)
	go func() {
		_, _, err := session.GetState(context.Background())
		first <- err
	}()
	<-started
	ctx, cancel := context.WithCancel(context.Background())
	second := make(chan error, 1)
	go func() {
		_, _, err := session.GetState(ctx)
		second <- err
	}()
	time.Sleep(40 * time.Millisecond)
	cancel()
	select {
	case err := <-second:
		if !errors.Is(err, &Error{Kind: KindCanceled}) {
			t.Fatalf("waiter error = %v", err)
		}
	case <-time.After(time.Second):
		t.Fatal("waiter did not return on cancel")
	}
	close(release)
	select {
	case err := <-first:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(time.Second):
		t.Fatal("first exchange did not finish")
	}
}

func TestWSOversized(t *testing.T) {
	payload := make([]byte, MaxBody+1)
	for i := range payload {
		payload[i] = 'a'
	}
	session := newTestWS(t, func(conn *websocket.Conn) {
		_, _, _ = conn.ReadMessage()
		_ = conn.WriteMessage(websocket.TextMessage, payload)
	})
	_, _, err := session.GetState(context.Background())
	if !errors.Is(err, &Error{Kind: KindTooLarge}) {
		t.Fatalf("error = %v", err)
	}
}

func TestWSCloseWithoutAckStillSucceeds(t *testing.T) {
	hold := make(chan struct{})
	session := newTestWS(t, func(conn *websocket.Conn) {
		_, _, _ = conn.ReadMessage()
		_ = conn.WriteMessage(websocket.TextMessage, []byte(`{"func":"getState","result":1}`))
		<-hold
		_ = conn.Close()
	})
	session.closeBudget = 40 * time.Millisecond
	state, ex, err := session.GetState(context.Background())
	close(hold)
	if err != nil {
		t.Fatal(err)
	}
	if state == nil || string(state.Result) != "1" {
		t.Fatalf("state = %+v", state)
	}
	if ex.CloseErr == nil {
		t.Fatal("expected a close diagnostic when the server does not acknowledge")
	}
}

func TestWSConcurrentExchanges(t *testing.T) {
	var mu sync.Mutex
	var n int
	session := newTestWS(t, func(conn *websocket.Conn) {
		if _, payload, err := conn.ReadMessage(); err != nil || string(payload) != "getState" {
			t.Errorf("payload = %q err %v", payload, err)
			return
		}
		mu.Lock()
		n++
		id := n
		mu.Unlock()
		body := []byte(`{"func":"getState","result":1,"n":` + strconv.Itoa(id) + `}`)
		_ = conn.WriteMessage(websocket.TextMessage, body)
		_, _, _ = conn.ReadMessage()
	})
	var wg sync.WaitGroup
	errc := make(chan error, 2)
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			state, _, err := session.GetState(context.Background())
			if err != nil {
				errc <- err
				return
			}
			if string(state.Result) != "1" || len(state.Extra["n"]) == 0 {
				errc <- errors.New("missing fields")
			}
		}()
	}
	wg.Wait()
	close(errc)
	for err := range errc {
		t.Fatal(err)
	}
}

func TestNewWSHost(t *testing.T) {
	session, err := NewWS("::1", DefaultWSPort, time.Second)
	if err != nil {
		t.Fatal(err)
	}
	if session.URL() != "ws://[::1]:8001/ws_api" {
		t.Fatalf("url = %s", session.URL())
	}
	if _, err := NewWS("http://printer.local", DefaultWSPort, time.Second); err == nil {
		t.Fatal("scheme was accepted")
	}
}

func newTestWS(t *testing.T, handle func(*websocket.Conn)) *WSSession {
	t.Helper()
	upgrader := websocket.Upgrader{CheckOrigin: func(*http.Request) bool { return true }}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != wsPath {
			http.NotFound(w, r)
			return
		}
		conn, err := upgrader.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		defer conn.Close()
		handle(conn)
	}))
	t.Cleanup(server.Close)
	_, portText, err := net.SplitHostPort(server.Listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	port, err := strconv.Atoi(portText)
	if err != nil {
		t.Fatal(err)
	}
	session, err := NewWS("127.0.0.1", port, 2*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	return session
}

func writeWSFrame(conn net.Conn, opcode byte, payload []byte, fin bool) error {
	if len(payload) > 125 {
		return errors.New("test frame is too large")
	}
	header0 := opcode
	if fin {
		header0 |= 0x80
	}
	frame := append([]byte{header0, byte(len(payload))}, payload...)
	_, err := conn.Write(frame)
	return err
}
