package main

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"openxmaker/internal/gcode"
	"openxmaker/internal/printer"
)

func TestUploadPlanCommand(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "sample.xcode")
	body := []byte(";Generated with X-MAKER Slicer.\n;End of header\nW0 X1\nK1 X1 E1\n")
	if err := os.WriteFile(path, body, 0o644); err != nil {
		t.Fatal(err)
	}
	var stdout, stderr bytes.Buffer
	code := run([]string{"upload", "plan", "--file", path, "--name", "a.xcode", "--max-len", "4"}, &stdout, &stderr)
	if code != 0 {
		t.Fatalf("exit %d %s", code, stderr.String())
	}
	text := stdout.String()
	if !strings.Contains(text, "init: fileUpload,-1,0") || !strings.Contains(text, "declare: fileUpload,-2,a.xcode,62,1,1,") || !strings.Contains(text, "chunk 16: 2") {
		t.Fatalf("plan:\n%s", text)
	}
	if strings.Contains(text, "fileUpload,-1,1") {
		t.Fatalf("count 1 was planned:\n%s", text)
	}
}

func TestUploadPlanRefusesExisting(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "sample.xcode")
	if err := os.WriteFile(path, []byte(";Generated with X-MAKER Slicer.\n;End of header\nW0 X1\nK1 X1 E1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	var stdout, stderr bytes.Buffer
	code := run([]string{"upload", "plan", "--file", path, "--name", "a.xcode", "--existing", "a.xcode"}, &stdout, &stderr)
	if code != 1 || !strings.Contains(stderr.String(), "already present") {
		t.Fatalf("exit %d %s", code, stderr.String())
	}
}

func TestUploadPlanRefusesPlainFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "plain.gcode")
	if err := os.WriteFile(path, []byte("G1 X1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	var stdout, stderr bytes.Buffer
	code := run([]string{"upload", "plan", "--file", path, "--name", "a.xcode"}, &stdout, &stderr)
	if code != 2 || strings.Contains(stdout.String(), "fileUpload") || !strings.Contains(stderr.String(), "not ready to store") {
		t.Fatalf("exit %d\n%s\n%s", code, stdout.String(), stderr.String())
	}
}

func TestUploadPlanRefusesNonXcodeName(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "ready.gcode")
	if err := os.WriteFile(path, []byte(";Generated with X-MAKER Slicer.\n;End of header\nW0 X1\nK1 X1 E1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	listed := false
	prev := uploadList
	uploadList = func(context.Context, string, int, int, time.Duration) ([]string, error) {
		listed = true
		return nil, nil
	}
	t.Cleanup(func() { uploadList = prev })
	var stdout, stderr bytes.Buffer
	code := run([]string{"upload", "plan", "--file", path, "--name", "ready.gcode"}, &stdout, &stderr)
	if code != 2 || listed || strings.Contains(stdout.String(), "fileUpload") || !strings.Contains(stderr.String(), "not a .xcode file") {
		t.Fatalf("exit %d listed %v\n%s\n%s", code, listed, stdout.String(), stderr.String())
	}
	code = run([]string{"upload", "send", "--approve", "--host", "printer.local", "--file", path, "--name", "ready.gcode"}, &stdout, &stderr)
	if code != 2 || listed || !strings.Contains(stderr.String(), "not a .xcode file") {
		t.Fatalf("send exit %d listed %v %s", code, listed, stderr.String())
	}
}

func TestUploadRequiresPlan(t *testing.T) {
	var stdout, stderr bytes.Buffer
	if code := run([]string{"upload", "send", "--host", "printer.local"}, &stdout, &stderr); code != 2 || !strings.Contains(stderr.String(), "before another upload") {
		t.Fatalf("exit %d", code)
	}
}

type sendSocket struct {
	writes [][]byte
	reads  [][]byte
	n      int
	closed int
}

func (s *sendSocket) WriteMessage(kind int, data []byte) error {
	s.writes = append(s.writes, append([]byte(nil), data...))
	return nil
}

func (s *sendSocket) ReadMessage() (int, []byte, error) {
	if s.n >= len(s.reads) {
		return 0, nil, os.ErrClosed
	}
	raw := s.reads[s.n]
	s.n++
	return 1, raw, nil
}

func (s *sendSocket) Close() error {
	s.closed++
	return nil
}

func TestUploadSendRequiresApprove(t *testing.T) {
	dialed := false
	prev := uploadDial
	uploadDial = func(context.Context, string, int, time.Duration) (printer.TextSocket, error) {
		dialed = true
		return nil, os.ErrClosed
	}
	t.Cleanup(func() { uploadDial = prev })
	var stdout, stderr bytes.Buffer
	code := run([]string{"upload", "send", "--host", "printer.local", "--file", "a.xcode", "--name", "a.xcode"}, &stdout, &stderr)
	if code != 2 || dialed || !strings.Contains(stderr.String(), "upload was not approved") {
		t.Fatalf("exit %d dialed %v %s", code, dialed, stderr.String())
	}
}

func TestUploadSendRefusesPlainFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "plain.gcode")
	if err := os.WriteFile(path, []byte("G1 X1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	listed := false
	prev := uploadList
	uploadList = func(context.Context, string, int, int, time.Duration) ([]string, error) {
		listed = true
		return nil, nil
	}
	t.Cleanup(func() { uploadList = prev })
	var stdout, stderr bytes.Buffer
	code := run([]string{"upload", "send", "--approve", "--host", "printer.local", "--file", path, "--name", "a.xcode"}, &stdout, &stderr)
	if code != 2 || listed || !strings.Contains(stderr.String(), "not ready to store") {
		t.Fatalf("exit %d listed %v %s", code, listed, stderr.String())
	}
}

func TestUploadSendReportsPowerCycle(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "sample.xcode")
	if err := os.WriteFile(path, []byte(";Generated with X-MAKER Slicer.\n;End of header\nW0 X1\nK1 X1 E1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	sock := &sendSocket{reads: [][]byte{
		[]byte(`{"func":"fileUpload","seq":-1,"result":0}`),
		[]byte(`{"func":"fileUpload","seq":-2,"totalSeq":1,"maxLen":1048576,"result":0}`),
		[]byte(`{"func":"fileUpload","seq":1,"totalSeq":1,"result":0}`),
	}}
	prevList, prevDial, prevState := uploadList, uploadDial, uploadState
	uploadList = func(context.Context, string, int, int, time.Duration) ([]string, error) { return nil, nil }
	uploadDial = func(context.Context, string, int, time.Duration) (printer.TextSocket, error) { return sock, nil }
	uploadState = func(context.Context, string, int, time.Duration) error {
		return printer.UploadState(1, 5, 5)
	}
	t.Cleanup(func() {
		uploadList, uploadDial, uploadState = prevList, prevDial, prevState
	})
	var stdout, stderr bytes.Buffer
	code := run([]string{"upload", "send", "--approve", "--host", "printer.local", "--file", path, "--name", "a.xcode"}, &stdout, &stderr)
	if code != 1 || !strings.Contains(stderr.String(), "power-cycle the printer") || !strings.Contains(stdout.String(), "no print start requested") {
		t.Fatalf("exit %d\n%s\n%s", code, stdout.String(), stderr.String())
	}
	if len(sock.writes) == 0 || string(sock.writes[0]) != "fileUpload,-1,0" || strings.Contains(string(sock.writes[0]), ",1") && strings.HasSuffix(string(sock.writes[0]), ",1") {
		t.Fatalf("init %q", sock.writes)
	}
}

func TestExperimentalUploadRejectsUnapprovedFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "invalid.xcode")

	if err := os.WriteFile(path, []byte("G1 X1\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	prevList, prevDial := uploadList, uploadDial

	uploadList = func(context.Context, string, int, int, time.Duration) ([]string, error) {
		t.Fatal("unexpected printer list request")
		return nil, nil
	}

	uploadDial = func(context.Context, string, int, time.Duration) (printer.TextSocket, error) {
		t.Fatal("unexpected printer connection")
		return nil, os.ErrClosed
	}

	t.Cleanup(func() {
		uploadList = prevList
		uploadDial = prevDial
	})

	var stdout, stderr bytes.Buffer

	code := run([]string{
		"upload", "send",
		"--host", "printer.local",
		"--file", path,
		"--name", "invalid.xcode",
		"--experimental-gcode",
		"--approve",
	}, &stdout, &stderr)

	if code != 2 || !strings.Contains(stderr.String(), "experimental file rejected") {
		t.Fatalf("exit %d\n%s\n%s", code, stdout.String(), stderr.String())
	}
}

func TestUploadPlanPublicValidBarRequiresTranslatedFlag(t *testing.T) {
	input, err := os.ReadFile(filepath.Join("..", "..", "testdata", "public", "valid_bar.gcode"))
	if err != nil {
		t.Fatal(err)
	}
	out, _, err := gcode.Convert(input, gcode.Options{})
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	path := filepath.Join(dir, "public-valid-bar.xcode")
	if err := os.WriteFile(path, out, 0o644); err != nil {
		t.Fatal(err)
	}

	var stdout, stderr bytes.Buffer
	code := run([]string{"upload", "plan", "--file", path, "--name", "public-valid-bar.xcode"}, &stdout, &stderr)
	if code != 2 || strings.Contains(stdout.String(), "fileUpload") || !strings.Contains(stderr.String(), "not ready to store") {
		t.Fatalf("normal plan exit %d\n%s\n%s", code, stdout.String(), stderr.String())
	}

	stdout.Reset()
	stderr.Reset()
	code = run([]string{"upload", "plan", "--file", path, "--name", "public-valid-bar.xcode", "--translated-gcode"}, &stdout, &stderr)
	if code != 0 {
		t.Fatalf("translated plan exit %d %s", code, stderr.String())
	}
	text := stdout.String()
	if !strings.Contains(text, "size: 2159") || !strings.Contains(text, "init: fileUpload,-1,0") || !strings.Contains(text, "declare: fileUpload,-2,public-valid-bar.xcode,2159,1,1,") {
		t.Fatalf("translated plan:\n%s", text)
	}
	if strings.Contains(text, "fileUpload,-1,1") {
		t.Fatalf("count 1 was planned:\n%s", text)
	}
}
