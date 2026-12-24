package app

import (
	"bytes"
	"context"
	"errors"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"openxmaker/internal/gcode"
	"openxmaker/internal/printer"
)

func TestTranslatedPrintStartSuccessOutsideAllowlist(t *testing.T) {
	synthetic := convertSyntheticBar(t)
	if err := gcode.ValidateExperimentalFile(synthetic); err == nil {
		t.Fatal("synthetic output must remain outside the fingerprint allowlist")
	}
	path := writeTempXcode(t, "synthetic.xcode", synthetic)
	mock := newTranslatedStartMock(synthetic, "synthetic.xcode")
	result := ExecuteTranslatedPrintStart(context.Background(), mock.deps(), path, "synthetic.xcode", true)
	if result.Outcome != TranslatedStartAcknowledged || !result.Verified || result.StartRequests != 1 || mock.startCalls != 1 {
		t.Fatalf("%+v starts %d", result, mock.startCalls)
	}
	if result.Class != PrintClassTranslated || result.SHA256 != PayloadSHA256(synthetic) {
		t.Fatalf("identity %+v", result)
	}
	if !strings.Contains(result.Message, "not proof that printing completed") || !strings.Contains(result.Message, "not atomically bound") {
		t.Fatalf("message %q", result.Message)
	}
	want := []string{"status", "list", "download", "status", "start"}
	if strings.Join(mock.order, ",") != strings.Join(want, ",") {
		t.Fatalf("order %v", mock.order)
	}

	mock.info = []byte(`{"func":"getPrintInfo","result":{"Status":1,"Print_Status":7,"RecoveryPrint":false,"Message":"Printer is ready."}}`)
	mock.order = nil
	mock.startCalls = 0
	mock.statusCalls = 0
	completed := ExecuteTranslatedPrintStart(context.Background(), mock.deps(), path, "synthetic.xcode", true)
	if completed.Outcome != TranslatedStartAcknowledged || mock.startCalls != 1 {
		t.Fatalf("completed %+v starts %d", completed, mock.startCalls)
	}
}

func TestTranslatedPrintStartAfterSimulatedPowerCycle(t *testing.T) {
	synthetic := convertSyntheticBar(t)
	path := writeTempXcode(t, "synthetic.xcode", synthetic)
	mock := newTranslatedStartMock(synthetic, "synthetic.xcode")
	mock.state = []byte(`{"func":"getState","result":5}`)
	mock.info = []byte(`{"func":"getPrintInfo","result":{"Status":5,"Print_Status":5}}`)
	blocked := ExecuteTranslatedPrintStart(context.Background(), mock.deps(), path, "synthetic.xcode", true)
	if blocked.Outcome != TranslatedStartNotAttempted || mock.startCalls != 0 {
		t.Fatalf("status 5 %+v starts %d", blocked, mock.startCalls)
	}

	mock.state = []byte(`{"func":"getState","result":1}`)
	mock.info = []byte(`{"func":"getPrintInfo","result":{"Status":1,"Print_Status":1,"RecoveryPrint":false}}`)
	mock.order = nil
	mock.statusCalls = 0
	started := ExecuteTranslatedPrintStart(context.Background(), mock.deps(), path, "synthetic.xcode", true)
	if started.Outcome != TranslatedStartAcknowledged || !started.Verified || mock.startCalls != 1 {
		t.Fatalf("after power cycle %+v starts %d", started, mock.startCalls)
	}
}

