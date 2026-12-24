package main

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"openxmaker/internal/gcode"
	"openxmaker/internal/printer"
)

func TestIntegratedTranslatedWorkflowOutsideAllowlist(t *testing.T) {
	synthetic := convertSyntheticBar(t)
	if err := gcode.ValidateExperimentalFile(synthetic); err == nil {
		t.Fatal("synthetic output must remain outside the fingerprint allowlist")
	}
	path := writeTempXcode(t, "synthetic.xcode", synthetic)
	mock := newMockPrinter(t)
	code, stdout, stderr := runIntegratedUpload(t, mock, path, "synthetic.xcode", true)
	if code != 0 {
		t.Fatalf("upload exit %d\n%s\n%s", code, stdout, stderr)
	}
	if mock.observedStarts() != 0 {
		t.Fatalf("upload started a print: %d", mock.observedStarts())
	}
	if got := mock.stored("synthetic.xcode"); !bytes.Equal(got, synthetic) {
		t.Fatal("stored bytes do not match the converted payload")
	}
	inits := mock.uploadInitSnapshot()
	if len(inits) != 1 || inits[0] != printer.UploadInitText {
		t.Fatalf("upload init %v", inits)
	}
	if mock.observedUploads() != 1 {
		t.Fatalf("upload connections %d", mock.observedUploads())
	}

	code, stdout, stderr = runIntegratedStart(t, mock, path, "synthetic.xcode", true)
	if code != 0 {
		t.Fatalf("start exit %d\n%s\n%s", code, stdout, stderr)
	}
	if mock.observedStarts() != 1 {
		t.Fatalf("start requests %d", mock.observedStarts())
	}
	if !strings.Contains(stdout, translatedStartAcknowledged) {
		t.Fatalf("stdout %s", stdout)
	}
	assertNoHiddenTranslatedActivation(t)
}

func TestIntegratedStatus5RecoveryWorkflow(t *testing.T) {
	synthetic := convertSyntheticBar(t)
	path := writeTempXcode(t, "synthetic.xcode", synthetic)
	mock := newMockPrinter(t)
	mock.update(func() { mock.postUploadStatus5 = true })

	code, stdout, stderr := runIntegratedUpload(t, mock, path, "synthetic.xcode", true)
	if code != 0 {
		t.Fatalf("upload exit %d\n%s\n%s", code, stdout, stderr)
	}
	if !strings.Contains(stdout, translatedUploadStoredVerified) || !strings.Contains(stdout, "status 5") {
		t.Fatalf("upload stdout %s", stdout)
	}
	if mock.observedStarts() != 0 || mock.observedUploads() != 1 {
		t.Fatalf("starts %d uploads %d", mock.observedStarts(), mock.observedUploads())
	}

	code, stdout, stderr = runIntegratedStart(t, mock, path, "synthetic.xcode", true)
	if code == 0 || mock.observedStarts() != 0 || !strings.Contains(stdout, "status 5") {
		t.Fatalf("status 5 start exit %d starts %d\n%s\n%s", code, mock.observedStarts(), stdout, stderr)
	}

	code, _, _ = runIntegratedUpload(t, mock, path, "synthetic.xcode", true)
	if code == 0 || mock.observedUploads() != 1 {
		t.Fatalf("duplicate or retry upload exit %d conns %d", code, mock.observedUploads())
	}

	beforeRecovery := len(mock.snapshotRequests())
	mock.setIdle()
	code, stdout, stderr = runIntegratedStart(t, mock, path, "synthetic.xcode", true)
	if code != 0 || mock.observedStarts() != 1 {
		t.Fatalf("recovered start exit %d starts %d\n%s\n%s", code, mock.observedStarts(), stdout, stderr)
	}
	assertRequestOrder(t, mock.snapshotRequests()[beforeRecovery:], integratedStartTrace("synthetic.xcode"))
	if !bytes.Equal(mock.stored("synthetic.xcode"), synthetic) {
		t.Fatal("stored file changed after recovery")
	}
}

