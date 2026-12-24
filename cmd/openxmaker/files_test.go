package main

import (
	"bytes"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestFilesListHidesThumbnail(t *testing.T) {
	body := `{"func":"getFileList","result":{"MessageCode":0,"Message":"ready","Files":[{"Name":"part.xcode","Size":5,"Status":1,"Image":";secret-thumbnail"}]}}`
	html := `<!DOCTYPE html><html><body><table><tbody><tr><td><a href="part.xcode">part.xcode</a></td><td name=1>1</td><td name=5>5</td></tr></tbody></table></body></html>`
	empty := `<!DOCTYPE html><html><body><table><tbody><tr><td><a href="..">..</a></td><td name=-1></td><td name=-1>[DIR]</td></tr></tbody></table></body></html>`
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/getFileList":
			_, _ = w.Write([]byte(body))
		case "/api/getPrintedList":
			_, _ = w.Write([]byte(`{"func":"getPrintedList","result":{"MessageCode":0,"Message":"ready","Files":[]}}`))
		case "/":
			_, _ = w.Write([]byte(empty))
		case "/mnt/extsd/xmaker/gcode/":
			_, _ = w.Write([]byte(html))
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(server.Close)
	_, port, err := net.SplitHostPort(server.Listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	args := []string{"files", "list", "--host", "127.0.0.1", "--api-port", port, "--file-port", port, "--timeout", "2s"}
	var stdout, stderr bytes.Buffer
	if code := run(args, &stdout, &stderr); code != 0 {
		t.Fatalf("exit = %d\n%s", code, stdout.String())
	}
	if strings.Contains(stdout.String(), "secret-thumbnail") || !strings.Contains(stdout.String(), "image: present") {
		t.Fatalf("human output:\n%s", stdout.String())
	}
	stdout.Reset()
	if code := run(append(args, "--json"), &stdout, &stderr); code != 0 {
		t.Fatalf("json exit = %d\n%s", code, stdout.String())
	}
	if !strings.Contains(stdout.String(), "secret-thumbnail") {
		t.Fatalf("raw JSON dropped the thumbnail:\n%s", stdout.String())
	}
	if strings.Contains(stdout.String(), "elapsed=") {
		t.Fatalf("verbose leaked:\n%s", stdout.String())
	}
}