func TestTranslatedPrintStartLocalReferenceFailures(t *testing.T) {
	synthetic := convertSyntheticBar(t)
	path := writeTempXcode(t, "synthetic.xcode", synthetic)
	mock := newTranslatedStartMock(synthetic, "synthetic.xcode")

	if result := ExecuteTranslatedPrintStart(context.Background(), mock.deps(), path, "synthetic.xcode", false); result.Outcome != TranslatedStartNotAttempted || mock.startCalls != 0 {
		t.Fatalf("approval %+v", result)
	}
	if result := ExecuteTranslatedPrintStart(context.Background(), mock.deps(), "", "synthetic.xcode", true); result.Outcome != TranslatedStartNotAttempted || mock.startCalls != 0 {
		t.Fatalf("missing reference %+v", result)
	}
	if result := ExecuteTranslatedPrintStart(context.Background(), mock.deps(), path, "bad/name.xcode", true); result.Outcome != TranslatedStartNotAttempted || mock.startCalls != 0 {
		t.Fatalf("invalid name %+v", result)
	}
	invalid := writeTempXcode(t, "invalid.xcode", []byte("not-xcode"))
	if result := ExecuteTranslatedPrintStart(context.Background(), mock.deps(), invalid, "invalid.xcode", true); result.Outcome != TranslatedStartNotAttempted || mock.startCalls != 0 {
		t.Fatalf("invalid xcode %+v", result)
	}
	huge := filepath.Join(t.TempDir(), "huge.xcode")
	if err := os.WriteFile(huge, bytes.Repeat([]byte("A"), gcode.MaxInputBytes+1), 0o644); err != nil {
		t.Fatal(err)
	}
	if result := ExecuteTranslatedPrintStart(context.Background(), mock.deps(), huge, "huge.xcode", true); result.Outcome != TranslatedStartNotAttempted || mock.startCalls != 0 {
		t.Fatalf("oversized %+v", result)
	}

	ref, err := BindTranslatedPrintReference(path, "synthetic.xcode", synthetic)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("replaced-after-validation"), 0o644); err != nil {
		t.Fatal(err)
	}
	owned, err := ref.ownedCopy()
	if err != nil || !bytes.Equal(owned, synthetic) {
		t.Fatal("source replacement changed the retained reference")
	}

	caller := append([]byte(nil), synthetic...)
	bound, err := BindTranslatedPrintReference("caller.xcode", "caller.xcode", caller)
	if err != nil {
		t.Fatal(err)
	}
	caller[0] ^= 0xff
	held, err := bound.ownedCopy()
	if err != nil || !bytes.Equal(held, synthetic) {
		t.Fatal("caller mutation changed the retained reference")
	}
	held[0] ^= 0xff
	again, err := bound.ownedCopy()
	if err != nil || !bytes.Equal(again, synthetic) {
		t.Fatal("returned-buffer mutation changed the retained reference")
	}
	bound.payload[0] ^= 0xff
	if _, err := bound.ownedCopy(); err == nil {
		t.Fatal("corrupted retained reference accepted")
	}
	bound.validatedSHA256 = "00"
	if _, err := bound.ownedCopy(); err == nil {
		t.Fatal("inconsistent identity accepted")
	}
}

func TestTranslatedPrintStartStoredFileFailures(t *testing.T) {
	synthetic := convertSyntheticBar(t)
	path := writeTempXcode(t, "synthetic.xcode", synthetic)

	missing := newTranslatedStartMock(synthetic, "synthetic.xcode")
	missing.names = []string{"other.xcode"}
	if result := ExecuteTranslatedPrintStart(context.Background(), missing.deps(), path, "synthetic.xcode", true); result.Outcome != TranslatedStartNotAttempted || missing.startCalls != 0 {
		t.Fatalf("missing inventory %+v", result)
	}

	fail := newTranslatedStartMock(synthetic, "synthetic.xcode")
	fail.downloadErr = errors.New("download failed")
	if result := ExecuteTranslatedPrintStart(context.Background(), fail.deps(), path, "synthetic.xcode", true); result.Outcome != TranslatedStartNotAttempted || fail.startCalls != 0 {
		t.Fatalf("download failure %+v", result)
	}

	wrongName := newTranslatedStartMock(synthetic, "synthetic.xcode")
	wrongName.downloadName = "other.xcode"
	if result := ExecuteTranslatedPrintStart(context.Background(), wrongName.deps(), path, "synthetic.xcode", true); result.Outcome != TranslatedStartNotAttempted || wrongName.startCalls != 0 {
		t.Fatalf("wrong filename %+v", result)
	}

	trunc := newTranslatedStartMock(synthetic, "synthetic.xcode")
	trunc.download = synthetic[:len(synthetic)/2]
	if result := ExecuteTranslatedPrintStart(context.Background(), trunc.deps(), path, "synthetic.xcode", true); result.Outcome != TranslatedStartNotAttempted || trunc.startCalls != 0 {
		t.Fatalf("truncated %+v", result)
	}

	over := newTranslatedStartMock(synthetic, "synthetic.xcode")
	over.download = append(append([]byte(nil), synthetic...), 'x')
	if result := ExecuteTranslatedPrintStart(context.Background(), over.deps(), path, "synthetic.xcode", true); result.Outcome != TranslatedStartNotAttempted || over.startCalls != 0 {
		t.Fatalf("oversized %+v", result)
	}

	changed := append([]byte(nil), synthetic...)
	changed[len(changed)-3] ^= 0xff
	same := newTranslatedStartMock(synthetic, "synthetic.xcode")
	same.download = changed
	if result := ExecuteTranslatedPrintStart(context.Background(), same.deps(), path, "synthetic.xcode", true); result.Outcome != TranslatedStartNotAttempted || same.startCalls != 0 {
		t.Fatalf("same-size %+v", result)
	}

	otherValid := convertPublicValidBar(t)
	diff := newTranslatedStartMock(synthetic, "synthetic.xcode")
	diff.download = otherValid
	if result := ExecuteTranslatedPrintStart(context.Background(), diff.deps(), path, "synthetic.xcode", true); result.Outcome != TranslatedStartNotAttempted || diff.startCalls != 0 {
		t.Fatalf("different hash %+v", result)
	}
}

