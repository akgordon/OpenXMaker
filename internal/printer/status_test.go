package printer

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestNewHostFormats(t *testing.T) {
	cases := []struct {
		host string
		port int
		want string
	}{
		{host: "printer.local", port: 8000, want: "http://printer.local:8000"},
		{host: "10.1.2.3", port: 8000, want: "http://10.1.2.3:8000"},
		{host: "::1", port: 8000, want: "http://[::1]:8000"},
		{host: "[2001:db8::1]", port: 9000, want: "http://[2001:db8::1]:9000"},
	}
	for _, tc := range cases {
		client, err := New(tc.host, tc.port, time.Second)
		if err != nil {
			t.Fatalf("New(%q): %v", tc.host, err)
		}
		if client.BaseURL() != tc.want {
			t.Fatalf("New(%q) base = %s, want %s", tc.host, client.BaseURL(), tc.want)
		}
	}
}

func TestNewRejectsBadHost(t *testing.T) {
	for _, host := range []string{"", " printer.local", "http://printer.local", "printer.local/api", `printer.local\api`, "host:8000"} {
		if _, err := New(host, DefaultPort, time.Second); err == nil {
			t.Fatalf("New(%q) succeeded", host)
		} else if !errors.Is(err, &Error{Kind: KindConfig}) {
			t.Fatalf("New(%q) error = %v, want config", host, err)
		}
	}
}

func TestStatusSuccessPreservesUnknownFields(t *testing.T) {
	stateBody := []byte(`{"func":"getState","result":1,"session":{"id":"abc","n":2},"flag":true}`)
	infoBody := []byte(`{"func":"getPrintInfo","note":[1,{"z":"q"}],"result":{"Model":"JOY","custom":{"a":1,"b":{"c":true}},"list":[1,{"z":2}]}}`)
	client := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/getState":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write(stateBody)
		case "/api/getPrintInfo":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write(infoBody)
		default:
			http.NotFound(w, r)
		}
	})

	report := client.Status(context.Background())
	if report.StateErr != nil || report.InfoErr != nil {
		t.Fatalf("status errors: state=%v info=%v", report.StateErr, report.InfoErr)
	}
	if string(report.State.Raw) != string(stateBody) || string(report.Info.Raw) != string(infoBody) {
		t.Fatal("raw response bodies were not preserved")
	}
	if report.State.Func == nil || *report.State.Func != "getState" || string(report.State.Result) != "1" {
		t.Fatalf("state known fields = func %v result %s", report.State.Func, report.State.Result)
	}
	if !jsonEqual(t, report.State.Extra["session"], []byte(`{"id":"abc","n":2}`)) {
		t.Fatalf("session extra = %s", report.State.Extra["session"])
	}
	if string(report.State.Extra["flag"]) != "true" {
		t.Fatalf("flag extra = %s", report.State.Extra["flag"])
	}
	if _, ok := report.State.Extra["func"]; ok {
		t.Fatal("func was stored as an unknown field")
	}
	if report.Info.Func == nil || *report.Info.Func != "getPrintInfo" {
		t.Fatal("print info func missing")
	}
	if string(report.Info.Known["Model"]) != `"JOY"` {
		t.Fatalf("Model = %s", report.Info.Known["Model"])
	}
	if _, ok := report.Info.Known["System"]; ok {
		t.Fatal("missing System was stored")
	}
	if !jsonEqual(t, report.Info.ResultExtra["custom"], []byte(`{"a":1,"b":{"c":true}}`)) {
		t.Fatalf("custom = %s", report.Info.ResultExtra["custom"])
	}
	var custom struct {
		B struct {
			C bool `json:"c"`
		} `json:"b"`
	}
	if err := json.Unmarshal(report.Info.ResultExtra["custom"], &custom); err != nil || !custom.B.C {
		t.Fatalf("nested custom field: %v %#v", err, custom)
	}
	if !jsonEqual(t, report.Info.ResultExtra["list"], []byte(`[1,{"z":2}]`)) {
		t.Fatalf("list = %s", report.Info.ResultExtra["list"])
	}
	if !jsonEqual(t, report.Info.TopExtra["note"], []byte(`[1,{"z":"q"}]`)) {
		t.Fatalf("top extra = %s", report.Info.TopExtra["note"])
	}
	if report.StateExchange.StatusCode != 200 || report.InfoExchange.StatusCode != 200 {
		t.Fatalf("status codes = %d %d", report.StateExchange.StatusCode, report.InfoExchange.StatusCode)
	}
	if !strings.HasSuffix(report.StateExchange.URL, "/api/getState") || !strings.HasSuffix(report.InfoExchange.URL, "/api/getPrintInfo") {
		t.Fatalf("urls = %s %s", report.StateExchange.URL, report.InfoExchange.URL)
	}
}

