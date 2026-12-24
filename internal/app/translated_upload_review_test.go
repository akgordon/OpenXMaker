package app

import (
	"bytes"
	"context"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"openxmaker/internal/printer"
)

func TestTranslatedUploadStrictReadinessParsing(t *testing.T) {
	cube := convertPublicValidBar(t)
	path := writeTempXcode(t, "cube.xcode", cube)

	validAbsent := newTranslatedUploadMock(cube, 4096)
	validAbsent.info = []byte(`{"func":"getPrintInfo","result":{"Status":1,"Print_Status":1,"Message":"Printer is ready."}}`)
	if result := ExecuteTranslatedUpload(context.Background(), validAbsent.deps(t), path, "cube.xcode", true, 4096); result.Outcome != TranslatedUploadStoredVerified {
		t.Fatalf("absent RecoveryPrint %+v", result)
	}
	validSpace := newTranslatedUploadMock(cube, 4096)
	validSpace.state = []byte("{\"func\":\"getState\",\"result\":1}  \n")
	validSpace.info = []byte("{\"func\":\"getPrintInfo\",\"result\":{\"Status\":1,\"Print_Status\":1}}\t")
	if result := ExecuteTranslatedUpload(context.Background(), validSpace.deps(t), path, "cube.xcode", true, 4096); result.Outcome != TranslatedUploadStoredVerified {
		t.Fatalf("trailing whitespace %+v", result)
	}

	rejects := []struct {
		name  string
		state string
		info  string
	}{
		{"null-result", `{"func":"getState","result":null}`, `{"func":"getPrintInfo","result":{"Status":1,"Print_Status":1}}`},
		{"null-status", `{"func":"getState","result":1}`, `{"func":"getPrintInfo","result":{"Status":null,"Print_Status":1}}`},
		{"null-print-status", `{"func":"getState","result":1}`, `{"func":"getPrintInfo","result":{"Status":1,"Print_Status":null}}`},
		{"null-recovery", `{"func":"getState","result":1}`, `{"func":"getPrintInfo","result":{"Status":1,"Print_Status":1,"RecoveryPrint":null}}`},
		{"duplicate-result", `{"func":"getState","result":1,"result":1}`, `{"func":"getPrintInfo","result":{"Status":1,"Print_Status":1}}`},
		{"duplicate-status", `{"func":"getState","result":1}`, `{"func":"getPrintInfo","result":{"Status":1,"Status":1,"Print_Status":1}}`},
		{"conflicting-result", `{"func":"getState","result":1,"Result":2}`, `{"func":"getPrintInfo","result":{"Status":1,"Print_Status":1}}`},
		{"case-result", `{"func":"getState","Result":1}`, `{"func":"getPrintInfo","result":{"Status":1,"Print_Status":1}}`},
		{"wrong-state-func", `{"func":"getPrintInfo","result":1}`, `{"func":"getPrintInfo","result":{"Status":1,"Print_Status":1}}`},
		{"wrong-info-func", `{"func":"getState","result":1}`, `{"func":"getState","result":{"Status":1,"Print_Status":1}}`},
		{"string-result", `{"func":"getState","result":"1"}`, `{"func":"getPrintInfo","result":{"Status":1,"Print_Status":1}}`},
		{"float-status", `{"func":"getState","result":1}`, `{"func":"getPrintInfo","result":{"Status":1.0,"Print_Status":1}}`},
		{"bool-recovery", `{"func":"getState","result":1}`, `{"func":"getPrintInfo","result":{"Status":1,"Print_Status":1,"RecoveryPrint":0}}`},
		{"missing-result", `{"func":"getState"}`, `{"func":"getPrintInfo","result":{"Status":1,"Print_Status":1}}`},
		{"missing-status", `{"func":"getState","result":1}`, `{"func":"getPrintInfo","result":{"Print_Status":1}}`},
		{"malformed-state", `{`, `{"func":"getPrintInfo","result":{"Status":1,"Print_Status":1}}`},
		{"malformed-info", `{"func":"getState","result":1}`, `{"func":"getPrintInfo","result":[]}`},
		{"null-info-result", `{"func":"getState","result":1}`, `{"func":"getPrintInfo","result":null}`},
		{"trailing-value", `{"func":"getState","result":1}{"extra":true}`, `{"func":"getPrintInfo","result":{"Status":1,"Print_Status":1}}`},
		{"trailing-delimiter", `{"func":"getState","result":1}}`, `{"func":"getPrintInfo","result":{"Status":1,"Print_Status":1}}`},
		{"trailing-text", `{"func":"getState","result":1} ready`, `{"func":"getPrintInfo","result":{"Status":1,"Print_Status":1}}`},
		{"trailing-malformed", `{"func":"getState","result":1}{`, `{"func":"getPrintInfo","result":{"Status":1,"Print_Status":1}}`},
		{"info-trailing-value", `{"func":"getState","result":1}`, `{"func":"getPrintInfo","result":{"Status":1,"Print_Status":1}}[]`},
		{"large-result", `{"func":"getState","result":4294967297}`, `{"func":"getPrintInfo","result":{"Status":1,"Print_Status":1}}`},
		{"large-status", `{"func":"getState","result":1}`, `{"func":"getPrintInfo","result":{"Status":4294967297,"Print_Status":1}}`},
		{"large-print-status", `{"func":"getState","result":1}`, `{"func":"getPrintInfo","result":{"Status":1,"Print_Status":4294967297}}`},
	}
	for _, tc := range rejects {
		t.Run(tc.name, func(t *testing.T) {
			mock := newTranslatedUploadMock(cube, 4096)
			mock.state = []byte(tc.state)
			mock.info = []byte(tc.info)
			result := ExecuteTranslatedUpload(context.Background(), mock.deps(t), path, "cube.xcode", true, 4096)
			if result.Outcome != TranslatedUploadNotAttempted || mock.uploadCalls != 0 || mock.dialCalls != 0 {
				t.Fatalf("%s %+v uploads %d dials %d", tc.name, result, mock.uploadCalls, mock.dialCalls)
			}
			if mock.sock != nil && len(mock.sock.writes) != 0 {
				t.Fatalf("%s wrote %d", tc.name, len(mock.sock.writes))
			}
		})
	}
}