func TestTranslatedPrintStartHTTPDownloadAdapter(t *testing.T) {
	root := isolateTranslatedTempDir(t)
	cube := convertPublicValidBar(t)
	sum := PayloadSHA256(cube)
	ok := newTranslatedHTTPFixture(t, cube, cube, int64(len(cube)))
	body, err := DownloadStoredTranslatedStartFile(context.Background(), "127.0.0.1", fixturePort(t, ok), fixturePort(t, ok), printer.DefaultDownloadTimeout, "cube.xcode", int64(len(cube)), sum)
	if err != nil || !bytes.Equal(body, cube) {
		t.Fatalf("download %v", err)
	}
	if leftovers := tempTranslatedDownloads(t, root); leftovers != 0 {
		t.Fatalf("temp leftovers %d", leftovers)
	}

	trunc := newTranslatedHTTPFixture(t, cube, cube[:len(cube)/2], int64(len(cube)/2))
	if _, err := DownloadStoredTranslatedStartFile(context.Background(), "127.0.0.1", fixturePort(t, trunc), fixturePort(t, trunc), printer.DefaultDownloadTimeout, "cube.xcode", int64(len(cube)), sum); err == nil {
		t.Fatal("truncated download accepted")
	}
	overBody := append(append([]byte(nil), cube...), 'x', 'y')
	over := newTranslatedHTTPFixture(t, cube, overBody, int64(len(overBody)))
	if _, err := DownloadStoredTranslatedStartFile(context.Background(), "127.0.0.1", fixturePort(t, over), fixturePort(t, over), printer.DefaultDownloadTimeout, "cube.xcode", int64(len(cube)), sum); err == nil {
		t.Fatal("oversized download accepted")
	}
	changed := append([]byte(nil), cube...)
	changed[len(changed)-3] ^= 0xff
	same := newTranslatedHTTPFixture(t, cube, changed, int64(len(changed)))
	if _, err := DownloadStoredTranslatedStartFile(context.Background(), "127.0.0.1", fixturePort(t, same), fixturePort(t, same), printer.DefaultDownloadTimeout, "cube.xcode", int64(len(cube)), sum); err == nil {
		t.Fatal("same-size modified download accepted")
	}
	redirect := newTranslatedHTTPFixture(t, cube, cube, int64(len(cube)))
	redirect.redirect = true
	if _, err := DownloadStoredTranslatedStartFile(context.Background(), "127.0.0.1", fixturePort(t, redirect), fixturePort(t, redirect), printer.DefaultDownloadTimeout, "cube.xcode", int64(len(cube)), sum); err == nil {
		t.Fatal("redirect accepted")
	}
	if leftovers := tempTranslatedDownloads(t, root); leftovers != 0 {
		t.Fatalf("temp leftovers after failures %d", leftovers)
	}
}

