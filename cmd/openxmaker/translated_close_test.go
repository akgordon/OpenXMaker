package main

import (
	"strings"
	"testing"
	"time"
)

func TestTranslatedUploadGracefulCloseAndVerify(t *testing.T) {
	synthetic := convertSyntheticBar(t)
	path := writeTempXcode(t, "synthetic.xcode", synthetic)
	mock := newMockPrinter(t)
	code, stdout, stderr := runIntegratedUpload(t, mock, path, "synthetic.xcode", true)
	if code != 0 {
		t.Fatalf("exit %d\n%s\n%s", code, stdout, stderr)
	}
	if !strings.Contains(stdout, translatedUploadStoredVerified) {
		t.Fatalf("stdout %s", stdout)
	}
	seen, normal := mock.observedClientClose()
	if !seen || !normal {
		t.Fatalf("client close seen=%t normal=%t", seen, normal)
	}
	if mock.observedUploads() != 1 || mock.observedStarts() != 0 {
		t.Fatalf("uploads %d starts %d", mock.observedUploads(), mock.observedStarts())
	}
	if mock.observedUploadTextReads() < 3 {
		t.Fatalf("upload text reads %d", mock.observedUploadTextReads())
	}
	waitMockUploadClose(t, mock)
}

func TestTranslatedUploadCloseFailureStillVerifies(t *testing.T) {
	synthetic := convertSyntheticBar(t)
	path := writeTempXcode(t, "synthetic.xcode", synthetic)
	cases := []string{"silent", "tcp", "server", "malformed"}
	for _, mode := range cases {
		t.Run(mode, func(t *testing.T) {
			mock := newMockPrinter(t)
			mock.update(func() { mock.uploadCloseMode = mode })
			started := time.Now()
			code, stdout, stderr := runIntegratedUpload(t, mock, path, "close-"+mode+".xcode", true)
			elapsed := time.Since(started)
			if elapsed > 8*time.Second {
				t.Fatalf("%s close path took %s", mode, elapsed)
			}
			if code != 0 {
				t.Fatalf("%s exit %d\n%s\n%s", mode, code, stdout, stderr)
			}
			if !strings.Contains(stdout, translatedUploadStoredVerified) {
				t.Fatalf("%s stdout %s", mode, stdout)
			}
			if mock.observedUploads() != 1 || mock.observedStarts() != 0 {
				t.Fatalf("%s uploads %d starts %d", mode, mock.observedUploads(), mock.observedStarts())
			}
			if mode == "silent" {
				seen, _ := mock.observedClientClose()
				if !seen {
					t.Fatal("silent peer did not observe the client close frame")
				}
			}
			waitMockUploadClose(t, mock)
		})
	}
}

func TestTranslatedUploadClosePreservesStatus5(t *testing.T) {
	synthetic := convertSyntheticBar(t)
	path := writeTempXcode(t, "synthetic.xcode", synthetic)
	mock := newMockPrinter(t)
	mock.update(func() { mock.postUploadStatus5 = true })
	code, stdout, stderr := runIntegratedUpload(t, mock, path, "synthetic.xcode", true)
	if code != 0 {
		t.Fatalf("exit %d\n%s\n%s", code, stdout, stderr)
	}
	if !strings.Contains(stdout, translatedUploadStoredVerified) || !strings.Contains(stdout, "status 5") {
		t.Fatalf("stdout %s", stdout)
	}
	if mock.observedUploads() != 1 || mock.observedStarts() != 0 {
		t.Fatalf("uploads %d starts %d", mock.observedUploads(), mock.observedStarts())
	}
	seen, normal := mock.observedClientClose()
	if !seen || !normal {
		t.Fatalf("client close seen=%t normal=%t", seen, normal)
	}
}

func TestTranslatedUploadAckFailureNoCloseHandshake(t *testing.T) {
	synthetic := convertSyntheticBar(t)
	path := writeTempXcode(t, "synthetic.xcode", synthetic)
	mock := newMockPrinter(t)
	mock.update(func() { mock.badAck = true })
	code, stdout, _ := runIntegratedUpload(t, mock, path, "synthetic.xcode", true)
	if code == 0 || !strings.Contains(stdout, translatedUploadUncertain) {
		t.Fatalf("exit %d stdout %s", code, stdout)
	}
	if mock.observedUploads() != 1 || mock.observedStarts() != 0 {
		t.Fatalf("uploads %d starts %d", mock.observedUploads(), mock.observedStarts())
	}
	seen, _ := mock.observedClientClose()
	if seen {
		t.Fatal("failed acknowledgement sent a close handshake")
	}
	waitMockUploadClose(t, mock)
}

func TestTranslatedUploadCloseDeadlineBoundsWait(t *testing.T) {
	synthetic := convertSyntheticBar(t)
	path := writeTempXcode(t, "synthetic.xcode", synthetic)
	mock := newMockPrinter(t)
	mock.update(func() { mock.uploadCloseMode = "silent" })
	args := integratedUploadArgs(mock, path, "synthetic.xcode", true, false)
	for i := 0; i < len(args); i++ {
		if args[i] == "--timeout" && i+1 < len(args) {
			args[i+1] = "2s"
		}
	}
	started := time.Now()
	var stdout, stderr strings.Builder
	code := run(args, &stdout, &stderr)
	elapsed := time.Since(started)
	if elapsed > 5*time.Second {
		t.Fatalf("deadline close took %s", elapsed)
	}
	if mock.observedUploads() != 1 || mock.observedStarts() != 0 {
		t.Fatalf("uploads %d starts %d", mock.observedUploads(), mock.observedStarts())
	}
	if code != 0 && !strings.Contains(stdout.String(), translatedUploadStoredVerified) && !strings.Contains(stdout.String(), translatedUploadStoredUnverified) && !strings.Contains(stdout.String(), translatedUploadUncertain) {
		t.Fatalf("exit %d\n%s\n%s", code, stdout.String(), stderr.String())
	}
	waitMockUploadClose(t, mock)
}

func waitMockUploadClose(t *testing.T, mock *mockPrinter) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for mock.observedUploadCloses() == 0 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if mock.observedUploadCloses() == 0 {
		t.Fatal("upload socket was not cleaned up")
	}
}
