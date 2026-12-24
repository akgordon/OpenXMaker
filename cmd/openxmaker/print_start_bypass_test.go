package main

import (
	"bytes"
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"openxmaker/internal/app"
)

func TestPrintStartCLICannotBypassTranslatedAuthorization(t *testing.T) {
	synthetic := convertSyntheticBar(t)
	started := false
	server := newProductionStartServer(t, "synthetic.xcode", synthetic, &started)
	_, portText, err := net.SplitHostPort(server.Listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	prev := app.ListStoredForStart
	app.ListStoredForStart = func(context.Context, string, int, int) ([]app.StoredLine, error) {
		return []app.StoredLine{{Name: "synthetic.xcode"}}, nil
	}
	t.Cleanup(func() { app.ListStoredForStart = prev })

	var stdout, stderr bytes.Buffer
	code := run([]string{"print", "start", "--approve", "--host", "127.0.0.1", "--port", portText, "--file-port", portText, "--name", "synthetic.xcode", "--timeout", "2s"}, &stdout, &stderr)
	if code == 0 || started || !strings.Contains(stderr.String(), "translated print start is disabled") {
		t.Fatalf("translated CLI start exit %d started %v\n%s\n%s", code, started, stdout.String(), stderr.String())
	}

	stdout.Reset()
	stderr.Reset()
	code = run([]string{"print", "start", "--approve", "--host", "127.0.0.1", "--port", portText, "--file-port", portText, "--name", "synthetic.xcode", "--file", "synthetic.xcode", "--timeout", "2s"}, &stdout, &stderr)
	if code != 2 || started {
		t.Fatalf("native start accepted --file exit %d started %v\n%s", code, started, stderr.String())
	}
}

func TestPrintStartCLIPreservesNativeAndExperimental(t *testing.T) {
	native, err := os.ReadFile(filepath.Join("..", "..", "testdata", "public", "synthetic_native.xcode"))
	if err != nil {
		t.Fatal(err)
	}
	started := false
	server := newProductionStartServer(t, "native.xcode", native, &started)
	_, portText, err := net.SplitHostPort(server.Listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	prev := app.ListStoredForStart
	app.ListStoredForStart = func(context.Context, string, int, int) ([]app.StoredLine, error) {
		return []app.StoredLine{{Name: "native.xcode"}}, nil
	}
	t.Cleanup(func() { app.ListStoredForStart = prev })
	var stdout, stderr bytes.Buffer
	code := run([]string{"print", "start", "--approve", "--host", "127.0.0.1", "--port", portText, "--file-port", portText, "--name", "native.xcode", "--timeout", "2s"}, &stdout, &stderr)
	if code != 0 || !started || !strings.Contains(stdout.String(), "start sent for native.xcode") {
		t.Fatalf("native start exit %d started %v\n%s\n%s", code, started, stdout.String(), stderr.String())
	}

	translated := convertPublicValidBar(t)
	started = false
	exp := newProductionStartServer(t, "cube.xcode", translated, &started)
	_, expPort, err := net.SplitHostPort(exp.Listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	app.ListStoredForStart = func(context.Context, string, int, int) ([]app.StoredLine, error) {
		return []app.StoredLine{{Name: "cube.xcode"}}, nil
	}
	stdout.Reset()
	stderr.Reset()
	code = run([]string{"print", "start", "--approve", "--host", "127.0.0.1", "--port", expPort, "--file-port", expPort, "--name", "cube.xcode", "--timeout", "2s"}, &stdout, &stderr)
	if code == 0 || started || !strings.Contains(stderr.String()+stdout.String(), "translated print start is disabled in production") {
		t.Fatalf("translated start exit %d started %v\n%s\n%s", code, started, stdout.String(), stderr.String())
	}
}

func TestUIStartCannotBypassTranslatedAuthorization(t *testing.T) {
	synthetic := convertSyntheticBar(t)
	started := false
	server := newProductionStartServer(t, "synthetic.xcode", synthetic, &started)
	host, portText, err := net.SplitHostPort(server.Listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	port, err := strconv.Atoi(portText)
	if err != nil {
		t.Fatal(err)
	}
	prevList, prevAPI, prevFile := app.ListStoredForStart, productionStartAPIPort, productionStartFilePort
	app.ListStoredForStart = func(context.Context, string, int, int) ([]app.StoredLine, error) {
		return []app.StoredLine{{Name: "synthetic.xcode"}}, nil
	}
	productionStartAPIPort = port
	productionStartFilePort = port
	t.Cleanup(func() {
		app.ListStoredForStart = prevList
		productionStartAPIPort = prevAPI
		productionStartFilePort = prevFile
	})
	err = startStoredPrint(context.Background(), host, "synthetic.xcode")
	if err == nil || started || !strings.Contains(err.Error(), "translated print start is disabled") {
		t.Fatalf("ui translated start %v started %v", err, started)
	}
}

func TestPrintStartRejectsUnknownAndNativeLookingTranslated(t *testing.T) {
	unknown := []byte(";Generated with X-MAKER Slicer.\r\n;End of header\r\nG0 X1\r\n")
	started := false
	server := newProductionStartServer(t, "unknown.xcode", unknown, &started)
	_, portText, err := net.SplitHostPort(server.Listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	prev := app.ListStoredForStart
	app.ListStoredForStart = func(context.Context, string, int, int) ([]app.StoredLine, error) {
		return []app.StoredLine{{Name: "unknown.xcode"}}, nil
	}
	t.Cleanup(func() { app.ListStoredForStart = prev })
	var stdout, stderr bytes.Buffer
	code := run([]string{"print", "start", "--approve", "--host", "127.0.0.1", "--port", portText, "--file-port", portText, "--name", "unknown.xcode", "--timeout", "2s"}, &stdout, &stderr)
	if code == 0 || started {
		t.Fatalf("unknown start exit %d started %v\n%s", code, started, stderr.String())
	}

	synthetic := convertSyntheticBar(t)
	marked := append(append([]byte(nil), synthetic...), []byte("W0 X1 Y1\r\nK1 F2100 E-1\r\n")...)
	started = false
	markedServer := newProductionStartServer(t, "marked.xcode", marked, &started)
	_, markedPort, err := net.SplitHostPort(markedServer.Listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	app.ListStoredForStart = func(context.Context, string, int, int) ([]app.StoredLine, error) {
		return []app.StoredLine{{Name: "marked.xcode"}}, nil
	}
	stdout.Reset()
	stderr.Reset()
	code = run([]string{"print", "start", "--approve", "--host", "127.0.0.1", "--port", markedPort, "--file-port", markedPort, "--name", "marked.xcode", "--timeout", "2s"}, &stdout, &stderr)
	if code == 0 || started {
		t.Fatalf("marked start exit %d started %v\n%s", code, started, stderr.String())
	}
}

func newProductionStartServer(t *testing.T, name string, body []byte, started *bool) *httptest.Server {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/getState":
			_, _ = w.Write([]byte(`{"func":"getState","result":1}`))
		case "/api/getPrintInfo":
			_, _ = w.Write([]byte(`{"func":"getPrintInfo","result":{"Status":1,"Print_Status":1}}`))
		case "/api/startPrint":
			*started = true
			_, _ = w.Write([]byte(`{"func":"startPrint","result":{"RetCode":0,"RetMessage":"Start print done."}}`))
		case "/api/getFileList":
			_, _ = w.Write([]byte(`{"func":"getFileList","result":{"MessageCode":0,"Message":"ready","Files":[{"Name":"` + name + `","Size":1,"Status":0}]}}`))
		case "/api/getPrintedList":
			_, _ = w.Write([]byte(`{"func":"getPrintedList","result":{"MessageCode":0,"Message":"ready","Files":[]}}`))
		case "/":
			_, _ = w.Write([]byte(translatedMongooseTable(`<tr><td><a href="bin/">bin/</a></td><td name=1>1</td><td name=-1>[DIR]</td></tr>`)))
		case "/mnt/extsd/xmaker/gcode/":
			row := `<tr><td><a href="` + name + `">` + name + `</a></td><td name=1>1</td><td name=` + strconv.Itoa(len(body)) + `>` + strconv.Itoa(len(body)) + `</td></tr>`
			_, _ = w.Write([]byte(translatedMongooseTable(row)))
		case "/mnt/extsd/xmaker/gcode/" + name:
			_, _ = w.Write(body)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(server.Close)
	return server
}
