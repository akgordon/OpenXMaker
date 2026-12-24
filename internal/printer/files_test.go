package printer

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestListSeparatesInventoryAndStorage(t *testing.T) {
	inventory := []byte(`{"func":"getFileList","result":{"MessageCode":0,"Message":"Printer is ready.","Files":[{"Name":"part.xcode","Size":5,"Width":1,"Depth":2,"Height":3,"Weight":4,"Time":5,"Status":0,"Image":";not-a-real-thumbnail","Video":"part.xcode.avi","VideoSize":9,"Note":{"k":1}}],"ExtraNest":{"a":true}}}`)
	printed := []byte(`{"func":"getPrintedList","result":{"MessageCode":0,"Message":"Printer is ready.","Files":[]}}`)
	rootHTML := mongooseTable(`<tr><td><a href="bin/">bin/</a></td><td name=1>1</td><td name=-1>[DIR]</td></tr>`)
	gcodeHTML := mongooseTable(
		`<tr><td><a href="..">..</a></td><td name=-1></td><td name=-1>[DIR]</td></tr>` +
			`<tr><td><a href="part.xcode">part.xcode</a></td><td name=10>10</td><td name=5>5</td></tr>` +
			`<tr><td><a href="my%20file.xcode">my file.xcode</a></td><td name=10>10</td><td name=4>4</td></tr>` +
			`<tr><td><a href="../secret.xcode">../secret.xcode</a></td><td name=1>1</td><td name=1>1</td></tr>` +
			`<tr><td><a href="notes.txt">notes.txt</a></td><td name=1>1</td><td name=3>3</td></tr>`,
	)
	client := filesClient(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/getFileList":
			_, _ = w.Write(inventory)
		case "/api/getPrintedList":
			_, _ = w.Write(printed)
		case "/":
			_, _ = w.Write([]byte(rootHTML))
		case "/mnt/extsd/xmaker/gcode/":
			_, _ = w.Write([]byte(gcodeHTML))
		default:
			http.NotFound(w, r)
		}
	})
	report := client.List(context.Background())
	if report.InventoryErr != nil || report.PrintedErr != nil {
		t.Fatalf("inventory errors: %v %v", report.InventoryErr, report.PrintedErr)
	}
	if len(report.Directories) != 2 || report.Directories[0].Err != nil || report.Directories[1].Err != nil {
		t.Fatalf("directories: %+v", report.Directories)
	}
	if len(report.Directories[0].Files) != 0 {
		t.Fatalf("root listed non-xcode entries: %+v", report.Directories[0].Files)
	}
	if len(report.Directories[1].Files) != 2 {
		t.Fatalf("gcode files: %+v", report.Directories[1].Files)
	}
	if report.Directories[1].Files[1].Name != "my file.xcode" || report.Directories[1].Files[1].Size != 4 {
		t.Fatalf("encoded name: %+v", report.Directories[1].Files[1])
	}
	file := report.Inventory.Files[0]
	if !file.HasImage || file.Size == nil || *file.Size != 5 || file.Status == nil || *file.Status != 0 {
		t.Fatalf("record = %+v", file)
	}
	if string(file.Extra["Note"]) == "" || !jsonRawEqual(report.Inventory.ResultExtra["ExtraNest"], []byte(`{"a":true}`)) {
		t.Fatalf("unknown fields dropped: %+v", file.Extra)
	}
	if string(report.Inventory.Raw) != string(inventory) {
		t.Fatal("raw inventory was not preserved")
	}
	storage := strings.Join(report.Discrepancies, "\n")
	history := strings.Join(report.History, "\n")
	if strings.Contains(storage, "printed history") {
		t.Fatalf("history note was stored as a discrepancy:\n%s", storage)
	}
	if !strings.Contains(history, "part.xcode: in inventory, not in printed history") {
		t.Fatalf("history = %s", history)
	}
	if !strings.Contains(storage, "my file.xcode: in physical directory, not in inventory") {
		t.Fatalf("storage = %s", storage)
	}
	if got := notesFor("part.xcode", report.Discrepancies); len(got) != 0 {
		t.Fatalf("unrelated storage notes for part.xcode: %v", got)
	}
	if got := notesFor("part.xcode", report.History); len(got) != 1 {
		t.Fatalf("history for part.xcode = %v", got)
	}
}

