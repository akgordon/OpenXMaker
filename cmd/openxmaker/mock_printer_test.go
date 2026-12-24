package main

import (
	"encoding/json"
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
	"openxmaker/internal/printer"
)

type mockPrinter struct {
	mu sync.Mutex

	api  *httptest.Server
	file *httptest.Server

	host     string
	apiPort  int
	filePort int

	state []byte
	info  []byte

	files map[string][]byte

	stateCode int
	infoCode  int
	listCode  int
	startCode int

	startBody     []byte
	startRedirect bool

	downloadBody     map[string][]byte
	downloadRedirect bool
	downloadStatus   int

	maxLen           int64
	totalSeqOverride *int
	badAck           bool
	interruptAfter   int
	dropStart        bool

	postUploadStatus5 bool

	onGetState       func()
	holdGetState     chan struct{}
	holdGetStateFrom int
	getStateHits     int
	holdDownload     chan struct{}
	holdStart        chan struct{}
	startSeen        chan struct{}
	holdUploadRead   chan struct{}
	uploadSeen       chan struct{}
	holdAfterChunk   int
	chunkSeen        chan struct{}
	holdChunk        chan struct{}

	requests      []string
	uploadConns   int
	uploadCloses  int
	uploadInits   []string
	startCount    int
	received      map[string][]byte
	silentInitAck bool

	uploadCloseMode   string
	holdUploadClose   chan struct{}
	clientCloseSeen   bool
	clientCloseNormal bool
	uploadTextReads   int
}

func newMockPrinter(t *testing.T) *mockPrinter {
	t.Helper()
	m := &mockPrinter{
		state:        []byte(`{"func":"getState","result":1}`),
		info:         []byte(`{"func":"getPrintInfo","result":{"Status":1,"Print_Status":1,"RecoveryPrint":false,"Message":"Printer is ready."}}`),
		files:        map[string][]byte{},
		received:     map[string][]byte{},
		downloadBody: map[string][]byte{},
		maxLen:       printer.UploadMaxLenBound,
		stateCode:    http.StatusOK,
		infoCode:     http.StatusOK,
		listCode:     http.StatusOK,
		startCode:    http.StatusOK,
		startBody:    []byte(`{"func":"startPrint","result":{"RetCode":0,"RetMessage":"Start print done."}}`),
	}
	m.api = httptest.NewServer(http.HandlerFunc(m.serveAPI))
	m.file = httptest.NewServer(http.HandlerFunc(m.serveFile))
	t.Cleanup(m.api.Close)
	t.Cleanup(m.file.Close)

	apiHost, apiPortText, err := net.SplitHostPort(m.api.Listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	_, filePortText, err := net.SplitHostPort(m.file.Listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	m.host = apiHost
	m.apiPort, err = strconv.Atoi(apiPortText)
	if err != nil {
		t.Fatal(err)
	}
	m.filePort, err = strconv.Atoi(filePortText)
	if err != nil {
		t.Fatal(err)
	}
	if m.apiPort == printer.DefaultPort || m.filePort == printer.DefaultWSPort {
		t.Fatalf("mock ports must be non-default: api %d file %d", m.apiPort, m.filePort)
	}
	return m
}

func (m *mockPrinter) endpoint() translatedEndpoint {
	return translatedEndpoint{Host: m.host, APIPort: m.apiPort, FilePort: m.filePort, Timeout: printer.DefaultDownloadTimeout}
}

func (m *mockPrinter) update(fn func()) {
	m.mu.Lock()
	defer m.mu.Unlock()
	fn()
}

func (m *mockPrinter) record(line string) {
	m.requests = append(m.requests, line)
}

func (m *mockPrinter) snapshotRequests() []string {
	m.mu.Lock()
	defer m.mu.Unlock()
	return append([]string(nil), m.requests...)
}

func (m *mockPrinter) observedStarts() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.startCount
}

func (m *mockPrinter) observedUploads() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.uploadConns
}

func (m *mockPrinter) observedUploadCloses() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.uploadCloses
}

func (m *mockPrinter) observedClientClose() (seen, normal bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.clientCloseSeen, m.clientCloseNormal
}

