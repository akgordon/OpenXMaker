package printer

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestParseStartPrintAckOutcomes(t *testing.T) {
	ok := ParseStartPrintAck([]byte(`{"func":"startPrint","result":{"RetCode":0,"RetMessage":"Start print done."}}`))
	if ok.Outcome != StartAckAcknowledged {
		t.Fatalf("success %+v", ok)
	}
	nonzero := ParseStartPrintAck([]byte(`{"func":"startPrint","result":{"RetCode":1,"RetMessage":"no"}}`))
	if nonzero.Outcome != StartAckUncertain {
		t.Fatalf("nonzero %+v", nonzero)
	}
	cases := []string{
		`{"func":"startPrint","result":{"RetMessage":"Start print done."}}`,
		`{"func":"startPrint","result":{"RetCode":null,"RetMessage":"Start print done."}}`,
		`{"func":"startPrint","result":{"RetCode":0}}`,
		`{"func":"startPrint","result":{"RetCode":0,"RetMessage":null}}`,
		`{"func":"startPrint","result":{"RetCode":0,"RetMessage":1}}`,
		`{"func":"startPrint","result":{"RetCode":1,"RetMessage":"Start print done."}}`,
		`{"func":"startPrint","result":{"RetCode":0,"RetMessage":"Start print done.","retmessage":"Start print done."}}`,
		`{"func":"startPrint","result":{"retcode":0,"RetMessage":"Start print done."}}`,
		`{"func":"startPrint","result":{"RetCode":0,"retmessage":"Start print done."}}`,
		`{"func":"getState","result":{"RetCode":0,"RetMessage":"Start print done."}}`,
		`{"func":"startPrint","func":"startPrint","result":{"RetCode":0,"RetMessage":"Start print done."}}`,
		`{"func":"startPrint","Func":"startPrint","result":{"RetCode":0,"RetMessage":"Start print done."}}`,
		`{`,
		`{"func":"startPrint","result":{"RetCode":0,"RetMessage":"nope"}}`,
		`{"func":"startPrint","result":{"RetCode":0,"RetMessage":"Start print done."}}{"x":1}`,
	}
	for _, raw := range cases {
		got := ParseStartPrintAck([]byte(raw))
		if got.Outcome != StartAckUncertain {
			t.Fatalf("%s => %+v", raw, got)
		}
	}
}

func TestStartPrintHTTPOutcomesAndSingleRequest(t *testing.T) {
	cases := []struct {
		name    string
		handler func(http.ResponseWriter, *http.Request, *int32)
		wantErr bool
		wantAck string
	}{
		{"success", func(w http.ResponseWriter, r *http.Request, n *int32) {
			atomic.AddInt32(n, 1)
			_, _ = w.Write([]byte(`{"func":"startPrint","result":{"RetCode":0,"RetMessage":"Start print done."}}`))
		}, false, StartAckAcknowledged},
		{"nonzero", func(w http.ResponseWriter, r *http.Request, n *int32) {
			atomic.AddInt32(n, 1)
			_, _ = w.Write([]byte(`{"func":"startPrint","result":{"RetCode":1,"RetMessage":"no"}}`))
		}, true, StartAckUncertain},
		{"null-retcode", func(w http.ResponseWriter, r *http.Request, n *int32) {
			atomic.AddInt32(n, 1)
			_, _ = w.Write([]byte(`{"func":"startPrint","result":{"RetCode":null,"RetMessage":"Start print done."}}`))
		}, true, StartAckUncertain},
		{"wrong-func", func(w http.ResponseWriter, r *http.Request, n *int32) {
			atomic.AddInt32(n, 1)
			_, _ = w.Write([]byte(`{"func":"getState","result":{"RetCode":0,"RetMessage":"Start print done."}}`))
		}, true, StartAckUncertain},
		{"malformed", func(w http.ResponseWriter, r *http.Request, n *int32) {
			atomic.AddInt32(n, 1)
			_, _ = w.Write([]byte(`{`))
		}, true, StartAckUncertain},
		{"redirect", func(w http.ResponseWriter, r *http.Request, n *int32) {
			atomic.AddInt32(n, 1)
			http.Redirect(w, r, "/api/startPrint?Name=a.xcode", http.StatusFound)
		}, true, StartAckUncertain},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var requests int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				tc.handler(w, r, &requests)
			}))
			defer server.Close()
			client, err := newTestClient(server)
			if err != nil {
				t.Fatal(err)
			}
			ex, err := client.StartPrint(context.Background(), "a.xcode")
			if tc.wantErr && err == nil {
				t.Fatal("expected error")
			}
			if !tc.wantErr && err != nil {
				t.Fatal(err)
			}
			if atomic.LoadInt32(&requests) != 1 {
				t.Fatalf("requests %d", requests)
			}
			if tc.wantAck != StartAckUncertain || len(ex.Raw) > 0 {
				if got := ParseStartPrintAck(ex.Raw); tc.name != "redirect" && got.Outcome != tc.wantAck {
					t.Fatalf("ack %+v", got)
				}
			}
		})
	}
}