func TestPrintInfoMissingFields(t *testing.T) {
	body := []byte(`{"func":"getPrintInfo","result":{"Model":"only"}}`)
	client := testClient(t, jsonHandler(t, "/api/getPrintInfo", body, http.StatusOK))
	info, _, err := client.GetPrintInfo(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(info.Known) != 1 || string(info.Known["Model"]) != `"only"` {
		t.Fatalf("known = %#v", info.Known)
	}
	for _, name := range printInfoFields {
		if name == "Model" {
			continue
		}
		if _, ok := info.Known[name]; ok {
			t.Fatalf("absent field %s was present", name)
		}
	}
}

func TestNon200(t *testing.T) {
	client := testClient(t, jsonHandler(t, "/api/getState", []byte(`{"nope":true}`), http.StatusBadGateway))
	_, ex, err := client.GetState(context.Background())
	if !errors.Is(err, &Error{Kind: KindHTTPStatus, Status: http.StatusBadGateway}) {
		t.Fatalf("error = %v", err)
	}
	if ex.StatusCode != http.StatusBadGateway || string(ex.Raw) != `{"nope":true}` {
		t.Fatalf("exchange = %+v", ex)
	}
}

func TestMalformedJSON(t *testing.T) {
	client := testClient(t, jsonHandler(t, "/api/getState", []byte(`{"func":`), http.StatusOK))
	_, ex, err := client.GetState(context.Background())
	if !errors.Is(err, &Error{Kind: KindJSON}) {
		t.Fatalf("error = %v", err)
	}
	if string(ex.Raw) != `{"func":` {
		t.Fatalf("raw = %s", ex.Raw)
	}
}

func TestPrintInfoResultShape(t *testing.T) {
	client := testClient(t, jsonHandler(t, "/api/getPrintInfo", []byte(`{"func":"getPrintInfo","result":1}`), http.StatusOK))
	_, ex, err := client.GetPrintInfo(context.Background())
	if !errors.Is(err, &Error{Kind: KindShape}) {
		t.Fatalf("error = %v", err)
	}
	var pe *Error
	if !errors.As(err, &pe) || string(pe.Raw) != `{"func":"getPrintInfo","result":1}` {
		t.Fatalf("raw not preserved: %v", err)
	}
	if ex.StatusCode != http.StatusOK {
		t.Fatalf("status = %d", ex.StatusCode)
	}
}

func TestResponseTooLarge(t *testing.T) {
	payload := make([]byte, MaxBody+1)
	for i := range payload {
		payload[i] = 'x'
	}
	client := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write(payload)
	})
	_, _, err := client.GetState(context.Background())
	if !errors.Is(err, &Error{Kind: KindTooLarge}) {
		t.Fatalf("error = %v", err)
	}
}

