package main

import (
	"bytes"
	"context"
	"os"
	"strings"
	"testing"
	"time"

	"openxmaker/internal/gcode"
	"openxmaker/internal/printer"
)

func TestIntegratedSourceReplacementBeforeTransmission(t *testing.T) {
	synthetic := convertSyntheticBar(t)
	path := writeTempXcode(t, "synthetic.xcode", synthetic)
	replacement := []byte("REPLACED-SOURCE-BEFORE-TRANSMISSION")
	mock := newMockPrinter(t)
	replaced := false
	mock.update(func() {
		mock.onGetState = func() {
			if replaced {
				return
			}
			replaced = true
			if err := os.WriteFile(path, replacement, 0o644); err != nil {
				t.Errorf("replace source: %v", err)
			}
		}
	})

	code, stdout, stderr := runIntegratedUpload(t, mock, path, "synthetic.xcode", true)
	if code != 0 {
		t.Fatalf("upload exit %d\n%s\n%s", code, stdout, stderr)
	}
	if !replaced {
		t.Fatal("source was not replaced at the readiness synchronization point")
	}
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, replacement) {
		t.Fatal("local path was not replaced")
	}
	stored := mock.stored("synthetic.xcode")
	received := mock.receivedBytes("synthetic.xcode")
	if !bytes.Equal(stored, synthetic) || !bytes.Equal(received, synthetic) {
		t.Fatal("transmitted or stored bytes do not match the originally validated payload")
	}
	if bytes.Contains(stored, replacement) || bytes.Contains(received, replacement) {
		t.Fatal("replacement bytes were transmitted")
	}
	if int64(len(stored)) != int64(len(synthetic)) || payloadSHA256(stored) != payloadSHA256(synthetic) {
		t.Fatalf("stored identity size %d sha %s", len(stored), payloadSHA256(stored))
	}
	if mock.observedStarts() != 0 {
		t.Fatalf("upload started a print: %d", mock.observedStarts())
	}
	if _, err := gcode.ValidateTranslatedXcode(replacement, gcode.DefaultMachineLimits()); err == nil {
		t.Fatal("replacement fixture must be invalid so a reread would fail authorization")
	}
}

func TestIntegratedPrintStartReferenceReplacementBeforeVerification(t *testing.T) {
	synthetic := convertSyntheticBar(t)
	path := writeTempXcode(t, "synthetic.xcode", synthetic)
	mock := newMockPrinter(t)
	if code, _, stderr := runIntegratedUpload(t, mock, path, "synthetic.xcode", true); code != 0 {
		t.Fatalf("prep upload %s", stderr)
	}

	replacement := []byte("REPLACED-REFERENCE-BEFORE-VERIFICATION")
	replaced := false
	mock.resetGetStateHits()
	mock.update(func() {
		mock.onGetState = func() {
			if replaced {
				return
			}
			replaced = true
			if err := os.WriteFile(path, replacement, 0o644); err != nil {
				t.Errorf("replace reference: %v", err)
			}
		}
	})

	code, stdout, stderr := runIntegratedStart(t, mock, path, "synthetic.xcode", true)
	if code != 0 {
		t.Fatalf("start exit %d\n%s\n%s", code, stdout, stderr)
	}
	if !replaced {
		t.Fatal("reference was not replaced at the readiness synchronization point")
	}
	if mock.observedStarts() != 1 {
		t.Fatalf("start requests %d", mock.observedStarts())
	}
	if !strings.Contains(stdout, payloadSHA256(synthetic)) || !strings.Contains(stdout, translatedStartAcknowledged) {
		t.Fatalf("start decision was not bound to the originally validated reference\n%s", stdout)
	}
	if strings.Contains(stdout, payloadSHA256(replacement)) {
		t.Fatal("start result used the replacement identity")
	}
	if !bytes.Equal(mock.stored("synthetic.xcode"), synthetic) {
		t.Fatal("stored bytes changed after reference replacement")
	}
}