func TestEmptyPrintDirectory(t *testing.T) {
	html := mongooseTable(`<tr><td><a href="..">..</a></td><td name=-1></td><td name=-1>[DIR]</td></tr>`)
	client := filesClient(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/getFileList", "/api/getPrintedList":
			_, _ = w.Write([]byte(`{"func":"getFileList","result":{"MessageCode":0,"Message":"Printer is ready.","Files":[]}}`))
		case "/mnt/extsd/xmaker/gcode/":
			_, _ = w.Write([]byte(html))
		case "/":
			_, _ = w.Write([]byte(html))
		default:
			http.NotFound(w, r)
		}
	})
	report := client.List(context.Background())
	if report.Directories[1].Err != nil || len(report.Directories[1].Files) != 0 {
		t.Fatalf("empty directory: %+v", report.Directories[1])
	}
}

func TestRedirectRejected(t *testing.T) {
	client := filesClient(t, func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/elsewhere", http.StatusFound)
	})
	report := client.List(context.Background())
	if report.InventoryErr == nil || !errors.Is(report.InventoryErr, &Error{Kind: KindHTTPStatus, Status: http.StatusFound}) {
		t.Fatalf("inventory error = %v", report.InventoryErr)
	}
}

func TestDownloadHashLengthAndOverwrite(t *testing.T) {
	body := []byte("hello")
	sum := sha256.Sum256(body)
	client := fileFixture(t, body, 0, true)
	dir := t.TempDir()
	dest := filepath.Join(dir, "part.xcode")
	result, err := client.Download(context.Background(), "", "part.xcode", dest, false)
	if err != nil {
		t.Fatal(err)
	}
	if result.Bytes != int64(len(body)) || result.SHA256 != hex.EncodeToString(sum[:]) {
		t.Fatalf("result = %+v", result)
	}
	got, err := os.ReadFile(dest)
	if err != nil || string(got) != string(body) {
		t.Fatalf("file = %q %v", got, err)
	}
	if matches, _ := filepath.Glob(filepath.Join(dir, ".openxmaker-*")); len(matches) != 0 {
		t.Fatalf("temp left behind: %v", matches)
	}
	if _, err := client.Download(context.Background(), "", "part.xcode", dest, false); !errors.Is(err, &Error{Kind: KindLocal}) {
		t.Fatalf("overwrite error = %v", err)
	}
	still, _ := os.ReadFile(dest)
	if string(still) != string(body) {
		t.Fatalf("existing file changed: %q", still)
	}
	result, err = client.Download(context.Background(), "", "part.xcode", dest, true)
	if err != nil || result.Bytes != 5 {
		t.Fatalf("overwrite result = %+v %v", result, err)
	}
}

func TestDownloadRejectsLengthMismatchAndCancel(t *testing.T) {
	client := fileFixture(t, []byte("hello"), 99, true)
	dir := t.TempDir()
	_, err := client.Download(context.Background(), "gcode", "part.xcode", filepath.Join(dir, "part.xcode"), false)
	if err == nil || !strings.Contains(err.Error(), "Content-Length") {
		t.Fatalf("error = %v", err)
	}
	if matches, _ := filepath.Glob(filepath.Join(dir, ".openxmaker-*")); len(matches) != 0 {
		t.Fatalf("temp left behind: %v", matches)
	}

	started := make(chan struct{})
	release := make(chan struct{})
	slow := filesClient(t, func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, ".xcode") && !strings.HasSuffix(r.URL.Path, "/") {
			close(started)
			<-release
			_, _ = w.Write([]byte("hello"))
			return
		}
		fileHandler([]byte("hello"), 0, true)(w, r)
	})
	ctx, cancel := context.WithCancel(context.Background())
	errc := make(chan error, 1)
	go func() {
		_, err := slow.Download(ctx, "gcode", "part.xcode", filepath.Join(dir, "slow.xcode"), false)
		errc <- err
	}()
	<-started
	cancel()
	select {
	case err := <-errc:
		if !errors.Is(err, &Error{Kind: KindCanceled}) && !errors.Is(err, context.Canceled) {
			t.Fatalf("cancel error = %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("download did not return")
	}
	close(release)
}

func TestDownloadWhenDestinationAppears(t *testing.T) {
	started := make(chan struct{})
	release := make(chan struct{})
	body := []byte("hello")
	client := filesClient(t, func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "part.xcode") && !strings.HasSuffix(r.URL.Path, "/") {
			w.WriteHeader(http.StatusOK)
			close(started)
			<-release
			_, _ = w.Write(body)
			return
		}
		fileHandler(body, 0, true)(w, r)
	})
	dir := t.TempDir()
	dest := filepath.Join(dir, "part.xcode")
	errc := make(chan error, 1)
	go func() {
		_, err := client.Download(context.Background(), "gcode", "part.xcode", dest, false)
		errc <- err
	}()
	<-started
	if err := os.WriteFile(dest, []byte("keep"), 0o600); err != nil {
		t.Fatal(err)
	}
	close(release)
	select {
	case err := <-errc:
		if !errors.Is(err, &Error{Kind: KindLocal}) {
			t.Fatalf("error = %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("download did not return")
	}
	got, _ := os.ReadFile(dest)
	if string(got) != "keep" {
		t.Fatalf("destination changed: %q", got)
	}
}

func TestDownloadProceedsWhenInventoryFails(t *testing.T) {
	body := []byte("hello")
	client := filesClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/getFileList" || r.URL.Path == "/api/getPrintedList" {
			http.Error(w, "no", http.StatusInternalServerError)
			return
		}
		fileHandler(body, 0, true)(w, r)
	})
	dir := t.TempDir()
	result, err := client.Download(context.Background(), "", "part.xcode", filepath.Join(dir, "out.xcode"), false)
	if err != nil {
		t.Fatal(err)
	}
	if result.InventoryErr == nil || result.Bytes != 5 {
		t.Fatalf("result = %+v", result)
	}
}