func TestIntegratedJSONResults(t *testing.T) {
	synthetic := convertSyntheticBar(t)
	path := writeTempXcode(t, "synthetic.xcode", synthetic)
	mock := newMockPrinter(t)
	var stdout, stderr bytes.Buffer
	code := run(integratedUploadArgs(mock, path, "synthetic.xcode", true, true), &stdout, &stderr)
	if code != 0 {
		t.Fatalf("json upload exit %d\n%s\n%s", code, stdout.String(), stderr.String())
	}
	var upload translatedUploadResult
	if err := json.Unmarshal(stdout.Bytes(), &upload); err != nil {
		t.Fatal(err)
	}
	if upload.Outcome != translatedUploadStoredVerified || upload.PrintStartRequested {
		t.Fatalf("upload json %+v", upload)
	}
}

func TestIntegratedAuthorizationFailures(t *testing.T) {
	synthetic := convertSyntheticBar(t)
	path := writeTempXcode(t, "synthetic.xcode", synthetic)
	native, err := os.ReadFile(filepath.Join("..", "..", "testdata", "public", "synthetic_native.xcode"))
	if err != nil {
		t.Fatal(err)
	}
	nativePath := writeTempXcode(t, "native.xcode", native)

	cases := []struct {
		name string
		args func(*mockPrinter) []string
	}{
		{"missing-approval", func(m *mockPrinter) []string {
			return integratedUploadArgs(m, path, "synthetic.xcode", false, false)
		}},
		{"invalid-filename", func(m *mockPrinter) []string {
			return integratedUploadArgs(m, path, "../synthetic.xcode", true, false)
		}},
		{"conflicting-flags", func(m *mockPrinter) []string {
			args := integratedUploadArgs(m, path, "synthetic.xcode", true, false)
			return append(args, "--experimental-gcode")
		}},
		{"missing-reference", func(m *mockPrinter) []string {
			return []string{"print", "start", "--host", m.host, "--port", strconv.Itoa(m.apiPort), "--file-port", strconv.Itoa(m.filePort), "--name", "synthetic.xcode", "--translated-gcode", "--approve"}
		}},
		{"invalid-xcode", func(m *mockPrinter) []string {
			bad := writeTempXcode(t, "bad.xcode", []byte("not translated xcode"))
			return integratedUploadArgs(m, bad, "bad.xcode", true, false)
		}},
		{"native-fallback", func(m *mockPrinter) []string {
			return integratedUploadArgs(m, nativePath, "native.xcode", true, false)
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			mock := newMockPrinter(t)
			var stdout, stderr bytes.Buffer
			code := run(tc.args(mock), &stdout, &stderr)
			if code == 0 || mock.observedStarts() != 0 || mock.observedUploads() != 0 {
				t.Fatalf("exit %d starts %d uploads %d\n%s\n%s", code, mock.observedStarts(), mock.observedUploads(), stdout.String(), stderr.String())
			}
		})
	}

	t.Run("oversized", func(t *testing.T) {
		mock := newMockPrinter(t)
		huge := filepath.Join(t.TempDir(), "huge.xcode")
		if err := os.WriteFile(huge, bytes.Repeat([]byte("A"), gcode.MaxInputBytes+1), 0o644); err != nil {
			t.Fatal(err)
		}
		code, _, _ := runIntegratedUpload(t, mock, huge, "huge.xcode", true)
		if code == 0 || mock.observedUploads() != 0 || mock.observedStarts() != 0 {
			t.Fatalf("oversized exit %d uploads %d starts %d", code, mock.observedUploads(), mock.observedStarts())
		}
	})

	t.Run("source-replacement", func(t *testing.T) {
		mock := newMockPrinter(t)
		code, _, stderr := runIntegratedUpload(t, mock, path, "synthetic.xcode", true)
		if code != 0 {
			t.Fatalf("upload %s", stderr)
		}
		if err := os.WriteFile(path, []byte("replaced"), 0o644); err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(mock.stored("synthetic.xcode"), synthetic) {
			t.Fatal("source replacement changed stored bytes")
		}
		if mock.observedStarts() != 0 {
			t.Fatalf("post-upload replacement started a print: %d", mock.observedStarts())
		}
	})
}