func TestTranslatedPrintStartReadinessFailures(t *testing.T) {
	synthetic := convertSyntheticBar(t)
	path := writeTempXcode(t, "synthetic.xcode", synthetic)
	cases := []struct {
		name  string
		state string
		info  string
	}{
		{"printing", `{"func":"getState","result":2}`, `{"func":"getPrintInfo","result":{"Status":2,"Print_Status":2}}`},
		{"paused", `{"func":"getState","result":1}`, `{"func":"getPrintInfo","result":{"Status":1,"Print_Status":3}}`},
		{"recovery", `{"func":"getState","result":1}`, `{"func":"getPrintInfo","result":{"Status":1,"Print_Status":1,"RecoveryPrint":true}}`},
		{"fault", `{"func":"getState","result":4}`, `{"func":"getPrintInfo","result":{"Status":4,"Print_Status":4}}`},
		{"status5", `{"func":"getState","result":5}`, `{"func":"getPrintInfo","result":{"Status":5,"Print_Status":5}}`},
		{"unknown", `{"func":"getState","result":9}`, `{"func":"getPrintInfo","result":{"Status":9,"Print_Status":9}}`},
		{"malformed", `{`, `{"func":"getPrintInfo","result":{"Status":1,"Print_Status":1}}`},
		{"duplicate", `{"func":"getState","result":1,"result":1}`, `{"func":"getPrintInfo","result":{"Status":1,"Print_Status":1}}`},
		{"conflict", `{"func":"getState","result":1,"Result":2}`, `{"func":"getPrintInfo","result":{"Status":1,"Print_Status":1}}`},
		{"null", `{"func":"getState","result":null}`, `{"func":"getPrintInfo","result":{"Status":1,"Print_Status":1}}`},
		{"typed", `{"func":"getState","result":"1"}`, `{"func":"getPrintInfo","result":{"Status":1,"Print_Status":1}}`},
		{"large", `{"func":"getState","result":4294967297}`, `{"func":"getPrintInfo","result":{"Status":1,"Print_Status":1}}`},
		{"trailing", `{"func":"getState","result":1}{`, `{"func":"getPrintInfo","result":{"Status":1,"Print_Status":1}}`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			mock := newTranslatedStartMock(synthetic, "synthetic.xcode")
			mock.state = []byte(tc.state)
			mock.info = []byte(tc.info)
			result := ExecuteTranslatedPrintStart(context.Background(), mock.deps(), path, "synthetic.xcode", true)
			if result.Outcome != TranslatedStartNotAttempted || mock.startCalls != 0 {
				t.Fatalf("%s %+v starts %d", tc.name, result, mock.startCalls)
			}
		})
	}

	failed := newTranslatedStartMock(synthetic, "synthetic.xcode")
	failed.statusErr = errors.New("status failed")
	if result := ExecuteTranslatedPrintStart(context.Background(), failed.deps(), path, "synthetic.xcode", true); result.Outcome != TranslatedStartNotAttempted || failed.startCalls != 0 {
		t.Fatalf("status failure %+v", result)
	}

	changed := newTranslatedStartMock(synthetic, "synthetic.xcode")
	changed.postState = []byte(`{"func":"getState","result":2}`)
	changed.postInfo = []byte(`{"func":"getPrintInfo","result":{"Status":2,"Print_Status":2}}`)
	result := ExecuteTranslatedPrintStart(context.Background(), changed.deps(), path, "synthetic.xcode", true)
	if result.Outcome != TranslatedStartNotAttempted || !result.Verified || changed.startCalls != 0 {
		t.Fatalf("readiness change %+v starts %d", result, changed.startCalls)
	}
}