func TestTimeout(t *testing.T) {
	client := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(200 * time.Millisecond)
		_, _ = w.Write([]byte(`{"func":"getState","result":1}`))
	})
	client.timeout = 30 * time.Millisecond
	_, ex, err := client.GetState(context.Background())
	if !errors.Is(err, &Error{Kind: KindTimeout}) {
		t.Fatalf("error = %v", err)
	}
	if ex.StatusCode != 0 {
		t.Fatalf("status = %d", ex.StatusCode)
	}
}

func TestCanceledContext(t *testing.T) {
	client := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"func":"getState","result":1}`))
	})
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, _, err := client.GetState(ctx)
	if !errors.Is(err, &Error{Kind: KindCanceled}) && !errors.Is(err, context.Canceled) {
		t.Fatalf("error = %v", err)
	}
}

func TestPartialEndpointFailure(t *testing.T) {
	stateBody := []byte(`{"func":"getState","result":1}`)
	client := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/getState":
			_, _ = w.Write(stateBody)
		case "/api/getPrintInfo":
			http.Error(w, "nope", http.StatusInternalServerError)
		default:
			http.NotFound(w, r)
		}
	})
	report := client.Status(context.Background())
	if report.StateErr != nil || report.State == nil || string(report.State.Raw) != string(stateBody) {
		t.Fatalf("successful getState was not returned: %+v %v", report.State, report.StateErr)
	}
	if !errors.Is(report.InfoErr, &Error{Kind: KindHTTPStatus, Status: http.StatusInternalServerError}) {
		t.Fatalf("info error = %v", report.InfoErr)
	}
	if report.Info != nil {
		t.Fatal("failed getPrintInfo was decoded")
	}

	bad := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/getState":
			w.WriteHeader(http.StatusServiceUnavailable)
			_, _ = w.Write([]byte("busy"))
		case "/api/getPrintInfo":
			_, _ = w.Write([]byte(`{"func":"getPrintInfo","result":{"Version":"2.0.1_6.2.6","extraNest":{"k":"v"}}}`))
		default:
			http.NotFound(w, r)
		}
	})
	report = bad.Status(context.Background())
	if report.InfoErr != nil || string(report.Info.Known["Version"]) != `"2.0.1_6.2.6"` {
		t.Fatalf("print info = %+v %v", report.Info, report.InfoErr)
	}
	if !jsonEqual(t, report.Info.ResultExtra["extraNest"], []byte(`{"k":"v"}`)) {
		t.Fatalf("extraNest = %s", report.Info.ResultExtra["extraNest"])
	}
	if !errors.Is(report.StateErr, &Error{Kind: KindHTTPStatus, Status: http.StatusServiceUnavailable}) {
		t.Fatalf("state error = %v", report.StateErr)
	}
}

func testClient(t *testing.T, handler http.HandlerFunc) *Client {
	t.Helper()
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	client, err := NewWithDoer("127.0.0.1", serverPort(t, server), 2*time.Second, server.Client())
	if err != nil {
		t.Fatal(err)
	}
	return client
}

func serverPort(t *testing.T, server *httptest.Server) int {
	t.Helper()
	_, portText, err := net.SplitHostPort(server.Listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	port, err := strconv.Atoi(portText)
	if err != nil {
		t.Fatal(err)
	}
	return port
}

func jsonHandler(t *testing.T, path string, body []byte, status int) http.HandlerFunc {
	t.Helper()
	return func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != path {
			http.NotFound(w, r)
			return
		}
		w.WriteHeader(status)
		_, _ = w.Write(body)
	}
}

func jsonEqual(t *testing.T, got json.RawMessage, want []byte) bool {
	t.Helper()
	return jsonRawEqual(got, want)
}

func jsonRawEqual(got, want []byte) bool {
	var left, right any
	if err := json.Unmarshal(got, &left); err != nil {
		return false
	}
	if err := json.Unmarshal(want, &right); err != nil {
		return false
	}
	lg, err := json.Marshal(left)
	if err != nil {
		return false
	}
	rg, err := json.Marshal(right)
	if err != nil {
		return false
	}
	return string(lg) == string(rg)
}