func TestIntegratedReadinessFailures(t *testing.T) {
	synthetic := convertSyntheticBar(t)
	path := writeTempXcode(t, "synthetic.xcode", synthetic)
	cases := []struct {
		name  string
		setup func(*mockPrinter)
	}{
		{"printing", func(m *mockPrinter) {
			m.update(func() {
				m.state = []byte(`{"func":"getState","result":2}`)
				m.info = []byte(`{"func":"getPrintInfo","result":{"Status":2,"Print_Status":2}}`)
			})
		}},
		{"paused", func(m *mockPrinter) {
			m.update(func() {
				m.info = []byte(`{"func":"getPrintInfo","result":{"Status":1,"Print_Status":3,"RecoveryPrint":false}}`)
			})
		}},
		{"recovery", func(m *mockPrinter) {
			m.update(func() {
				m.info = []byte(`{"func":"getPrintInfo","result":{"Status":1,"Print_Status":1,"RecoveryPrint":true}}`)
			})
		}},
		{"status5", func(m *mockPrinter) { m.setStatus5() }},
		{"unknown", func(m *mockPrinter) {
			m.update(func() {
				m.state = []byte(`{"func":"getState","result":9}`)
				m.info = []byte(`{"func":"getPrintInfo","result":{"Status":9,"Print_Status":9}}`)
			})
		}},
		{"inconsistent", func(m *mockPrinter) {
			m.update(func() {
				m.state = []byte(`{"func":"getState","result":1}`)
				m.info = []byte(`{"func":"getPrintInfo","result":{"Status":2,"Print_Status":1}}`)
			})
		}},
		{"duplicate", func(m *mockPrinter) {
			m.update(func() {
				m.state = []byte(`{"func":"getState","result":1,"result":1}`)
			})
		}},
		{"malformed", func(m *mockPrinter) { m.update(func() { m.state = []byte(`{`) }) }},
		{"trailing", func(m *mockPrinter) { m.update(func() { m.state = []byte(`{"func":"getState","result":1}{}`) }) }},
		{"large", func(m *mockPrinter) {
			m.update(func() {
				m.state = []byte(`{"func":"getState","result":9223372036854775808}`)
			})
		}},
		{"http-error", func(m *mockPrinter) { m.update(func() { m.stateCode = http.StatusInternalServerError }) }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			mock := newMockPrinter(t)
			tc.setup(mock)
			code, _, _ := runIntegratedUpload(t, mock, path, "synthetic.xcode", true)
			if code == 0 || mock.observedUploads() != 0 || mock.observedStarts() != 0 {
				t.Fatalf("upload exit %d uploads %d starts %d", code, mock.observedUploads(), mock.observedStarts())
			}

			ready := newMockPrinter(t)
			if code, _, stderr := runIntegratedUpload(t, ready, path, "synthetic.xcode", true); code != 0 {
				t.Fatalf("prep upload %s", stderr)
			}
			tc.setup(ready)
			code, _, _ = runIntegratedStart(t, ready, path, "synthetic.xcode", true)
			if code == 0 || ready.observedStarts() != 0 {
				t.Fatalf("start exit %d starts %d", code, ready.observedStarts())
			}
		})
	}

	t.Run("changed-after-verify", func(t *testing.T) {
		mock := newMockPrinter(t)
		if code, _, stderr := runIntegratedUpload(t, mock, path, "synthetic.xcode", true); code != 0 {
			t.Fatalf("prep upload %s", stderr)
		}
		code, _, _ := runIntegratedStartAfter(t, mock, path, "synthetic.xcode", func() {
			mock.update(func() {
				mock.state = []byte(`{"func":"getState","result":2}`)
				mock.info = []byte(`{"func":"getPrintInfo","result":{"Status":2,"Print_Status":2}}`)
			})
		})
		if code == 0 || mock.observedStarts() != 0 {
			t.Fatalf("changed readiness exit %d starts %d", code, mock.observedStarts())
		}
	})
}

