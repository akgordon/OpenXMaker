package main

import (
	"bytes"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"openxmaker/internal/gcode"
)

func TestProductionTranslatedSilentAckTimeout(t *testing.T) {
	synthetic := convertSyntheticBar(t)
	path := writeTempXcode(t, "synthetic.xcode", synthetic)
	mock := newMockPrinter(t)
	hold := make(chan struct{})
	releaseHold(t, hold)
	mock.update(func() {
		mock.silentInitAck = true
		mock.holdUploadRead = hold
		mock.uploadSeen = make(chan struct{})
	})

	started := time.Now()
	var stdout, stderr bytes.Buffer
	args := integratedUploadArgs(mock, path, "synthetic.xcode", true, false)
	for i := 0; i < len(args); i++ {
		if args[i] == "--timeout" && i+1 < len(args) {
			args[i+1] = "1s"
		}
	}
	code := run(args, &stdout, &stderr)
	elapsed := time.Since(started)
	close(hold)

	if elapsed > 5*time.Second {
		t.Fatalf("silent acknowledgement timeout took %s", elapsed)
	}
	if code == 0 {
		t.Fatalf("silent timeout succeeded\n%s\n%s", stdout.String(), stderr.String())
	}
	if !strings.Contains(stdout.String(), translatedUploadUncertain) {
		t.Fatalf("stdout %s\nstderr %s", stdout.String(), stderr.String())
	}
	if mock.observedUploads() != 1 || mock.observedStarts() != 0 {
		t.Fatalf("uploads %d starts %d", mock.observedUploads(), mock.observedStarts())
	}
	deadline := time.Now().Add(2 * time.Second)
	for mock.observedUploadCloses() == 0 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if mock.observedUploadCloses() == 0 {
		t.Fatal("upload socket was not cleaned up")
	}
}

func TestProductionTranslatedCLIHelp(t *testing.T) {
	var stdout, stderr bytes.Buffer
	if code := run([]string{"upload", "--help"}, &stdout, &stderr); code != 0 {
		t.Fatalf("upload help exit %d", code)
	}
	help := stderr.String()
	for _, want := range []string{"--translated-gcode", "upload send", "does not start a print"} {
		if !strings.Contains(help, want) {
			t.Fatalf("upload help missing %q\n%s", want, help)
		}
	}
	stdout.Reset()
	stderr.Reset()
	if code := run([]string{"print", "--help"}, &stdout, &stderr); code != 0 {
		t.Fatalf("print help exit %d", code)
	}
	help = stderr.String()
	for _, want := range []string{"--translated-gcode", "--file", "at most one start request"} {
		if !strings.Contains(help, want) {
			t.Fatalf("print help missing %q\n%s", want, help)
		}
	}
}

func TestProductionTranslatedRejectsAndPreservesNative(t *testing.T) {
	synthetic := convertSyntheticBar(t)
	path := writeTempXcode(t, "synthetic.xcode", synthetic)
	mock := newMockPrinter(t)

	cases := [][]string{
		{"upload", "send", "--host", mock.host, "--port", strconv.Itoa(mock.apiPort), "--file-port", strconv.Itoa(mock.filePort), "--file", path, "--name", "synthetic.xcode", "--translated-gcode"},
		{"upload", "send", "--approve", "--host", mock.host, "--port", strconv.Itoa(mock.apiPort), "--file-port", strconv.Itoa(mock.filePort), "--file", path, "--name", "synthetic.xcode", "--translated-gcode", "--experimental-gcode"},
		{"upload", "send", "--approve", "--host", mock.host, "--port", strconv.Itoa(mock.apiPort), "--file-port", strconv.Itoa(mock.filePort), "--file", path, "--name", "../synthetic.xcode", "--translated-gcode"},
		{"print", "start", "--approve", "--host", mock.host, "--port", strconv.Itoa(mock.apiPort), "--file-port", strconv.Itoa(mock.filePort), "--name", "synthetic.xcode", "--translated-gcode"},
		{"print", "start", "--approve", "--host", mock.host, "--port", strconv.Itoa(mock.apiPort), "--file-port", strconv.Itoa(mock.filePort), "--name", "synthetic.xcode", "--file", path},
	}
	for _, args := range cases {
		var stdout, stderr bytes.Buffer
		code := run(args, &stdout, &stderr)
		if code == 0 || mock.observedStarts() != 0 || mock.observedUploads() != 0 {
			t.Fatalf("args %v exit %d uploads %d starts %d\n%s\n%s", args, code, mock.observedUploads(), mock.observedStarts(), stdout.String(), stderr.String())
		}
	}

	native, err := os.ReadFile(filepath.Join("..", "..", "testdata", "public", "synthetic_native.xcode"))
	if err != nil {
		t.Fatal(err)
	}
	class, err := classifyPrintContent(native)
	if err != nil || class != printClassNative {
		t.Fatalf("native class %s %v", class, err)
	}
	if err := gcode.ValidateExperimentalFile(synthetic); err == nil {
		t.Fatal("synthetic output entered the experimental allowlist")
	}
}