func TestBothRootsRequireSelection(t *testing.T) {
	body := []byte("hello")
	client := filesClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/" || r.URL.Path == "/mnt/extsd/xmaker/gcode/" {
			_, _ = w.Write([]byte(mongooseTable(`<tr><td><a href="part.xcode">part.xcode</a></td><td name=1>1</td><td name=5>5</td></tr>`)))
			return
		}
		fileHandler(body, 0, false)(w, r)
	})
	_, err := client.Download(context.Background(), "", "part.xcode", filepath.Join(t.TempDir(), "part.xcode"), false)
	if err == nil || !strings.Contains(err.Error(), "--root") {
		t.Fatalf("error = %v", err)
	}
}

func TestRejectReservedName(t *testing.T) {
	client := fileFixture(t, []byte("hello"), 0, true)
	_, err := client.Download(context.Background(), "gcode", "CON.xcode", filepath.Join(t.TempDir(), "CON.xcode"), false)
	if err == nil {
		t.Fatal("reserved name was accepted")
	}
}

func filesClient(t *testing.T, handler http.HandlerFunc) *FilesClient {
	t.Helper()
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	_, portText, err := net.SplitHostPort(server.Listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	port, err := strconv.Atoi(portText)
	if err != nil {
		t.Fatal(err)
	}
	client, err := NewFiles("127.0.0.1", port, port, 2*time.Second, DefaultInventoryLimit, DefaultDownloadLimit)
	if err != nil {
		t.Fatal(err)
	}
	return client
}

func fileFixture(t *testing.T, body []byte, contentLength int, gcodeOnly bool) *FilesClient {
	t.Helper()
	return filesClient(t, fileHandler(body, contentLength, gcodeOnly))
}

func fileHandler(body []byte, contentLength int, gcodeOnly bool) http.HandlerFunc {
	row := `<tr><td><a href="part.xcode">part.xcode</a></td><td name=1>1</td><td name=5>5</td></tr>`
	return func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/getFileList":
			_, _ = w.Write([]byte(`{"func":"getFileList","result":{"MessageCode":0,"Message":"ready","Files":[{"Name":"part.xcode","Size":5,"Status":1}]}}`))
		case "/api/getPrintedList":
			_, _ = w.Write([]byte(`{"func":"getPrintedList","result":{"MessageCode":0,"Message":"ready","Files":[{"Name":"part.xcode","Size":5,"Status":1}]}}`))
		case "/":
			if gcodeOnly {
				_, _ = w.Write([]byte(mongooseTable(`<tr><td><a href="bin/">bin/</a></td><td name=1>1</td><td name=-1>[DIR]</td></tr>`)))
				return
			}
			_, _ = w.Write([]byte(mongooseTable(row)))
		case "/mnt/extsd/xmaker/gcode/":
			_, _ = w.Write([]byte(mongooseTable(row)))
		case "/mnt/extsd/xmaker/gcode/part.xcode":
			if contentLength > 0 {
				w.Header().Set("Content-Length", strconv.Itoa(contentLength))
			}
			_, _ = w.Write(body)
		default:
			http.NotFound(w, r)
		}
	}
}

func mongooseTable(rows string) string {
	return `<!DOCTYPE html><html><body><table><tbody id="tb">` + rows + `</tbody></table><address>Mongoose v.7.11</address></body></html>`
}