func TestIntegratedUploadTransportFailures(t *testing.T) {
	synthetic := convertSyntheticBar(t)
	path := writeTempXcode(t, "synthetic.xcode", synthetic)

	t.Run("duplicate", func(t *testing.T) {
		mock := newMockPrinter(t)
		if code, _, stderr := runIntegratedUpload(t, mock, path, "synthetic.xcode", true); code != 0 {
			t.Fatalf("prep %s", stderr)
		}
		code, _, _ := runIntegratedUpload(t, mock, path, "synthetic.xcode", true)
		if code == 0 || mock.observedUploads() != 1 || mock.observedStarts() != 0 {
			t.Fatalf("duplicate exit %d conns %d", code, mock.observedUploads())
		}
	})
	t.Run("inventory", func(t *testing.T) {
		mock := newMockPrinter(t)
		mock.update(func() { mock.listCode = http.StatusBadGateway })
		code, _, _ := runIntegratedUpload(t, mock, path, "synthetic.xcode", true)
		if code == 0 || mock.observedUploads() != 0 {
			t.Fatalf("inventory exit %d conns %d", code, mock.observedUploads())
		}
	})
	t.Run("interrupt", func(t *testing.T) {
		mock := newMockPrinter(t)
		mock.update(func() { mock.interruptAfter = 1 })
		code, stdout, _ := runIntegratedUpload(t, mock, path, "synthetic.xcode", true)
		if code == 0 || mock.observedUploads() != 1 || mock.observedStarts() != 0 || !strings.Contains(stdout, translatedUploadUncertain) {
			t.Fatalf("interrupt exit %d conns %d\n%s", code, mock.observedUploads(), stdout)
		}
	})
	t.Run("maxlen", func(t *testing.T) {
		mock := newMockPrinter(t)
		mock.update(func() { mock.maxLen = 0 })
		code, _, _ := runIntegratedUpload(t, mock, path, "synthetic.xcode", true)
		if code == 0 || mock.observedUploads() != 1 {
			t.Fatalf("maxlen exit %d", code)
		}
	})
	t.Run("totalseq", func(t *testing.T) {
		mock := newMockPrinter(t)
		bad := 99
		mock.update(func() { mock.totalSeqOverride = &bad })
		code, _, _ := runIntegratedUpload(t, mock, path, "synthetic.xcode", true)
		if code == 0 || mock.observedUploads() != 1 {
			t.Fatalf("totalseq exit %d", code)
		}
	})
	t.Run("malformed-ack", func(t *testing.T) {
		mock := newMockPrinter(t)
		mock.update(func() { mock.badAck = true })
		code, _, _ := runIntegratedUpload(t, mock, path, "synthetic.xcode", true)
		if code == 0 || mock.observedUploads() != 1 {
			t.Fatalf("ack exit %d", code)
		}
	})
	t.Run("cancel", func(t *testing.T) {
		mock := newMockPrinter(t)
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		result := executeTranslatedUpload(ctx, liveTranslatedUploadDeps(mock.endpoint()), path, "synthetic.xcode", true, translatedUploadDefaultMaxLen)
		if result.Outcome == translatedUploadStoredVerified || mock.observedStarts() != 0 {
			t.Fatalf("cancel %+v starts %d", result, mock.observedStarts())
		}
	})
}