func TestProductionTranslatedFailureMatrix(t *testing.T) {
	synthetic := convertSyntheticBar(t)
	path := writeTempXcode(t, "synthetic.xcode", synthetic)

	t.Run("invalid-content", func(t *testing.T) {
		mock := newMockPrinter(t)
		bad := writeTempXcode(t, "bad.xcode", []byte("not translated xcode"))
		code, _, _ := runIntegratedUpload(t, mock, bad, "bad.xcode", true)
		if code == 0 || mock.observedUploads() != 0 || mock.observedStarts() != 0 {
			t.Fatalf("invalid content exit %d", code)
		}
	})
	t.Run("duplicate", func(t *testing.T) {
		mock := newMockPrinter(t)
		if code, _, stderr := runIntegratedUpload(t, mock, path, "synthetic.xcode", true); code != 0 {
			t.Fatalf("prep %s", stderr)
		}
		code, _, _ := runIntegratedUpload(t, mock, path, "synthetic.xcode", true)
		if code == 0 || mock.observedUploads() != 1 || mock.observedStarts() != 0 {
			t.Fatalf("duplicate exit %d uploads %d", code, mock.observedUploads())
		}
	})
	t.Run("http-readiness", func(t *testing.T) {
		mock := newMockPrinter(t)
		mock.update(func() { mock.stateCode = http.StatusInternalServerError })
		code, _, _ := runIntegratedUpload(t, mock, path, "synthetic.xcode", true)
		if code == 0 || mock.observedUploads() != 0 || mock.observedStarts() != 0 {
			t.Fatalf("http readiness exit %d", code)
		}
	})
	t.Run("modified-stored", func(t *testing.T) {
		mock := newMockPrinter(t)
		if code, _, stderr := runIntegratedUpload(t, mock, path, "synthetic.xcode", true); code != 0 {
			t.Fatalf("prep %s", stderr)
		}
		mut := append([]byte(nil), synthetic...)
		mut[0] ^= 0x01
		mock.update(func() { mock.files["synthetic.xcode"] = mut })
		code, _, _ := runIntegratedStart(t, mock, path, "synthetic.xcode", true)
		if code == 0 || mock.observedStarts() != 0 {
			t.Fatalf("modified stored exit %d starts %d", code, mock.observedStarts())
		}
	})
	t.Run("malformed-ack", func(t *testing.T) {
		mock := newMockPrinter(t)
		if code, _, stderr := runIntegratedUpload(t, mock, path, "synthetic.xcode", true); code != 0 {
			t.Fatalf("prep %s", stderr)
		}
		mock.update(func() { mock.startBody = []byte(`{`) })
		code, stdout, _ := runIntegratedStart(t, mock, path, "synthetic.xcode", true)
		if code == 0 || mock.observedStarts() != 1 || !strings.Contains(stdout, translatedStartUncertain) || !strings.Contains(stdout, "inspect printer status") {
			t.Fatalf("malformed ack exit %d starts %d\n%s", code, mock.observedStarts(), stdout)
		}
	})
	t.Run("redirect", func(t *testing.T) {
		mock := newMockPrinter(t)
		if code, _, stderr := runIntegratedUpload(t, mock, path, "synthetic.xcode", true); code != 0 {
			t.Fatalf("prep %s", stderr)
		}
		mock.update(func() { mock.startRedirect = true })
		code, _, _ := runIntegratedStart(t, mock, path, "synthetic.xcode", true)
		if code == 0 || mock.observedStarts() != 1 {
			t.Fatalf("redirect exit %d starts %d", code, mock.observedStarts())
		}
	})
}