func TestTranslatedJSONParserEndOfInputAndInt64(t *testing.T) {
	if _, err := strictJSONObject([]byte("{\"func\":\"getState\",\"result\":1} \n")); err != nil {
		t.Fatalf("trailing whitespace rejected: %v", err)
	}
	for _, raw := range []string{
		`{"func":"getState","result":1}{"extra":true}`,
		`{"func":"getState","result":1}}`,
		`{"func":"getState","result":1} ready`,
		`{"func":"getState","result":1}{`,
	} {
		if _, err := strictJSONObject([]byte(raw)); err == nil {
			t.Fatalf("accepted trailing data %q", raw)
		}
	}
	got, err := parseJSONInt([]byte("4294967297"), "result")
	if err != nil || got != 4294967297 {
		t.Fatalf("large integer %d %v", got, err)
	}
	if got == 1 {
		t.Fatal("large integer narrowed to status 1")
	}
}

func TestTranslatedUploadNegotiatedChunkSizes(t *testing.T) {
	cube := convertPublicValidBar(t)
	path := writeTempXcode(t, "cube.xcode", cube)

	larger := newTranslatedUploadMock(cube, 1048576)
	result := ExecuteTranslatedUpload(context.Background(), larger.deps(t), path, "cube.xcode", true, 4096)
	if result.Outcome != TranslatedUploadStoredVerified {
		t.Fatalf("larger negotiated %+v", result)
	}
	if result.NegotiatedMaxLen != 1048576 || len(result.NegotiatedChunks) != 1 || result.NegotiatedChunks[0] != int64(len(cube)) {
		t.Fatalf("negotiated %+v", result)
	}
	assertTranslatedChunks(t, larger.sock.writes, "cube.xcode", cube, 1048576)
	assertConcatenatedPayload(t, larger.sock.writes, cube)

	smaller := newTranslatedUploadMock(cube, 4096)
	result = ExecuteTranslatedUpload(context.Background(), smaller.deps(t), path, "cube.xcode", true, 1048576)
	if result.Outcome != TranslatedUploadStoredVerified {
		t.Fatalf("smaller negotiated %+v", result)
	}
	wantChunks := (len(cube) + 4095) / 4096
	if result.NegotiatedMaxLen != 4096 || len(result.NegotiatedChunks) != wantChunks {
		t.Fatalf("negotiated %+v", result)
	}
	assertTranslatedChunks(t, smaller.sock.writes, "cube.xcode", cube, 4096)
	assertConcatenatedPayload(t, smaller.sock.writes, cube)
}