func TestIntegratedMutableMetadataRemainsApplicable(t *testing.T) {
	// The integrated workflow calls the same planTranslatedUpload,
	// TransmissionPayload, and bindTranslatedPrintReference implementations.
	// These existing regressions therefore remain applicable:
	// TestTranslatedUploadPayloadIntegrity
	// TestTranslatedUploadRejectsInconsistentMetadata
	// TestTranslatedUploadPlanOwnsPayload
	// TestTranslatedUploadPlanBindsExactBytes
	// TestTranslatedUploadPlanRejectsPayloadIntegrityMismatch
	// TestTranslatedPrintStartLocalReferenceFailures
	synthetic := convertSyntheticBar(t)
	path := writeTempXcode(t, "synthetic.xcode", synthetic)
	planned, err := planTranslatedUpload(path, "synthetic.xcode", nil, translatedUploadDefaultMaxLen)
	if err != nil {
		t.Fatal(err)
	}
	planned.Size = 1
	planned.SHA256 = "00"
	planned.Report.Size = 1
	planned.Report.SHA256 = "00"
	payload, err := planned.TransmissionPayload()
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(payload, synthetic) {
		t.Fatal("mutable report or plan metadata changed the owned payload")
	}

	mock := newMockPrinter(t)
	code, stdout, stderr := runIntegratedUpload(t, mock, path, "synthetic.xcode", true)
	if code != 0 {
		t.Fatalf("upload exit %d\n%s\n%s", code, stdout, stderr)
	}
	if !strings.Contains(stdout, payloadSHA256(synthetic)) {
		t.Fatalf("integrated upload did not report the owned identity\n%s", stdout)
	}
}

func TestIntegratedRequestOrdering(t *testing.T) {
	synthetic := convertSyntheticBar(t)
	path := writeTempXcode(t, "synthetic.xcode", synthetic)
	mock := newMockPrinter(t)

	code, stdout, stderr := runIntegratedUpload(t, mock, path, "synthetic.xcode", true)
	if code != 0 {
		t.Fatalf("upload exit %d\n%s\n%s", code, stdout, stderr)
	}
	assertExactRequests(t, mock.snapshotRequests(), integratedUploadTrace("synthetic.xcode"))
	if mock.observedStarts() != 0 {
		t.Fatalf("upload start requests %d", mock.observedStarts())
	}

	beforeStart := len(mock.snapshotRequests())
	code, stdout, stderr = runIntegratedStart(t, mock, path, "synthetic.xcode", true)
	if code != 0 {
		t.Fatalf("start exit %d\n%s\n%s", code, stdout, stderr)
	}
	assertExactRequests(t, mock.snapshotRequests()[beforeStart:], integratedStartTrace("synthetic.xcode"))
	if mock.observedStarts() != 1 {
		t.Fatalf("observed start requests %d", mock.observedStarts())
	}
}