func TestIntegratedStoredIdentityFailures(t *testing.T) {
	synthetic := convertSyntheticBar(t)
	other := convertSyntheticBar(t)
	other[len(other)-2] ^= 0x01
	path := writeTempXcode(t, "synthetic.xcode", synthetic)

	prep := func() *mockPrinter {
		mock := newMockPrinter(t)
		if code, _, stderr := runIntegratedUpload(t, mock, path, "synthetic.xcode", true); code != 0 {
			t.Fatalf("prep %s", stderr)
		}
		return mock
	}

	t.Run("missing", func(t *testing.T) {
		mock := prep()
		mock.update(func() { delete(mock.files, "synthetic.xcode") })
		code, _, _ := runIntegratedStart(t, mock, path, "synthetic.xcode", true)
		if code == 0 || mock.observedStarts() != 0 {
			t.Fatalf("missing exit %d starts %d", code, mock.observedStarts())
		}
	})
	t.Run("wrong-filename", func(t *testing.T) {
		mock := prep()
		code, _, _ := runIntegratedStart(t, mock, path, "other.xcode", true)
		if code == 0 || mock.observedStarts() != 0 {
			t.Fatalf("wrong filename exit %d starts %d", code, mock.observedStarts())
		}
	})
	t.Run("truncated", func(t *testing.T) {
		mock := prep()
		mock.update(func() { mock.downloadBody["synthetic.xcode"] = synthetic[:len(synthetic)/2] })
		code, _, _ := runIntegratedStart(t, mock, path, "synthetic.xcode", true)
		if code == 0 || mock.observedStarts() != 0 {
			t.Fatalf("truncated exit %d", code)
		}
	})
	t.Run("oversized", func(t *testing.T) {
		mock := prep()
		mock.update(func() { mock.downloadBody["synthetic.xcode"] = append(append([]byte(nil), synthetic...), 'x') })
		code, _, _ := runIntegratedStart(t, mock, path, "synthetic.xcode", true)
		if code == 0 || mock.observedStarts() != 0 {
			t.Fatalf("oversized exit %d", code)
		}
	})
	t.Run("same-size", func(t *testing.T) {
		mock := prep()
		mut := append([]byte(nil), synthetic...)
		mut[len(mut)-1] ^= 0x01
		mock.update(func() { mock.downloadBody["synthetic.xcode"] = mut })
		code, _, _ := runIntegratedStart(t, mock, path, "synthetic.xcode", true)
		if code == 0 || mock.observedStarts() != 0 {
			t.Fatalf("same-size exit %d", code)
		}
	})
	t.Run("other-valid", func(t *testing.T) {
		mock := prep()
		if _, err := gcode.ValidateTranslatedXcode(other, gcode.DefaultMachineLimits()); err != nil {
			other = append([]byte(nil), synthetic...)
			other[20] ^= 0x01
		}
		mock.update(func() { mock.downloadBody["synthetic.xcode"] = other })
		code, _, _ := runIntegratedStart(t, mock, path, "synthetic.xcode", true)
		if code == 0 || mock.observedStarts() != 0 {
			t.Fatalf("other exit %d", code)
		}
	})
	t.Run("redirect", func(t *testing.T) {
		mock := prep()
		mock.update(func() { mock.downloadRedirect = true })
		code, _, _ := runIntegratedStart(t, mock, path, "synthetic.xcode", true)
		if code == 0 || mock.observedStarts() != 0 {
			t.Fatalf("redirect exit %d", code)
		}
	})
	t.Run("transport", func(t *testing.T) {
		mock := prep()
		mock.update(func() { mock.downloadStatus = http.StatusBadGateway })
		code, _, _ := runIntegratedStart(t, mock, path, "synthetic.xcode", true)
		if code == 0 || mock.observedStarts() != 0 {
			t.Fatalf("transport exit %d", code)
		}
	})
	t.Run("changed-later", func(t *testing.T) {
		mock := prep()
		mut := append([]byte(nil), synthetic...)
		mut[10] ^= 0x01
		mock.update(func() { mock.files["synthetic.xcode"] = mut })
		code, _, _ := runIntegratedStart(t, mock, path, "synthetic.xcode", true)
		if code == 0 || mock.observedStarts() != 0 {
			t.Fatalf("changed later exit %d", code)
		}
	})
	t.Run("temp-cleanup", func(t *testing.T) {
		root := isolateTranslatedTempDir(t)
		mock := prep()
		if code, _, stderr := runIntegratedStart(t, mock, path, "synthetic.xcode", true); code != 0 {
			t.Fatalf("start %s", stderr)
		}
		entries, err := os.ReadDir(root)
		if err != nil {
			t.Fatal(err)
		}
		for _, entry := range entries {
			if strings.HasPrefix(entry.Name(), "openxmaker-translated-") {
				t.Fatalf("temporary download directory remained: %s", entry.Name())
			}
		}
	})
}