func (m *mockPrinter) observedUploadTextReads() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.uploadTextReads
}

func (m *mockPrinter) uploadInitSnapshot() []string {
	m.mu.Lock()
	defer m.mu.Unlock()
	return append([]string(nil), m.uploadInits...)
}

func (m *mockPrinter) receivedBytes(name string) []byte {
	m.mu.Lock()
	defer m.mu.Unlock()
	return append([]byte(nil), m.received[name]...)
}

func (m *mockPrinter) resetGetStateHits() {
	m.update(func() { m.getStateHits = 0 })
}

func (m *mockPrinter) setIdle() {
	m.update(func() {
		m.state = []byte(`{"func":"getState","result":1}`)
		m.info = []byte(`{"func":"getPrintInfo","result":{"Status":1,"Print_Status":1,"RecoveryPrint":false,"Message":"Printer is ready."}}`)
	})
}

func (m *mockPrinter) setStatus5() {
	m.update(func() {
		m.state = []byte(`{"func":"getState","result":5}`)
		m.info = []byte(`{"func":"getPrintInfo","result":{"Status":5,"Print_Status":5,"RecoveryPrint":false,"Message":"File is uploading."}}`)
	})
}

func (m *mockPrinter) stored(name string) []byte {
	m.mu.Lock()
	defer m.mu.Unlock()
	return append([]byte(nil), m.files[name]...)
}

func waitHold(hold chan struct{}) {
	if hold != nil {
		<-hold
	}
}

func signalOnce(ch chan struct{}) {
	if ch == nil {
		return
	}
	select {
	case <-ch:
	default:
		close(ch)
	}
}

func (m *mockPrinter) serveAPI(w http.ResponseWriter, r *http.Request) {
	m.mu.Lock()
	m.record(r.Method + " " + r.URL.RequestURI())
	state := append([]byte(nil), m.state...)
	info := append([]byte(nil), m.info...)
	stateCode := m.stateCode
	infoCode := m.infoCode
	listCode := m.listCode
	startCode := m.startCode
	startBody := append([]byte(nil), m.startBody...)
	startRedirect := m.startRedirect
	dropStart := m.dropStart
	holdGetState := m.holdGetState
	holdGetStateFrom := m.holdGetStateFrom
	holdStart := m.holdStart
	startSeen := m.startSeen
	onGetState := m.onGetState
	if r.URL.Path == "/api/getState" {
		m.getStateHits++
		if holdGetStateFrom > 0 && m.getStateHits < holdGetStateFrom {
			holdGetState = nil
		}
	}
	inventory := m.inventoryJSON("getFileList")
	m.mu.Unlock()

	switch r.URL.Path {
	case "/api/getState":
		if onGetState != nil {
			onGetState()
		}
		waitHold(holdGetState)
		w.WriteHeader(stateCode)
		_, _ = w.Write(state)
	case "/api/getPrintInfo":
		w.WriteHeader(infoCode)
		_, _ = w.Write(info)
	case "/api/getFileList":
		w.WriteHeader(listCode)
		_, _ = w.Write(inventory)
	case "/api/getPrintedList":
		w.WriteHeader(listCode)
		_, _ = w.Write([]byte(`{"func":"getPrintedList","result":{"MessageCode":0,"Message":"ready","Files":[]}}`))
	case "/api/startPrint":
		m.mu.Lock()
		m.startCount++
		m.mu.Unlock()
		signalOnce(startSeen)
		waitHold(holdStart)
		if dropStart {
			hj, ok := w.(http.Hijacker)
			if !ok {
				http.Error(w, "hijack", 500)
				return
			}
			conn, _, err := hj.Hijack()
			if err != nil {
				return
			}
			_, _ = conn.Write([]byte("HTTP/1.1 200 OK\r\nContent-Length: 80\r\n\r\n{"))
			_ = conn.Close()
			return
		}
		if startRedirect {
			http.Redirect(w, r, "/api/startPrint?Name=redirect.xcode", http.StatusFound)
			return
		}
		w.WriteHeader(startCode)
		_, _ = w.Write(startBody)
	default:
		http.NotFound(w, r)
	}
}