func TestTranslatedPrintStartProtocolFailures(t *testing.T) {
	synthetic := convertSyntheticBar(t)
	path := writeTempXcode(t, "synthetic.xcode", synthetic)

	rejected := newTranslatedStartMock(synthetic, "synthetic.xcode")
	rejected.startAck = printer.StartAck{Outcome: printer.StartAckUncertain, Message: "unrecognized nonzero start acknowledgement"}
	rejected.startErr = errors.New("start print outcome uncertain: unrecognized nonzero start acknowledgement")
	result := ExecuteTranslatedPrintStart(context.Background(), rejected.deps(), path, "synthetic.xcode", true)
	if result.Outcome != TranslatedStartUncertain || rejected.startCalls != 1 || !strings.Contains(result.Message, TranslatedStartNoRetry) {
		t.Fatalf("nonzero %+v starts %d", result, rejected.startCalls)
	}

	malformed := newTranslatedStartMock(synthetic, "synthetic.xcode")
	malformed.startAck = printer.StartAck{Outcome: printer.StartAckUncertain, Message: "response is not JSON"}
	malformed.startErr = errors.New("start print outcome uncertain: response is not JSON")
	result = ExecuteTranslatedPrintStart(context.Background(), malformed.deps(), path, "synthetic.xcode", true)
	if result.Outcome != TranslatedStartUncertain || malformed.startCalls != 1 {
		t.Fatalf("malformed %+v", result)
	}

	interrupted := newTranslatedStartMock(synthetic, "synthetic.xcode")
	interrupted.startAck = printer.StartAck{Outcome: printer.StartAckUncertain}
	interrupted.startErr = errors.New("connection reset")
	result = ExecuteTranslatedPrintStart(context.Background(), interrupted.deps(), path, "synthetic.xcode", true)
	if result.Outcome != TranslatedStartUncertain || interrupted.startCalls != 1 || !strings.Contains(result.Message, TranslatedStartNoRetry) {
		t.Fatalf("interrupted %+v starts %d", result, interrupted.startCalls)
	}

	canceled := newTranslatedStartMock(synthetic, "synthetic.xcode")
	canceled.startAttempted = false
	canceled.startErr = context.Canceled
	result = ExecuteTranslatedPrintStart(context.Background(), canceled.deps(), path, "synthetic.xcode", true)
	if result.Outcome != TranslatedStartNotAttempted || canceled.startCalls != 1 || result.StartRequests != 0 {
		t.Fatalf("canceled %+v", result)
	}
}

type translatedStartMock struct {
	payload        []byte
	download       []byte
	downloadErr    error
	downloadName   string
	names          []string
	state          []byte
	info           []byte
	postState      []byte
	postInfo       []byte
	statusErr      error
	startErr       error
	startAck       printer.StartAck
	startAttempted bool
	statusCalls    int
	startCalls     int
	order          []string
}

func newTranslatedStartMock(payload []byte, name string) *translatedStartMock {
	return &translatedStartMock{
		payload:        append([]byte(nil), payload...),
		download:       append([]byte(nil), payload...),
		names:          []string{name},
		state:          []byte(`{"func":"getState","result":1}`),
		info:           []byte(`{"func":"getPrintInfo","result":{"Status":1,"Print_Status":1,"RecoveryPrint":false,"Message":"Printer is ready."}}`),
		startAck:       printer.StartAck{Outcome: printer.StartAckAcknowledged, Message: "Start print done."},
		startAttempted: true,
	}
}

func (m *translatedStartMock) deps() TranslatedStartDeps {
	return TranslatedStartDeps{
		Status: func(context.Context) ([]byte, []byte, error) {
			m.order = append(m.order, "status")
			m.statusCalls++
			if m.statusErr != nil {
				return nil, nil, m.statusErr
			}
			if m.statusCalls > 1 && m.postState != nil {
				return m.postState, m.postInfo, nil
			}
			return m.state, m.info, nil
		},
		List: func(context.Context) ([]string, error) {
			m.order = append(m.order, "list")
			return append([]string(nil), m.names...), nil
		},
		Download: func(_ context.Context, name string, size int64, sum string) ([]byte, error) {
			m.order = append(m.order, "download")
			if m.downloadErr != nil {
				return nil, m.downloadErr
			}
			if m.downloadName != "" && m.downloadName != name {
				return nil, errors.New("downloaded name does not match")
			}
			if size != int64(len(m.payload)) || sum != PayloadSHA256(m.payload) {
				return nil, errors.New("download identity was not the authoritative reference")
			}
			return append([]byte(nil), m.download...), nil
		},
		Start: func(context.Context, string) TranslatedStartCall {
			m.order = append(m.order, "start")
			m.startCalls++
			return TranslatedStartCall{Attempted: m.startAttempted, Ack: m.startAck, Err: m.startErr}
		},
	}
}

func fixturePort(t *testing.T, f *translatedHTTPFixture) int {
	t.Helper()
	_, portText, err := net.SplitHostPort(f.server.Listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	port, err := strconv.Atoi(portText)
	if err != nil {
		t.Fatal(err)
	}
	return port
}