func TestIntegratedStartTransportFailures(t *testing.T) {
	synthetic := convertSyntheticBar(t)
	path := writeTempXcode(t, "synthetic.xcode", synthetic)
	prep := func() *mockPrinter {
		mock := newMockPrinter(t)
		if code, _, stderr := runIntegratedUpload(t, mock, path, "synthetic.xcode", true); code != 0 {
			t.Fatalf("prep %s", stderr)
		}
		return mock
	}

	t.Run("success", func(t *testing.T) {
		mock := prep()
		code, stdout, stderr := runIntegratedStart(t, mock, path, "synthetic.xcode", true)
		if code != 0 || mock.observedStarts() != 1 || !strings.Contains(stdout, translatedStartAcknowledged) {
			t.Fatalf("success exit %d starts %d\n%s\n%s", code, mock.observedStarts(), stdout, stderr)
		}
	})
	t.Run("malformed", func(t *testing.T) {
		mock := prep()
		mock.update(func() { mock.startBody = []byte(`{`) })
		code, stdout, _ := runIntegratedStart(t, mock, path, "synthetic.xcode", true)
		if code == 0 || mock.observedStarts() != 1 || !strings.Contains(stdout, translatedStartUncertain) {
			t.Fatalf("malformed exit %d starts %d\n%s", code, mock.observedStarts(), stdout)
		}
	})
	t.Run("contradictory", func(t *testing.T) {
		mock := prep()
		mock.update(func() {
			mock.startBody = []byte(`{"func":"startPrint","result":{"RetCode":1,"RetMessage":"Start print done."}}`)
		})
		code, stdout, _ := runIntegratedStart(t, mock, path, "synthetic.xcode", true)
		if code == 0 || mock.observedStarts() != 1 || !strings.Contains(stdout, translatedStartUncertain) {
			t.Fatalf("contradictory exit %d\n%s", code, stdout)
		}
	})
	t.Run("nonzero", func(t *testing.T) {
		mock := prep()
		mock.update(func() { mock.startBody = []byte(`{"func":"startPrint","result":{"RetCode":7,"RetMessage":"no"}}`) })
		code, stdout, _ := runIntegratedStart(t, mock, path, "synthetic.xcode", true)
		if code == 0 || mock.observedStarts() != 1 || !strings.Contains(stdout, translatedStartUncertain) {
			t.Fatalf("nonzero exit %d\n%s", code, stdout)
		}
	})
	t.Run("http-success-body", func(t *testing.T) {
		mock := prep()
		mock.update(func() { mock.startCode = http.StatusInternalServerError })
		code, stdout, _ := runIntegratedStart(t, mock, path, "synthetic.xcode", true)
		if code == 0 || mock.observedStarts() != 1 || strings.Contains(stdout, translatedStartAcknowledged) {
			t.Fatalf("http error exit %d\n%s", code, stdout)
		}
	})
	t.Run("redirect", func(t *testing.T) {
		mock := prep()
		mock.update(func() { mock.startRedirect = true })
		code, _, _ := runIntegratedStart(t, mock, path, "synthetic.xcode", true)
		if code == 0 || mock.observedStarts() != 1 {
			t.Fatalf("redirect exit %d starts %d", code, mock.observedStarts())
		}
	})
	t.Run("interrupt", func(t *testing.T) {
		mock := prep()
		mock.update(func() { mock.dropStart = true })
		code, _, _ := runIntegratedStart(t, mock, path, "synthetic.xcode", true)
		if code == 0 || mock.observedStarts() != 1 {
			t.Fatalf("interrupt exit %d starts %d", code, mock.observedStarts())
		}
	})
	t.Run("cancel", func(t *testing.T) {
		mock := prep()
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		result := executeTranslatedPrintStart(ctx, liveTranslatedStartDeps(mock.endpoint()), path, "synthetic.xcode", true)
		if result.Outcome == translatedStartAcknowledged || mock.observedStarts() != 0 {
			t.Fatalf("cancel %+v starts %d", result, mock.observedStarts())
		}
	})
}

func TestProductionTranslatedPathsRemainCLIOnly(t *testing.T) {
	assertNoHiddenTranslatedActivation(t)
	synthetic := convertSyntheticBar(t)
	path := writeTempXcode(t, "synthetic.xcode", synthetic)
	mock := newMockPrinter(t)
	code, stdout, stderr := runIntegratedUpload(t, mock, path, "synthetic.xcode", true)
	if code != 0 {
		t.Fatalf("production upload exit %d\n%s\n%s", code, stdout, stderr)
	}
	if mock.observedStarts() != 0 {
		t.Fatalf("upload started a print: %d", mock.observedStarts())
	}
	code, stdout, stderr = runIntegratedStart(t, mock, path, "synthetic.xcode", true)
	if code != 0 || mock.observedStarts() != 1 {
		t.Fatalf("production start exit %d starts %d\n%s\n%s", code, mock.observedStarts(), stdout, stderr)
	}

	listed := false
	prevList, prevDial := uploadList, uploadDial
	uploadList = func(context.Context, string, int, int, time.Duration) ([]string, error) {
		listed = true
		t.Fatal("web UI translated upload listed printer files")
		return nil, nil
	}
	uploadDial = func(context.Context, string, int, time.Duration) (printer.TextSocket, error) {
		t.Fatal("web UI translated upload dialed the printer")
		return nil, os.ErrClosed
	}
	t.Cleanup(func() {
		uploadList, uploadDial = prevList, prevDial
	})
	stored, err := sendApprovedUpload(context.Background(), "printer.local", path, "synthetic.xcode")
	if stored != "" || err == nil || listed {
		t.Fatalf("ui translated upload %q %v listed %v", stored, err, listed)
	}
}

