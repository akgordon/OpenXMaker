package printer

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestStartPrintAcceptedReply(t *testing.T) {
	var got string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = r.URL.RequestURI()
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"func":"startPrint","result":{"RetCode":0,"RetMessage":"Start print done.","MessageCode":0,"Message":"Printer is ready."}}`))
	}))
	defer server.Close()
	client, err := newTestClient(server)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := client.StartPrint(context.Background(), "OpenXMaker_Test_03.xcode"); err != nil {
		t.Fatal(err)
	}
	if got != "/api/startPrint?Name=OpenXMaker_Test_03.xcode" {
		t.Fatalf("uri %s", got)
	}
}

func TestStartPrintRejectsOtherReply(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"func":"startPrint","result":{"RetCode":1,"RetMessage":"no"}}`))
	}))
	defer server.Close()
	client, err := newTestClient(server)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := client.StartPrint(context.Background(), "a.xcode"); err == nil {
		t.Fatal("bad reply accepted")
	}
}

func TestStartPrintWhenIdleSkipsBusyPrinter(t *testing.T) {
	started := false
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/getState":
			_, _ = w.Write([]byte(`{"func":"getState","result":2}`))
		case "/api/getPrintInfo":
			_, _ = w.Write([]byte(`{"func":"getPrintInfo","result":{"Status":2,"Print_Status":2}}`))
		default:
			started = true
			w.WriteHeader(http.StatusInternalServerError)
		}
	}))
	defer server.Close()
	client, err := newTestClient(server)
	if err != nil {
		t.Fatal(err)
	}
	_, err = client.StartPrintWhenIdle(context.Background(), "a.xcode")
	if err == nil || !strings.Contains(err.Error(), "already printing") || started {
		t.Fatalf("err %v started %v", err, started)
	}
}

func TestStartPrintWhenIdleStatus5AsksForAnotherStart(t *testing.T) {
	started := false
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/getState":
			_, _ = w.Write([]byte(`{"func":"getState","result":5}`))
		case "/api/getPrintInfo":
			_, _ = w.Write([]byte(`{"func":"getPrintInfo","result":{"Status":5,"Print_Status":5}}`))
		default:
			started = true
			w.WriteHeader(http.StatusInternalServerError)
		}
	}))
	defer server.Close()
	client, err := newTestClient(server)
	if err != nil {
		t.Fatal(err)
	}
	_, err = client.StartPrintWhenIdle(context.Background(), "a.xcode")
	if err == nil || !strings.Contains(err.Error(), "before another start") || strings.Contains(err.Error(), "another upload") || started {
		t.Fatalf("err %v started %v", err, started)
	}
}

func TestStartPrintWhenIdleAllowsFinishedStatus(t *testing.T) {
	var got string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/getState":
			_, _ = w.Write([]byte(`{"func":"getState","result":1}`))
		case "/api/getPrintInfo":
			_, _ = w.Write([]byte(`{"func":"getPrintInfo","result":{"Status":1,"Print_Status":7}}`))
		default:
			got = r.URL.RequestURI()
			_, _ = w.Write([]byte(`{"func":"startPrint","result":{"RetCode":0,"RetMessage":"Start print done."}}`))
		}
	}))
	defer server.Close()
	client, err := newTestClient(server)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := client.StartPrintWhenIdle(context.Background(), "a.xcode"); err != nil {
		t.Fatal(err)
	}
	if got != "/api/startPrint?Name=a.xcode" {
		t.Fatalf("uri %s", got)
	}
}

func TestProgressLabel(t *testing.T) {
	if ProgressLabel(1) != "ready" || ProgressLabel(2) != "printing" || ProgressLabel(5) != "power-cycle the printer before another upload" || ProgressLabel(7) != "unclassified" {
		t.Fatal(ProgressLabel(7))
	}
}

func TestFormatSeconds(t *testing.T) {
	if FormatSeconds(104) != "1m44s" || FormatSeconds(4081) != "68m01s" || FormatSeconds(0) != "0m00s" {
		t.Fatalf("%s %s", FormatSeconds(104), FormatSeconds(4081))
	}
}

func TestPauseResumeStopPostEmpty(t *testing.T) {
	paths := map[string]func(*Client) (Exchange, error){}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.ContentLength != 0 {
			t.Errorf("method %s length %d", r.Method, r.ContentLength)
		}
		op := strings.TrimPrefix(r.URL.Path, "/api/")
		_, _ = w.Write([]byte(`{"func":"` + op + `","result":{"RetCode":0,"RetMessage":"Command done."}}`))
	}))
	defer server.Close()
	client, err := newTestClient(server)
	if err != nil {
		t.Fatal(err)
	}
	paths["pausePrint"] = func(c *Client) (Exchange, error) { return c.PausePrint(context.Background()) }
	paths["resumePrint"] = func(c *Client) (Exchange, error) { return c.ResumePrint(context.Background()) }
	paths["stopPrint"] = func(c *Client) (Exchange, error) { return c.StopPrint(context.Background()) }
	for op, call := range paths {
		if _, err := call(client); err != nil {
			t.Fatalf("%s %v", op, err)
		}
	}
}

func TestParseProgress(t *testing.T) {
	raw := []byte(`{"func":"getPrintProgress","result":{"Status":2,"Progress":97,"TimeLeft":104,"TimeUsed":4002,"Z":18.91940689086914,"ExtTarget":225,"ExtCurrent":225.60000610351562}}`)
	got, err := ParseProgress(raw)
	if err != nil {
		t.Fatal(err)
	}
	if got.Status != 2 || got.Progress != 97 || got.TimeLeft != 104 || got.TimeUsed != 4002 || got.Z != "18.91940689086914" || got.ExtTarget != "225" || got.ExtCurrent != "225.60000610351562" {
		t.Fatalf("%+v", got)
	}
	if _, err := ParseProgress([]byte(`{"result":{}}`)); err == nil {
		t.Fatal("missing counters accepted")
	}
}

func TestStartPrintRejectsBadName(t *testing.T) {
	client, err := New("printer.local", 8000, time.Second)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := client.StartPrint(context.Background(), "a.gcode"); err == nil || !strings.Contains(err.Error(), ".xcode") {
		t.Fatal(err)
	}
}

func newTestClient(server *httptest.Server) (*Client, error) {
	return &Client{baseURL: server.URL, http: server.Client(), timeout: time.Second}, nil
}