func (m *mockPrinter) inventoryJSON(fn string) []byte {
	type file struct {
		Name   string `json:"Name"`
		Size   int    `json:"Size"`
		Status int    `json:"Status"`
	}
	files := make([]file, 0, len(m.files))
	for name, body := range m.files {
		files = append(files, file{Name: name, Size: len(body), Status: 0})
	}
	payload := map[string]any{
		"func": fn,
		"result": map[string]any{
			"MessageCode": 0,
			"Message":     "ready",
			"Files":       files,
		},
	}
	raw, _ := json.Marshal(payload)
	return raw
}

func (m *mockPrinter) serveFile(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path == "/ws_api" {
		m.serveUpload(w, r)
		return
	}
	m.mu.Lock()
	m.record(r.Method + " " + r.URL.Path)
	files := map[string][]byte{}
	for name, body := range m.files {
		files[name] = append([]byte(nil), body...)
	}
	downloadBody := map[string][]byte{}
	for name, body := range m.downloadBody {
		downloadBody[name] = append([]byte(nil), body...)
	}
	downloadRedirect := m.downloadRedirect
	downloadStatus := m.downloadStatus
	holdDownload := m.holdDownload
	m.mu.Unlock()

	switch {
	case r.URL.Path == "/":
		_, _ = w.Write([]byte(translatedMongooseTable(`<tr><td><a href="bin/">bin/</a></td><td name=1>1</td><td name=-1>[DIR]</td></tr>`)))
	case r.URL.Path == "/mnt/extsd/xmaker/gcode/":
		var rows strings.Builder
		for name, body := range files {
			fmt.Fprintf(&rows, `<tr><td><a href="%s">%s</a></td><td name=1>1</td><td name=%d>%d</td></tr>`, name, name, len(body), len(body))
		}
		_, _ = w.Write([]byte(translatedMongooseTable(rows.String())))
	case strings.HasPrefix(r.URL.Path, "/mnt/extsd/xmaker/gcode/"):
		name := strings.TrimPrefix(r.URL.Path, "/mnt/extsd/xmaker/gcode/")
		waitHold(holdDownload)
		if downloadRedirect {
			http.Redirect(w, r, "/elsewhere", http.StatusFound)
			return
		}
		if downloadStatus != 0 {
			w.WriteHeader(downloadStatus)
			_, _ = w.Write([]byte("download failed"))
			return
		}
		body, ok := downloadBody[name]
		if !ok {
			body, ok = files[name]
		}
		if !ok {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write(body)
	default:
		http.NotFound(w, r)
	}
}

func (m *mockPrinter) serveUpload(w http.ResponseWriter, r *http.Request) {
	upgrader := websocket.Upgrader{CheckOrigin: func(*http.Request) bool { return true }}
	conn, err := upgrader.Upgrade(w, r, nil)
	if err != nil {
		return
	}
	defer func() {
		_ = conn.Close()
		m.mu.Lock()
		m.uploadCloses++
		m.mu.Unlock()
	}()

	m.mu.Lock()
	m.uploadConns++
	m.record("WS /ws_api")
	maxLen := m.maxLen
	badAck := m.badAck
	interruptAfter := m.interruptAfter
	totalSeqOverride := m.totalSeqOverride
	holdUploadRead := m.holdUploadRead
	uploadSeen := m.uploadSeen
	holdAfterChunk := m.holdAfterChunk
	chunkSeen := m.chunkSeen
	holdChunk := m.holdChunk
	silentInitAck := m.silentInitAck
	uploadCloseMode := m.uploadCloseMode
	holdUploadClose := m.holdUploadClose
	m.mu.Unlock()

	_, init, err := conn.ReadMessage()
	if err != nil {
		return
	}
	m.mu.Lock()
	m.uploadInits = append(m.uploadInits, string(init))
	m.uploadTextReads++
	m.mu.Unlock()
	signalOnce(uploadSeen)
	waitHold(holdUploadRead)
	if silentInitAck {
		_, _, _ = conn.ReadMessage()
		return
	}
	if string(init) != printer.UploadInitText {
		_ = conn.WriteMessage(websocket.TextMessage, []byte(`{"func":"fileUpload","seq":-1,"result":1}`))
		return
	}
	if badAck {
		_ = conn.WriteMessage(websocket.TextMessage, []byte(`{`))
		return
	}
	_ = conn.WriteMessage(websocket.TextMessage, []byte(`{"func":"fileUpload","seq":-1,"result":0}`))

	_, declare, err := conn.ReadMessage()
	if err != nil {
		return
	}
	m.mu.Lock()
	m.uploadTextReads++
	m.mu.Unlock()
	name, size, ok := parseMockDeclare(string(declare))
	if !ok {
		_ = conn.WriteMessage(websocket.TextMessage, []byte(`{"func":"fileUpload","seq":-2,"result":1}`))
		return
	}
	chunks, err := printer.ChunkLengths(size, maxLen)
	if err != nil {
		return
	}
	totalSeq := len(chunks)
	if totalSeqOverride != nil {
		totalSeq = *totalSeqOverride
	}
	ack := fmt.Sprintf(`{"func":"fileUpload","seq":-2,"totalSeq":%d,"maxLen":%d,"result":0}`, totalSeq, maxLen)
	_ = conn.WriteMessage(websocket.TextMessage, []byte(ack))

	var payload []byte
	for i := 0; i < len(chunks); i++ {
		_, msg, err := conn.ReadMessage()
		if err != nil {
			return
		}
		m.mu.Lock()
		m.uploadTextReads++
		m.mu.Unlock()
		_, chunk, err := printer.SplitChunkMessage(msg)
		if err != nil {
			return
		}
		payload = append(payload, chunk...)
		if holdAfterChunk > 0 && i+1 >= holdAfterChunk {
			signalOnce(chunkSeen)
			waitHold(holdChunk)
		}
		if interruptAfter > 0 && i+1 >= interruptAfter {
			return
		}
		_ = conn.WriteMessage(websocket.TextMessage, []byte(fmt.Sprintf(`{"func":"fileUpload","seq":%d,"totalSeq":%d,"result":0}`, i+1, totalSeq)))
	}

	m.mu.Lock()
	m.files[name] = append([]byte(nil), payload...)
	m.received[name] = append([]byte(nil), payload...)
	if m.postUploadStatus5 {
		m.state = []byte(`{"func":"getState","result":5}`)
		m.info = []byte(`{"func":"getPrintInfo","result":{"Status":5,"Print_Status":5,"RecoveryPrint":false,"Message":"File is uploading."}}`)
	}
	m.mu.Unlock()

	m.finishUploadClose(conn, uploadCloseMode, holdUploadClose)
}

func (m *mockPrinter) finishUploadClose(conn *websocket.Conn, mode string, hold chan struct{}) {
	switch mode {
	case "silent":
		conn.SetCloseHandler(func(int, string) error { return nil })
		_, _, err := conn.ReadMessage()
		m.recordClientClose(err)
		waitHold(hold)
		_, _, _ = conn.ReadMessage()
		return
	case "tcp":
		return
	case "server":
		_ = conn.WriteControl(websocket.CloseMessage, websocket.FormatCloseMessage(websocket.CloseNormalClosure, ""), time.Now().Add(time.Second))
	case "malformed":
		_ = conn.WriteMessage(websocket.TextMessage, []byte(`{"func":"fileUpload","seq":99,"result":0}`))
	}
	_, _, err := conn.ReadMessage()
	m.recordClientClose(err)
}

func (m *mockPrinter) recordClientClose(err error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var closeErr *websocket.CloseError
	if errors.As(err, &closeErr) && closeErr.Code != websocket.CloseAbnormalClosure {
		m.clientCloseSeen = true
		m.clientCloseNormal = closeErr.Code == websocket.CloseNormalClosure
	}
}

func parseMockDeclare(text string) (string, int64, bool) {
	parts := strings.Split(text, ",")
	if len(parts) < 4 || parts[0] != "fileUpload" || parts[1] != "-2" {
		return "", 0, false
	}
	size, err := strconv.ParseInt(parts[3], 10, 64)
	if err != nil {
		return "", 0, false
	}
	return parts[2], size, true
}
