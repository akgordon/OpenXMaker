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
	"sync/atomic"
	"testing"
	"time"

	"openxmaker/internal/app"
	"openxmaker/internal/printer"
)

func TestPrintStartCLIAndUIRefuseMutatedTranslatedFiles(t *testing.T) {
	synthetic := convertSyntheticBar(t)
	cases := []struct {
		name string
		body []byte
	}{
		{"stripped", bytes.ReplaceAll(bytes.ReplaceAll(synthetic, []byte(";LAYER_CHANGE\r\n"), nil), []byte("; Experimental OpenXMaker conversion from OrcaSlicer 2.5.4 - not approved for upload\r\n"), nil)},
		{"provenance", bytes.Replace(synthetic, []byte("; Experimental OpenXMaker conversion from OrcaSlicer 2.5.4 - not approved for upload"), []byte("; advisory provenance comment"), 1)},
		{"injected", append(append([]byte(nil), synthetic...), []byte("W0 X1 Y1\r\nK1 F2100 E-1\r\n")...)},
		{"mixed", append(append([]byte(nil), synthetic...), []byte("W0 X1 Y1\r\nG1 X2 Y2 E1\r\n")...)},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			started := false
			server := newProductionStartServer(t, tc.name+".xcode", tc.body, &started)
			_, portText, err := net.SplitHostPort(server.Listener.Addr().String())
			if err != nil {
				t.Fatal(err)
			}
			prev := app.ListStoredForStart
			app.ListStoredForStart = func(context.Context, string, int, int) ([]app.StoredLine, error) {
				return []app.StoredLine{{Name: tc.name + ".xcode"}}, nil
			}
			t.Cleanup(func() { app.ListStoredForStart = prev })
			var stdout, stderr bytes.Buffer
			code := run([]string{"print", "start", "--approve", "--host", "127.0.0.1", "--port", portText, "--file-port", portText, "--name", tc.name + ".xcode", "--timeout", "2s"}, &stdout, &stderr)
			if code == 0 || started {
				t.Fatalf("CLI %s exit %d started %v\n%s", tc.name, code, started, stderr.String())
			}

			port, err := strconv.Atoi(portText)
			if err != nil {
				t.Fatal(err)
			}
			prevAPI, prevFile := productionStartAPIPort, productionStartFilePort
			productionStartAPIPort = port
			productionStartFilePort = port
			t.Cleanup(func() {
				productionStartAPIPort = prevAPI
				productionStartFilePort = prevFile
			})
			host, _, err := net.SplitHostPort(server.Listener.Addr().String())
			if err != nil {
				t.Fatal(err)
			}
			if err := startStoredPrint(context.Background(), host, tc.name+".xcode"); err == nil || started {
				t.Fatalf("UI %s err %v started %v", tc.name, err, started)
			}
		})
	}
}