func TestIntegratedStartCancellation(t *testing.T) {
	synthetic := convertSyntheticBar(t)
	path := writeTempXcode(t, "synthetic.xcode", synthetic)
	prep := func() *mockPrinter {
		mock := newMockPrinter(t)
		if code, _, stderr := runIntegratedUpload(t, mock, path, "synthetic.xcode", true); code != 0 {
			t.Fatalf("prep %s", stderr)
		}
		mock.resetGetStateHits()
		return mock
	}

	t.Run("initial-readiness", func(t *testing.T) {
		mock := prep()
		hold := make(chan struct{})
		releaseHold(t, hold)
		mock.update(func() { mock.holdGetState = hold })
		result := cancelDuring(t, mock, func() bool {
			return requestSeen(mock, "GET /api/getState")
		}, func(ctx context.Context) translatedStartResult {
			return executeTranslatedPrintStart(ctx, liveTranslatedStartDeps(mock.endpoint()), path, "synthetic.xcode", true)
		})
		if mock.observedStarts() != 0 || result.StartRequests != 0 || result.PrintStartRequested {
			t.Fatalf("initial readiness cancel %+v observed %d", result, mock.observedStarts())
		}
		if result.Outcome != translatedStartNotAttempted {
			t.Fatalf("outcome %s", result.Outcome)
		}
	})

	t.Run("stored-download", func(t *testing.T) {
		mock := prep()
		hold := make(chan struct{})
		releaseHold(t, hold)
		mock.update(func() { mock.holdDownload = hold })
		result := cancelDuring(t, mock, func() bool {
			return requestSeen(mock, "GET /mnt/extsd/xmaker/gcode/synthetic.xcode")
		}, func(ctx context.Context) translatedStartResult {
			return executeTranslatedPrintStart(ctx, liveTranslatedStartDeps(mock.endpoint()), path, "synthetic.xcode", true)
		})
		if mock.observedStarts() != 0 || result.StartRequests != 0 {
			t.Fatalf("download cancel %+v observed %d", result, mock.observedStarts())
		}
	})

	t.Run("final-readiness", func(t *testing.T) {
		mock := prep()
		hold := make(chan struct{})
		releaseHold(t, hold)
		mock.update(func() {
			mock.holdGetState = hold
			mock.holdGetStateFrom = 2
		})
		result := cancelDuring(t, mock, func() bool {
			return countRequests(mock, "GET /api/getState") >= 2
		}, func(ctx context.Context) translatedStartResult {
			return executeTranslatedPrintStart(ctx, liveTranslatedStartDeps(mock.endpoint()), path, "synthetic.xcode", true)
		})
		if mock.observedStarts() != 0 || result.StartRequests != 0 {
			t.Fatalf("final readiness cancel %+v observed %d", result, mock.observedStarts())
		}
	})

	t.Run("before-start-helper", func(t *testing.T) {
		mock := prep()
		ctx, cancel := context.WithCancel(context.Background())
		deps := liveTranslatedStartDeps(mock.endpoint())
		orig := deps.Start
		deps.Start = func(call context.Context, name string) translatedStartCall {
			cancel()
			return orig(call, name)
		}
		result := executeTranslatedPrintStart(ctx, deps, path, "synthetic.xcode", true)
		if mock.observedStarts() != 0 || result.StartRequests != 0 || result.PrintStartRequested {
			t.Fatalf("pre-helper cancel %+v observed %d", result, mock.observedStarts())
		}
		if result.Outcome != translatedStartNotAttempted {
			t.Fatalf("outcome %s", result.Outcome)
		}
	})

	t.Run("after-start-received", func(t *testing.T) {
		mock := prep()
		hold := make(chan struct{})
		seen := make(chan struct{})
		releaseHold(t, hold)
		mock.update(func() {
			mock.holdStart = hold
			mock.startSeen = seen
		})
		ctx, cancel := context.WithCancel(context.Background())
		done := make(chan translatedStartResult, 1)
		go func() {
			done <- executeTranslatedPrintStart(ctx, liveTranslatedStartDeps(mock.endpoint()), path, "synthetic.xcode", true)
		}()
		select {
		case <-seen:
		case <-time.After(5 * time.Second):
			t.Fatal("mock did not receive startPrint")
		}
		cancel()
		var result translatedStartResult
		select {
		case result = <-done:
		case <-time.After(5 * time.Second):
			t.Fatal("canceled start did not return")
		}
		close(hold)
		if mock.observedStarts() != 1 {
			t.Fatalf("observed start requests %d", mock.observedStarts())
		}
		if result.Outcome != translatedStartUncertain || result.StartRequests != 1 || !result.PrintStartRequested {
			t.Fatalf("post-receive cancel %+v", result)
		}
		if mock.observedStarts() != 1 {
			t.Fatal("uncertain start was retried")
		}
	})
}

func TestIntegratedUploadCancellationDuringTransmission(t *testing.T) {
	synthetic := convertSyntheticBar(t)
	path := writeTempXcode(t, "synthetic.xcode", synthetic)
	mock := newMockPrinter(t)
	hold := make(chan struct{})
	seen := make(chan struct{})
	releaseHold(t, hold)
	mock.update(func() {
		mock.holdAfterChunk = 1
		mock.chunkSeen = seen
		mock.holdChunk = hold
	})

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan translatedUploadResult, 1)
	go func() {
		done <- executeTranslatedUpload(ctx, liveTranslatedUploadDeps(mock.endpoint()), path, "synthetic.xcode", true, translatedUploadDefaultMaxLen)
	}()
	select {
	case <-seen:
	case <-time.After(5 * time.Second):
		t.Fatal("mock did not receive an upload chunk")
	}
	cancel()
	var result translatedUploadResult
	select {
	case result = <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("canceled upload did not return")
	}
	close(hold)
	if result.Outcome != translatedUploadUncertain || !result.UploadAttempted {
		t.Fatalf("transmission cancel %+v", result)
	}
	if mock.observedUploads() != 1 || mock.observedStarts() != 0 {
		t.Fatalf("uploads %d starts %d", mock.observedUploads(), mock.observedStarts())
	}
}