func TestProductionNativeRemainsAuthorized(t *testing.T) {
	native, err := os.ReadFile(filepath.Join("..", "..", "testdata", "public", "synthetic_native.xcode"))
	if err != nil {
		t.Fatal(err)
	}
	class, err := classifyPrintContent(native)
	if err != nil || class != printClassNative {
		t.Fatalf("native class %s %v", class, err)
	}
}

func runIntegratedUpload(t *testing.T, mock *mockPrinter, path, name string, approve bool) (int, string, string) {
	t.Helper()
	var stdout, stderr bytes.Buffer
	code := run(integratedUploadArgs(mock, path, name, approve, false), &stdout, &stderr)
	return code, stdout.String(), stderr.String()
}

func runIntegratedStart(t *testing.T, mock *mockPrinter, path, name string, approve bool) (int, string, string) {
	t.Helper()
	var stdout, stderr bytes.Buffer
	code := run(integratedStartArgs(mock, path, name, approve), &stdout, &stderr)
	return code, stdout.String(), stderr.String()
}

func runIntegratedStartAfter(t *testing.T, mock *mockPrinter, path, name string, afterStatus func()) (int, string, string) {
	t.Helper()
	calls := 0
	api := mock.api.Config.Handler
	mock.api.Config.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/getPrintInfo" {
			calls++
			if calls == 2 {
				afterStatus()
			}
		}
		api.ServeHTTP(w, r)
	})
	defer func() { mock.api.Config.Handler = api }()
	return runIntegratedStart(t, mock, path, name, true)
}

func integratedUploadArgs(mock *mockPrinter, path, name string, approve, asJSON bool) []string {
	args := []string{"upload", "send", "--host", mock.host, "--port", strconv.Itoa(mock.apiPort), "--file-port", strconv.Itoa(mock.filePort), "--file", path, "--name", name, "--translated-gcode", "--timeout", "15s"}
	if approve {
		args = append(args, "--approve")
	}
	if asJSON {
		args = append(args, "--json")
	}
	return args
}

func integratedStartArgs(mock *mockPrinter, path, name string, approve bool) []string {
	args := []string{"print", "start", "--host", mock.host, "--port", strconv.Itoa(mock.apiPort), "--file-port", strconv.Itoa(mock.filePort), "--file", path, "--name", name, "--translated-gcode", "--timeout", "15s"}
	if approve {
		args = append(args, "--approve")
	}
	return args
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

func assertNoHiddenTranslatedActivation(t *testing.T) {
	t.Helper()
	assertNoHiddenTranslatedActivationIn(t, ".", true)
	assertNoHiddenTranslatedActivationIn(t, filepath.Join("..", "..", "internal", "app"), false)
}

func assertNoHiddenTranslatedActivationIn(t *testing.T, dir string, checkUI bool) {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".go") || strings.HasSuffix(entry.Name(), "_test.go") {
			continue
		}
		body, err := os.ReadFile(filepath.Join(dir, entry.Name()))
		if err != nil {
			t.Fatal(err)
		}
		text := string(body)
		if strings.Contains(text, "OPENXMAKER_ENABLE_TRANSLATED") {
			t.Fatalf("%s contains a hidden translated activation mechanism", entry.Name())
		}
		if checkUI && entry.Name() == "ui.go" && uiActivatesTranslatedPath(text) {
			t.Fatal("web UI activates translated upload or print start")
		}
	}
}

func uiActivatesTranslatedPath(text string) bool {
	for _, name := range []string{
		"executeTranslatedUpload",
		"executeTranslatedPrintStart",
		"ExecuteTranslatedUpload",
		"ExecuteTranslatedPrintStart",
		"app.ExecuteTranslatedUpload",
		"app.ExecuteTranslatedPrintStart",
		"runTranslatedUploadSend",
		"runTranslatedPrintStart",
	} {
		if strings.Contains(text, name) {
			return true
		}
	}
	return false
}