func TestTranslatedUploadRejectsInvalidNegotiation(t *testing.T) {
	cube := convertPublicValidBar(t)
	path := writeTempXcode(t, "cube.xcode", cube)
	cases := []struct {
		name string
		ack  string
	}{
		{"zero-maxlen", `{"func":"fileUpload","seq":-2,"totalSeq":1,"maxLen":0,"result":0}`},
		{"huge-maxlen", `{"func":"fileUpload","seq":-2,"totalSeq":1,"maxLen":1048577,"result":0}`},
		{"wrong-totalseq", `{"func":"fileUpload","seq":-2,"totalSeq":25,"maxLen":4096,"result":0}`},
		{"missing-maxlen", `{"func":"fileUpload","seq":-2,"totalSeq":25,"result":0}`},
		{"negative-totalseq", `{"func":"fileUpload","seq":-2,"totalSeq":-1,"maxLen":4096,"result":0}`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			mock := newTranslatedUploadMock(cube, 4096)
			mock.sock.reads[1] = []byte(tc.ack)
			result := ExecuteTranslatedUpload(context.Background(), mock.deps(t), path, "cube.xcode", true, 4096)
			if result.Outcome != TranslatedUploadUncertain || mock.uploadCalls != 1 {
				t.Fatalf("%s %+v", tc.name, result)
			}
			if len(mock.sock.writes) != 2 {
				t.Fatalf("%s sent payload chunks: writes %d", tc.name, len(mock.sock.writes))
			}
			if mock.sock.closed != 1 {
				t.Fatalf("%s closed %d", tc.name, mock.sock.closed)
			}
			if mock.dialCalls != 1 {
				t.Fatalf("%s retried dial %d", tc.name, mock.dialCalls)
			}
		})
	}
}

func TestTranslatedUploadHTTPDownloadAdapter(t *testing.T) {
	root := isolateTranslatedTempDir(t)
	cube := convertPublicValidBar(t)
	sum := PayloadSHA256(cube)

	ok := newTranslatedHTTPFixture(t, cube, cube, int64(len(cube)))
	body, err := downloadStoredTranslatedFile(context.Background(), ok.client(t, int64(len(cube))), "cube.xcode", int64(len(cube)), sum)
	if err != nil || !bytes.Equal(body, cube) {
		t.Fatalf("download %v", err)
	}
	if ok.requested != "/mnt/extsd/xmaker/gcode/cube.xcode" {
		t.Fatalf("requested %q", ok.requested)
	}
	if leftovers := tempTranslatedDownloads(t, root); leftovers != 0 {
		t.Fatalf("temp leftovers %d", leftovers)
	}

	trunc := newTranslatedHTTPFixture(t, cube, cube[:len(cube)/2], int64(len(cube)/2))
	if _, err := downloadStoredTranslatedFile(context.Background(), trunc.client(t, int64(len(cube))), "cube.xcode", int64(len(cube)), sum); err == nil {
		t.Fatal("truncated download accepted")
	}

	overBody := append(append([]byte(nil), cube...), 'x', 'y')
	over := newTranslatedHTTPFixture(t, cube, overBody, int64(len(overBody)))
	if _, err := downloadStoredTranslatedFile(context.Background(), over.client(t, int64(len(cube))), "cube.xcode", int64(len(cube)), sum); err == nil {
		t.Fatal("oversized download accepted")
	}

	changed := append([]byte(nil), cube...)
	changed[len(changed)-3] ^= 0xff
	same := newTranslatedHTTPFixture(t, cube, changed, int64(len(changed)))
	if _, err := downloadStoredTranslatedFile(context.Background(), same.client(t, int64(len(cube))), "cube.xcode", int64(len(cube)), sum); err == nil {
		t.Fatal("same-size modified download accepted")
	}

	other := newTranslatedHTTPFixture(t, cube, cube, int64(len(cube)))
	other.fileName = "other.xcode"
	if _, err := downloadStoredTranslatedFile(context.Background(), other.client(t, int64(len(cube))), "cube.xcode", int64(len(cube)), sum); err == nil {
		t.Fatal("substituted filename accepted")
	}

	redirect := newTranslatedHTTPFixture(t, cube, cube, int64(len(cube)))
	redirect.redirect = true
	if _, err := downloadStoredTranslatedFile(context.Background(), redirect.client(t, int64(len(cube))), "cube.xcode", int64(len(cube)), sum); err == nil {
		t.Fatal("redirect accepted")
	}
	if leftovers := tempTranslatedDownloads(t, root); leftovers != 0 {
		t.Fatalf("temp leftovers after failures %d", leftovers)
	}
}