func TestPrintStartCLIAndUIZeroStartsWhenReadinessFails(t *testing.T) {
	native, err := os.ReadFile(filepath.Join("..", "..", "testdata", "public", "synthetic_native.xcode"))
	if err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		name  string
		state string
		info  string
	}{
		{"busy", `{"func":"getState","result":2}`, `{"func":"getPrintInfo","result":{"Status":2,"Print_Status":2}}`},
		{"status5", `{"func":"getState","result":5}`, `{"func":"getPrintInfo","result":{"Status":5,"Print_Status":5}}`},
		{"duplicate", `{"func":"getState","result":1,"result":1}`, `{"func":"getPrintInfo","result":{"Status":1,"Print_Status":1}}`},
		{"null", `{"func":"getState","result":null}`, `{"func":"getPrintInfo","result":{"Status":1,"Print_Status":1}}`},
		{"wrong-func", `{"func":"getPrintInfo","result":1}`, `{"func":"getPrintInfo","result":{"Status":1,"Print_Status":1}}`},
		{"trailing", `{"func":"getState","result":1}{`, `{"func":"getPrintInfo","result":{"Status":1,"Print_Status":1}}`},
		{"recovery", `{"func":"getState","result":1}`, `{"func":"getPrintInfo","result":{"Status":1,"Print_Status":1,"RecoveryPrint":true}}`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var starts int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case "/api/getState":
					_, _ = w.Write([]byte(tc.state))
				case "/api/getPrintInfo":
					_, _ = w.Write([]byte(tc.info))
				case "/api/startPrint":
					atomic.AddInt32(&starts, 1)
					_, _ = w.Write([]byte(`{"func":"startPrint","result":{"RetCode":0,"RetMessage":"Start print done."}}`))
				default:
					http.NotFound(w, r)
				}
			}))
			defer server.Close()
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
			if code == 0 || atomic.LoadInt32(&starts) != 0 {
				t.Fatalf("CLI %s exit %d starts %d\n%s", tc.name, code, starts, stderr.String())
			}

			port, err := strconv.Atoi(portText)
			if err != nil {
				t.Fatal(err)
			}
			prevAPI, prevFile := productionStartAPIPort, productionStartFilePort
			productionStartAPIPort = port
			productionStartFilePort = port
			t.Cleanup(func() {
				productionStartAPIPort = prevAPI
				productionStartFilePort = prevFile
			})
			host, _, err := net.SplitHostPort(server.Listener.Addr().String())
			if err != nil {
				t.Fatal(err)
			}
			if err := startStoredPrint(context.Background(), host, "native.xcode"); err == nil || atomic.LoadInt32(&starts) != 0 {
				t.Fatalf("UI %s err %v starts %d", tc.name, err, starts)
			}
		})
	}
	_ = native
}

