package main

import (
	"bytes"
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"

	"openxmaker/internal/app"
)

func TestPrintStatusShowsFinishedJob(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/getState":
			_, _ = w.Write([]byte(`{"func":"getState","result":1}`))
		case "/api/getPrintProgress":
			_, _ = w.Write([]byte(`{"func":"getPrintProgress","result":{"Status":1,"Progress":99,"TimeLeft":25,"TimeUsed":4081}}`))
		case "/api/getPrintInfo":
			_, _ = w.Write([]byte(`{"func":"getPrintInfo","result":{"Status":1,"Print_Status":7,"LastName":"OpenXMaker_Test_03.xcode"}}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	_, portText, err := net.SplitHostPort(server.Listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := strconv.Atoi(portText); err != nil {
		t.Fatal(err)
	}
	var stdout, stderr bytes.Buffer
	code := run([]string{"print", "status", "--host", "127.0.0.1", "--port", portText, "--timeout", "2s"}, &stdout, &stderr)
	text := stdout.String()
	if code != 0 || !strings.Contains(text, "label: ready") || !strings.Contains(text, "print_status: 7") || !strings.Contains(text, "The last job has finished.") || !strings.Contains(text, "last_name: OpenXMaker_Test_03.xcode") || strings.Contains(text, "Start will not be sent.") {
		t.Fatalf("exit %d\n%s\n%s", code, text, stderr.String())
	}
}

func TestPrintStatusSaysStartWillNotBeSent(t *testing.T) {
	for _, status := range []string{"2", "5"} {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			switch r.URL.Path {
			case "/api/getState":
				_, _ = w.Write([]byte(`{"func":"getState","result":` + status + `}`))
			case "/api/getPrintProgress":
				_, _ = w.Write([]byte(`{"func":"getPrintProgress","result":{"Status":1,"Progress":0,"TimeLeft":0,"TimeUsed":0}}`))
			case "/api/getPrintInfo":
				_, _ = w.Write([]byte(`{"func":"getPrintInfo","result":{"Status":` + status + `,"Print_Status":` + status + `}}`))
			default:
				http.NotFound(w, r)
			}
		}))
		_, portText, err := net.SplitHostPort(server.Listener.Addr().String())
		if err != nil {
			server.Close()
			t.Fatal(err)
		}
		var stdout, stderr bytes.Buffer
		code := run([]string{"print", "status", "--host", "127.0.0.1", "--port", portText, "--timeout", "2s"}, &stdout, &stderr)
		server.Close()
		want := "already printing"
		if status == "5" {
			want = "power-cycle the printer"
		}
		if code != 0 || !strings.Contains(stdout.String(), "Start will not be sent.") || !strings.Contains(stdout.String(), want) {
			t.Fatalf("status %s exit %d\n%s\n%s", status, code, stdout.String(), stderr.String())
		}
	}
}

func TestPrintUsageMentionsDirectory(t *testing.T) {
	var stdout, stderr bytes.Buffer
	code := run([]string{"print"}, &stdout, &stderr)
	if code != 2 || !strings.Contains(stderr.String(), "gcode directory") || !strings.Contains(stderr.String(), "Print_Status is 7") || !strings.Contains(stderr.String(), "Start will not be sent unless") || !strings.Contains(stderr.String(), "says why") || !strings.Contains(stderr.String(), "A refusal leads with") || !strings.Contains(stderr.String(), "before another start") {
		t.Fatalf("exit %d %s", code, stderr.String())
	}
}

func TestPrintStartDoesNotSendWhenBusy(t *testing.T) {
	cases := []struct {
		status string
		want   string
	}{
		{"2", "already printing"},
		{"5", "power-cycle the printer"},
	}
	for _, tc := range cases {
		started := false
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			switch r.URL.Path {
			case "/api/getState":
				_, _ = w.Write([]byte(`{"func":"getState","result":` + tc.status + `}`))
			case "/api/getPrintInfo":
				_, _ = w.Write([]byte(`{"func":"getPrintInfo","result":{"Status":` + tc.status + `,"Print_Status":` + tc.status + `}}`))
			default:
				started = true
				http.NotFound(w, r)
			}
		}))
		_, portText, err := net.SplitHostPort(server.Listener.Addr().String())
		if err != nil {
			server.Close()
			t.Fatal(err)
		}
		prev := app.ListStoredForStart
		app.ListStoredForStart = func(context.Context, string, int, int) ([]app.StoredLine, error) {
			return []app.StoredLine{{Name: "a.xcode"}}, nil
		}
		var stdout, stderr bytes.Buffer
		code := run([]string{"print", "start", "--approve", "--host", "127.0.0.1", "--port", portText, "--name", "a.xcode", "--timeout", "2s"}, &stdout, &stderr)
		app.ListStoredForStart = prev
		server.Close()
		if code != 1 || started || !strings.Contains(stderr.String(), "Start will not be sent.") || !strings.Contains(stderr.String(), tc.want) || strings.Contains(stderr.String(), "another upload") {
			t.Fatalf("status %s exit %d started %v %s", tc.status, code, started, stderr.String())
		}
	}
}

func TestPrintStartRefusesMissingFile(t *testing.T) {
	prev := app.ListStoredForStart
	app.ListStoredForStart = func(context.Context, string, int, int) ([]app.StoredLine, error) {
		return []app.StoredLine{{Name: "OpenXMaker_Test_03.xcode"}}, nil
	}
	t.Cleanup(func() { app.ListStoredForStart = prev })
	var stdout, stderr bytes.Buffer
	code := run([]string{"print", "start", "--approve", "--host", "printer.local", "--name", "missing.xcode"}, &stdout, &stderr)
	if code != 2 || !strings.Contains(stderr.String(), "missing.xcode is not in the gcode directory") {
		t.Fatalf("exit %d %s", code, stderr.String())
	}
}

func TestPrintStartRequiresApprove(t *testing.T) {
	var stdout, stderr bytes.Buffer
	code := run([]string{"print", "start", "--host", "printer.local", "--name", "a.xcode"}, &stdout, &stderr)
	if code != 2 || !strings.Contains(stderr.String(), "print start was not approved") {
		t.Fatalf("exit %d %s", code, stderr.String())
	}
}

func TestPrintPauseRequiresApprove(t *testing.T) {
	var stdout, stderr bytes.Buffer
	code := run([]string{"print", "pause", "--host", "printer.local"}, &stdout, &stderr)
	if code != 2 || !strings.Contains(stderr.String(), "print pause was not approved") {
		t.Fatalf("exit %d %s", code, stderr.String())
	}
}

func TestPrintStopPostsEmpty(t *testing.T) {
	var got string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = r.Method + " " + r.URL.Path
		_, _ = w.Write([]byte(`{"func":"stopPrint","result":{"RetCode":0,"RetMessage":"Command done."}}`))
	}))
	defer server.Close()
	_, portText, err := net.SplitHostPort(server.Listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	var stdout, stderr bytes.Buffer
	code := run([]string{"print", "stop", "--approve", "--host", "127.0.0.1", "--port", portText, "--timeout", "2s"}, &stdout, &stderr)
	if code != 0 || got != "POST /api/stopPrint" || !strings.Contains(stdout.String(), "stop sent") {
		t.Fatalf("exit %d got %s %s %s", code, got, stdout.String(), stderr.String())
	}
}