func TestStartPrintHTTPErrorWithBodyIsNotRejection(t *testing.T) {
	var requests int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&requests, 1)
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = w.Write([]byte(`{"func":"startPrint","result":{"RetCode":1,"RetMessage":"no"}}`))
	}))
	defer server.Close()
	client, err := newTestClient(server)
	if err != nil {
		t.Fatal(err)
	}
	ex, err := client.StartPrint(context.Background(), "a.xcode")
	if err == nil {
		t.Fatal("HTTP error accepted")
	}
	if atomic.LoadInt32(&requests) != 1 {
		t.Fatalf("requests %d", requests)
	}
	if len(ex.Raw) == 0 {
		t.Fatal("expected response bytes")
	}
	if got := ParseStartPrintAck(ex.Raw); got.Outcome == StartAckRejected {
		t.Fatalf("transport body classified as rejection: %+v", got)
	}
	if strings.Contains(err.Error(), "explicitly rejected") {
		t.Fatalf("transport error became rejection: %v", err)
	}
}

func TestStartPrintCancelBeforeAndAfterTransmission(t *testing.T) {
	var requests int32
	started := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&requests, 1)
		close(started)
		time.Sleep(200 * time.Millisecond)
		_, _ = w.Write([]byte(`{"func":"startPrint","result":{"RetCode":0,"RetMessage":"Start print done."}}`))
	}))
	defer server.Close()
	client, err := newTestClient(server)
	if err != nil {
		t.Fatal(err)
	}

	before, cancelBefore := context.WithCancel(context.Background())
	cancelBefore()
	if _, err := client.StartPrint(before, "a.xcode"); err == nil {
		t.Fatal("canceled context accepted")
	}
	if atomic.LoadInt32(&requests) != 0 {
		t.Fatalf("request sent before cancel: %d", requests)
	}

	after, cancelAfter := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		_, err := client.StartPrint(after, "a.xcode")
		done <- err
	}()
	<-started
	cancelAfter()
	if err := <-done; err == nil {
		t.Fatal("cancel after transmission accepted")
	}
	if atomic.LoadInt32(&requests) != 1 {
		t.Fatalf("requests after cancel %d", requests)
	}
}

func TestStartPrintConnectionInterruption(t *testing.T) {
	var requests int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&requests, 1)
		hj, ok := w.(http.Hijacker)
		if !ok {
			t.Fatal("hijack unsupported")
		}
		conn, _, err := hj.Hijack()
		if err != nil {
			t.Fatal(err)
		}
		_, _ = io.WriteString(conn, "HTTP/1.1 200 OK\r\nContent-Length: 80\r\n\r\n{")
		_ = conn.Close()
	}))
	defer server.Close()
	client, err := newTestClient(server)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := client.StartPrint(context.Background(), "a.xcode"); err == nil {
		t.Fatal("interrupted response accepted")
	}
	if atomic.LoadInt32(&requests) != 1 {
		t.Fatalf("requests %d", requests)
	}
}