func TestPrintStartUsesConfiguredPortsAndExactName(t *testing.T) {
	native, err := os.ReadFile(filepath.Join("..", "..", "testdata", "public", "synthetic_native.xcode"))
	if err != nil {
		t.Fatal(err)
	}
	var order []string
	var startName string
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		order = append(order, "api:"+r.URL.Path)
		switch r.URL.Path {
		case "/api/getState":
			_, _ = w.Write([]byte(`{"func":"getState","result":1}`))
		case "/api/getPrintInfo":
			_, _ = w.Write([]byte(`{"func":"getPrintInfo","result":{"Status":1,"Print_Status":1}}`))
		case "/api/getFileList":
			_, _ = w.Write([]byte(`{"func":"getFileList","result":{"MessageCode":0,"Message":"ready","Files":[{"Name":"native.xcode","Size":1,"Status":0}]}}`))
		case "/api/getPrintedList":
			_, _ = w.Write([]byte(`{"func":"getPrintedList","result":{"MessageCode":0,"Message":"ready","Files":[]}}`))
		case "/api/startPrint":
			startName = r.URL.Query().Get("Name")
			_, _ = w.Write([]byte(`{"func":"startPrint","result":{"RetCode":0,"RetMessage":"Start print done."}}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer api.Close()
	files := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		order = append(order, "file:"+r.URL.Path)
		switch r.URL.Path {
		case "/":
			_, _ = w.Write([]byte(translatedMongooseTable(`<tr><td><a href="bin/">bin/</a></td><td name=1>1</td><td name=-1>[DIR]</td></tr>`)))
		case "/mnt/extsd/xmaker/gcode/":
			row := `<tr><td><a href="native.xcode">native.xcode</a></td><td name=1>1</td><td name=` + strconv.Itoa(len(native)) + `>` + strconv.Itoa(len(native)) + `</td></tr>`
			_, _ = w.Write([]byte(translatedMongooseTable(row)))
		case "/mnt/extsd/xmaker/gcode/native.xcode":
			_, _ = w.Write(native)
		default:
			http.NotFound(w, r)
		}
	}))
	defer files.Close()
	_, apiPort, err := net.SplitHostPort(api.Listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	_, filePort, err := net.SplitHostPort(files.Listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	prev := app.ListStoredForStart
	app.ListStoredForStart = listGcodeOnPorts
	t.Cleanup(func() { app.ListStoredForStart = prev })
	var stdout, stderr bytes.Buffer
	code := run([]string{"print", "start", "--approve", "--host", "127.0.0.1", "--port", apiPort, "--file-port", filePort, "--name", "native.xcode", "--timeout", "2s"}, &stdout, &stderr)
	if code != 0 || startName != "native.xcode" || !strings.Contains(stdout.String(), "start sent for native.xcode") {
		t.Fatalf("exit %d name %s\n%s\n%s\n%v", code, startName, stdout.String(), stderr.String(), order)
	}
	if len(order) == 0 || order[len(order)-1] != "api:/api/startPrint" {
		t.Fatalf("order %v", order)
	}

	listed := false
	prev = app.ListStoredForStart
	app.ListStoredForStart = func(context.Context, string, int, int) ([]app.StoredLine, error) {
		listed = true
		return nil, nil
	}
	t.Cleanup(func() { app.ListStoredForStart = prev })
	stdout.Reset()
	stderr.Reset()
	code = run([]string{"print", "start", "--approve", "--host", "127.0.0.1", "--port", apiPort, "--file-port", filePort, "--name", "bad/name.xcode", "--timeout", "2s"}, &stdout, &stderr)
	if code == 0 || listed {
		t.Fatalf("invalid name exit %d listed %v\n%s", code, listed, stderr.String())
	}
}

func TestPrintStartCLIAndUIRefuseMalformedNativeContent(t *testing.T) {
	native, err := os.ReadFile(filepath.Join("..", "..", "testdata", "public", "synthetic_native.xcode"))
	if err != nil {
		t.Fatal(err)
	}
	body := bytes.Replace(native, []byte("M104 S225"), []byte("M104"), 1)
	started := false
	server := newProductionStartServer(t, "native.xcode", body, &started)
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
	if code == 0 || started {
		t.Fatalf("CLI malformed native exit %d started %v\n%s", code, started, stderr.String())
	}
	port, err := strconv.Atoi(portText)
	if err != nil {
		t.Fatal(err)
	}
	prevAPI, prevFile := productionStartAPIPort, productionStartFilePort
	productionStartAPIPort = port
	productionStartFilePort = port
	t.Cleanup(func() {
		productionStartAPIPort = prevAPI
		productionStartFilePort = prevFile
	})
	host, _, err := net.SplitHostPort(server.Listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	if err := startStoredPrint(context.Background(), host, "native.xcode"); err == nil || started {
		t.Fatalf("UI malformed native err %v started %v", err, started)
	}
}

func TestPrintStartFailsClosedOnStatusHTTPErrors(t *testing.T) {
	native, err := os.ReadFile(filepath.Join("..", "..", "testdata", "public", "synthetic_native.xcode"))
	if err != nil {
		t.Fatal(err)
	}
	idleState := []byte(`{"func":"getState","result":1}`)
	idleInfo := []byte(`{"func":"getPrintInfo","result":{"Status":1,"Print_Status":1}}`)
	cases := []struct {
		name      string
		failState bool
		failInfo  bool
		second    bool
	}{
		{"initial-state", true, false, false},
		{"initial-info", false, true, false},
		{"final-state", true, false, true},
		{"final-info", false, true, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var starts int32
			var stateCalls, infoCalls int32
			api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case "/api/getState":
					n := atomic.AddInt32(&stateCalls, 1)
					if tc.failState && (!tc.second || n > 1) {
						w.WriteHeader(http.StatusInternalServerError)
						_, _ = w.Write(idleState)
						return
					}
					_, _ = w.Write(idleState)
				case "/api/getPrintInfo":
					n := atomic.AddInt32(&infoCalls, 1)
					if tc.failInfo && (!tc.second || n > 1) {
						w.WriteHeader(http.StatusInternalServerError)
						_, _ = w.Write(idleInfo)
						return
					}
					_, _ = w.Write(idleInfo)
				case "/api/startPrint":
					atomic.AddInt32(&starts, 1)
					_, _ = w.Write([]byte(`{"func":"startPrint","result":{"RetCode":0,"RetMessage":"Start print done."}}`))
				default:
					http.NotFound(w, r)
				}
			}))
			defer api.Close()
			files := newProductionStartServer(t, "native.xcode", native, new(bool))
			_, apiPort, err := net.SplitHostPort(api.Listener.Addr().String())
			if err != nil {
				t.Fatal(err)
			}
			_, filePort, err := net.SplitHostPort(files.Listener.Addr().String())
			if err != nil {
				t.Fatal(err)
			}
			prev := app.ListStoredForStart
			app.ListStoredForStart = func(context.Context, string, int, int) ([]app.StoredLine, error) {
				return []app.StoredLine{{Name: "native.xcode"}}, nil
			}
			t.Cleanup(func() { app.ListStoredForStart = prev })
			var stdout, stderr bytes.Buffer
			code := run([]string{"print", "start", "--approve", "--host", "127.0.0.1", "--port", apiPort, "--file-port", filePort, "--name", "native.xcode", "--timeout", "2s"}, &stdout, &stderr)
			if code == 0 || atomic.LoadInt32(&starts) != 0 {
				t.Fatalf("CLI %s exit %d starts %d\n%s", tc.name, code, starts, stderr.String())
			}

			atomic.StoreInt32(&starts, 0)
			atomic.StoreInt32(&stateCalls, 0)
			atomic.StoreInt32(&infoCalls, 0)
			port, err := strconv.Atoi(apiPort)
			if err != nil {
				t.Fatal(err)
			}
			filePortN, err := strconv.Atoi(filePort)
			if err != nil {
				t.Fatal(err)
			}
			prevAPI, prevFile := productionStartAPIPort, productionStartFilePort
			prevDownload := app.DownloadStoredForStart
			productionStartAPIPort = port
			productionStartFilePort = filePortN
			app.DownloadStoredForStart = func(ctx context.Context, host string, apiPort, filePort int, name string) ([]byte, error) {
				return append([]byte(nil), native...), nil
			}
			t.Cleanup(func() {
				productionStartAPIPort = prevAPI
				productionStartFilePort = prevFile
				app.DownloadStoredForStart = prevDownload
			})
			host, _, err := net.SplitHostPort(api.Listener.Addr().String())
			if err != nil {
				t.Fatal(err)
			}
			if err := startStoredPrint(context.Background(), host, "native.xcode"); err == nil || atomic.LoadInt32(&starts) != 0 {
				t.Fatalf("UI %s err %v starts %d", tc.name, err, starts)
			}
		})
	}
}

func TestTranslatedHTTPStatusFailsClosed(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/getState":
			w.WriteHeader(http.StatusBadGateway)
			_, _ = w.Write([]byte(`{"func":"getState","result":1}`))
		case "/api/getPrintInfo":
			_, _ = w.Write([]byte(`{"func":"getPrintInfo","result":{"Status":1,"Print_Status":1}}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	_, portText, err := net.SplitHostPort(server.Listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	port, err := strconv.Atoi(portText)
	if err != nil {
		t.Fatal(err)
	}
	client, err := printer.New("127.0.0.1", port, 2*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := readTranslatedHTTPStatus(context.Background(), client); err == nil {
		t.Fatal("HTTP error with idle JSON accepted")
	}
}

func TestNativeUploadStillUsesStoreNote(t *testing.T) {
	synthetic := convertSyntheticBar(t)
	marked := append(append([]byte(nil), synthetic...), []byte("W0 X1 Y1\r\nK1 F2100 E-1\r\n")...)
	path := writeTempXcode(t, "marked.xcode", marked)
	if err := refuseUnreadyFile(path); err != nil {
		t.Fatalf("native upload unexpectedly refused StoreNote-ready mixed content: %v", err)
	}
	class, err := classifyPrintContent(marked)
	if err == nil && productionStartAllowed(class) == nil {
		t.Fatal("print-start authorized mixed content")
	}
}