func TestTranslatedUploadPostStatusClassification(t *testing.T) {
	cube := convertPublicValidBar(t)
	path := writeTempXcode(t, "cube.xcode", cube)

	ready := newTranslatedUploadMock(cube, 4096)
	result := ExecuteTranslatedUpload(context.Background(), ready.deps(t), path, "cube.xcode", true, 4096)
	if result.Outcome != TranslatedUploadStoredVerified || result.PostStatus != translatedPostReady || result.Status5 {
		t.Fatalf("ready %+v", result)
	}

	status5 := newTranslatedUploadMock(cube, 4096)
	status5.postState = []byte(`{"func":"getState","result":5}`)
	status5.postInfo = []byte(`{"func":"getPrintInfo","result":{"Status":5`)
	result = ExecuteTranslatedUpload(context.Background(), status5.deps(t), path, "cube.xcode", true, 4096)
	if !result.Verified || !result.Status5 || result.PostStatus != translatedPostStatus5 {
		t.Fatalf("status 5 malformed secondary %+v", result)
	}

	status5b := newTranslatedUploadMock(cube, 4096)
	status5b.postState = []byte(`{"func":"getState","result":1}`)
	status5b.postInfo = []byte(`{"func":"getPrintInfo","result":{"Status":5}}`)
	result = ExecuteTranslatedUpload(context.Background(), status5b.deps(t), path, "cube.xcode", true, 4096)
	if !result.Verified || !result.Status5 || result.PostStatus != translatedPostStatus5 {
		t.Fatalf("status 5 incomplete secondary %+v", result)
	}

	busy := newTranslatedUploadMock(cube, 4096)
	busy.postState = []byte(`{"func":"getState","result":2}`)
	busy.postInfo = []byte(`{"func":"getPrintInfo","result":{"Status":2,"Print_Status":2,"RecoveryPrint":false}}`)
	result = ExecuteTranslatedUpload(context.Background(), busy.deps(t), path, "cube.xcode", true, 4096)
	if !result.Verified || result.Status5 || result.PostStatus != translatedPostNonReady {
		t.Fatalf("non-ready %+v", result)
	}

	malformed := newTranslatedUploadMock(cube, 4096)
	malformed.postState = []byte(`{"func":"getState","result":null}`)
	malformed.postInfo = []byte(`{"func":"getPrintInfo","result":{"Status":1,"Print_Status":1}}`)
	result = ExecuteTranslatedUpload(context.Background(), malformed.deps(t), path, "cube.xcode", true, 4096)
	if !result.Verified || result.Status5 || result.PostStatus != translatedPostUnknown {
		t.Fatalf("malformed %+v", result)
	}

	failed := newTranslatedUploadMock(cube, 4096)
	failed.postStatusErr = fmt.Errorf("status request failed")
	result = ExecuteTranslatedUpload(context.Background(), failed.deps(t), path, "cube.xcode", true, 4096)
	if !result.Verified || result.Status5 || result.PostStatus != translatedPostRequestFailed {
		t.Fatalf("request failure %+v", result)
	}
}

