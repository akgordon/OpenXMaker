package main

import (
	"bytes"
	"context"
	"os"
	"strings"
	"testing"
	"time"

	"openxmaker/internal/printer"
)

func TestTranslatedUploadProductionAndUIPaths(t *testing.T) {
	cube := convertPublicValidBar(t)
	path := writeTempXcode(t, "cube.xcode", cube)
	listed := false
	prevList, prevDial := uploadList, uploadDial
	uploadList = func(context.Context, string, int, int, time.Duration) ([]string, error) {
		listed = true
		t.Fatal("unexpected printer list request")
		return nil, nil
	}
	uploadDial = func(context.Context, string, int, time.Duration) (printer.TextSocket, error) {
		t.Fatal("unexpected printer connection")
		return nil, os.ErrClosed
	}
	t.Cleanup(func() {
		uploadList, uploadDial = prevList, prevDial
	})
	var stdout, stderr bytes.Buffer
	code := run([]string{"upload", "send", "--host", "printer.local", "--file", path, "--name", "cube.xcode", "--translated-gcode"}, &stdout, &stderr)
	if code != 2 || listed || strings.Contains(stdout.String(), "stored") {
		t.Fatalf("unapproved translated send exit %d listed %v\n%s\n%s", code, listed, stdout.String(), stderr.String())
	}

	stored, err := sendApprovedUpload(context.Background(), "printer.local", path, "cube.xcode")
	if stored != "" || err == nil || !strings.Contains(err.Error(), "not ready to store") || listed {
		t.Fatalf("ui translated upload %q %v listed %v", stored, err, listed)
	}

	native := writeTempXcode(t, "native.xcode", []byte(";Generated with X-MAKER Slicer.\n;End of header\nW0 X1\nK1 X1 E1\n"))
	stdout.Reset()
	stderr.Reset()
	code = run([]string{"upload", "plan", "--file", native, "--name", "native.xcode"}, &stdout, &stderr)
	if code != 0 || !strings.Contains(stdout.String(), "init: fileUpload,-1,0") {
		t.Fatalf("native plan exit %d\n%s\n%s", code, stdout.String(), stderr.String())
	}
	stdout.Reset()
	stderr.Reset()
	code = run([]string{"upload", "plan", "--file", path, "--name", "cube.xcode", "--translated-gcode"}, &stdout, &stderr)
	if code != 0 || !strings.Contains(stdout.String(), "size: 2159") {
		t.Fatalf("translated plan exit %d\n%s\n%s", code, stdout.String(), stderr.String())
	}
}