func TestStartTranslatedPrintAttemptClassification(t *testing.T) {
	mock := newMockPrinter(t)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	call := startTranslatedPrint(ctx, mock.endpoint(), "synthetic.xcode")
	if call.Attempted || mock.observedStarts() != 0 {
		t.Fatalf("pre-request cancel %+v observed %d", call, mock.observedStarts())
	}

	closed := mock.endpoint()
	closed.APIPort = 1
	call = startTranslatedPrint(context.Background(), closed, "synthetic.xcode")
	if !call.Attempted {
		t.Fatalf("ambiguous transport failure classified as not attempted: %+v", call)
	}
	if mock.observedStarts() != 0 {
		t.Fatalf("closed-port start reached the mock: %d", mock.observedStarts())
	}

	client, err := printer.New(mock.host, mock.apiPort, printer.DefaultTimeout)
	if err != nil {
		t.Fatal(err)
	}
	ex, err := client.StartPrint(context.Background(), "synthetic.xcode")
	if err != nil {
		t.Fatal(err)
	}
	if ex.URL == "" {
		t.Fatal("StartPrint did not construct a URL")
	}
	if mock.observedStarts() != 1 {
		t.Fatalf("observed starts %d", mock.observedStarts())
	}
}

func integratedUploadTrace(name string) []string {
	return []string{
		"GET /api/getState",
		"GET /api/getPrintInfo",
		"GET /api/getFileList",
		"GET /api/getPrintedList",
		"GET /",
		"GET /mnt/extsd/xmaker/gcode/",
		"WS /ws_api",
		"GET /api/getFileList",
		"GET /api/getPrintedList",
		"GET /",
		"GET /mnt/extsd/xmaker/gcode/",
		"GET /mnt/extsd/xmaker/gcode/" + name,
		"GET /api/getState",
		"GET /api/getPrintInfo",
	}
}

func integratedStartTrace(name string) []string {
	return []string{
		"GET /api/getState",
		"GET /api/getPrintInfo",
		"GET /api/getFileList",
		"GET /api/getPrintedList",
		"GET /",
		"GET /mnt/extsd/xmaker/gcode/",
		"GET /api/getFileList",
		"GET /api/getPrintedList",
		"GET /",
		"GET /mnt/extsd/xmaker/gcode/",
		"GET /mnt/extsd/xmaker/gcode/" + name,
		"GET /api/getState",
		"GET /api/getPrintInfo",
		"GET /api/startPrint?Name=" + name,
	}
}

func assertExactRequests(t *testing.T, got, want []string) {
	t.Helper()
	if len(got) != len(want) {
		t.Fatalf("request count %d want %d\n got %v\nwant %v", len(got), len(want), got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("request %d = %q want %q\n got %v", i, got[i], want[i], got)
		}
	}
}

func assertRequestOrder(t *testing.T, got, want []string) {
	t.Helper()
	i := 0
	for _, req := range got {
		if i < len(want) && req == want[i] {
			i++
		}
	}
	if i != len(want) {
		t.Fatalf("request order missing %q at %d\n got %v\nwant %v", want[i], i, got, want)
	}
}

func cancelDuring(t *testing.T, mock *mockPrinter, ready func() bool, run func(context.Context) translatedStartResult) translatedStartResult {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan translatedStartResult, 1)
	go func() { done <- run(ctx) }()
	waitUntil(t, ready)
	cancel()
	releaseMockHolds(mock)
	select {
	case result := <-done:
		return result
	case <-time.After(5 * time.Second):
		t.Fatal("canceled start did not return")
		return translatedStartResult{}
	}
}

func waitUntil(t *testing.T, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("timed out waiting for mock synchronization")
}

func requestSeen(mock *mockPrinter, line string) bool {
	for _, req := range mock.snapshotRequests() {
		if req == line {
			return true
		}
	}
	return false
}

func countRequests(mock *mockPrinter, line string) int {
	n := 0
	for _, req := range mock.snapshotRequests() {
		if req == line {
			n++
		}
	}
	return n
}

func releaseHold(t *testing.T, ch chan struct{}) {
	t.Helper()
	t.Cleanup(func() {
		select {
		case <-ch:
		default:
			close(ch)
		}
	})
}

func releaseMockHolds(mock *mockPrinter) {
	mock.mu.Lock()
	holds := []chan struct{}{mock.holdGetState, mock.holdDownload, mock.holdStart, mock.holdUploadRead, mock.holdChunk}
	mock.mu.Unlock()
	for _, hold := range holds {
		if hold == nil {
			continue
		}
		select {
		case <-hold:
		default:
			close(hold)
		}
	}
}