func TestTranslatedUploadClosesSocketOnCancel(t *testing.T) {
	cube := convertPublicValidBar(t)
	path := writeTempXcode(t, "cube.xcode", cube)
	mock := newTranslatedUploadMock(cube, 4096)
	ctx, cancel := context.WithCancel(context.Background())
	deps := mock.deps(t)
	origDial := deps.Dial
	deps.Dial = func(call context.Context) (printer.TextSocket, error) {
		conn, err := origDial(call)
		cancel()
		return conn, err
	}
	result := ExecuteTranslatedUpload(ctx, deps, path, "cube.xcode", true, 4096)
	if result.Outcome != TranslatedUploadUncertain {
		t.Fatalf("%+v", result)
	}
	if len(mock.sock.writes) != 0 {
		t.Fatalf("canceled upload wrote %d", len(mock.sock.writes))
	}
	if mock.sock.closed != 1 {
		t.Fatalf("closed %d", mock.sock.closed)
	}
}

func assertConcatenatedPayload(t *testing.T, writes [][]byte, payload []byte) {
	t.Helper()
	var got []byte
	for _, write := range writes[2:] {
		_, chunk, err := printer.SplitChunkMessage(write)
		if err != nil {
			t.Fatal(err)
		}
		got = append(got, chunk...)
	}
	if !bytes.Equal(got, payload) || int64(len(got)) != int64(len(payload)) || PayloadSHA256(got) != PayloadSHA256(payload) {
		t.Fatalf("concatenated size %d hash %s", len(got), PayloadSHA256(got))
	}
}

type translatedHTTPFixture struct {
	listing   []byte
	body      []byte
	listSize  int64
	fileName  string
	redirect  bool
	requested string
	server    *httptest.Server
}

func newTranslatedHTTPFixture(t *testing.T, listing, body []byte, listSize int64) *translatedHTTPFixture {
	t.Helper()
	f := &translatedHTTPFixture{listing: listing, body: body, listSize: listSize, fileName: "cube.xcode"}
	f.server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/getFileList":
			_, _ = w.Write([]byte(`{"func":"getFileList","result":{"MessageCode":0,"Message":"ready","Files":[{"Name":"cube.xcode","Size":1,"Status":0}]}}`))
		case "/api/getPrintedList":
			_, _ = w.Write([]byte(`{"func":"getPrintedList","result":{"MessageCode":0,"Message":"ready","Files":[]}}`))
		case "/":
			_, _ = w.Write([]byte(translatedMongooseTable(`<tr><td><a href="bin/">bin/</a></td><td name=1>1</td><td name=-1>[DIR]</td></tr>`)))
		case "/mnt/extsd/xmaker/gcode/":
			row := fmt.Sprintf(`<tr><td><a href="%s">%s</a></td><td name=1>1</td><td name=%d>%d</td></tr>`, f.fileName, f.fileName, f.listSize, f.listSize)
			_, _ = w.Write([]byte(translatedMongooseTable(row)))
		case "/mnt/extsd/xmaker/gcode/" + f.fileName:
			f.requested = r.URL.Path
			if f.redirect {
				http.Redirect(w, r, "/elsewhere", http.StatusFound)
				return
			}
			_, _ = w.Write(f.body)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(f.server.Close)
	return f
}

func (f *translatedHTTPFixture) client(t *testing.T, expectedSize int64) *printer.FilesClient {
	t.Helper()
	_, portText, err := net.SplitHostPort(f.server.Listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	port, err := strconv.Atoi(portText)
	if err != nil {
		t.Fatal(err)
	}
	client, err := NewTranslatedDownloadClient("127.0.0.1", port, port, 2*time.Second, expectedSize)
	if err != nil {
		t.Fatal(err)
	}
	return client
}

func translatedMongooseTable(rows string) string {
	return `<!DOCTYPE html><html><body><table><tbody id="tb">` + rows + `</tbody></table><address>Mongoose v.7.11</address></body></html>`
}

func isolateTranslatedTempDir(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	t.Setenv("TMP", root)
	t.Setenv("TEMP", root)
	t.Setenv("TMPDIR", root)
	got := filepath.Clean(os.TempDir())
	want := filepath.Clean(root)
	if got != want && !strings.EqualFold(got, want) {
		t.Fatalf("os.TempDir() = %q, want dedicated root %q", os.TempDir(), root)
	}
	return root
}

func tempTranslatedDownloads(t *testing.T, root string) int {
	t.Helper()
	entries, err := os.ReadDir(root)
	if err != nil {
		t.Fatal(err)
	}
	n := 0
	for _, entry := range entries {
		if strings.HasPrefix(entry.Name(), "openxmaker-translated-") {
			n++
		}
	}
	return n
}
