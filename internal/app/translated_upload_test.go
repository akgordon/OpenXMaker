package app

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"openxmaker/internal/gcode"
	"openxmaker/internal/printer"
)

func TestTranslatedUploadSuccessAndOutsideAllowlist(t *testing.T) {
	cube := convertPublicValidBar(t)
	path := writeTempXcode(t, "cube.xcode", cube)
	mock := newTranslatedUploadMock(cube, 4096)
	result := ExecuteTranslatedUpload(context.Background(), mock.deps(t), path, "cube.xcode", true, 4096)
	if result.Outcome != TranslatedUploadStoredVerified || !result.Verified || result.PrintStartRequested {
		t.Fatalf("%+v", result)
	}
	if result.Size != 2159 || result.SHA256 != "2ded1e30129a0a964ba75b4b159e910717ec7a432c8e594906e5c839fb94e6af" {
		t.Fatalf("identity %+v", result)
	}
	if mock.startRequested || mock.uploadCalls != 1 {
		t.Fatalf("start %v uploads %d", mock.startRequested, mock.uploadCalls)
	}
	if string(mock.sock.writes[0]) != "fileUpload,-1,0" {
		t.Fatalf("init %q", mock.sock.writes[0])
	}
	if mock.downloadName != "cube.xcode" || mock.downloadBound != result.Size+1 {
		t.Fatalf("download %s bound %d", mock.downloadName, mock.downloadBound)
	}
	assertTranslatedChunks(t, mock.sock.writes, "cube.xcode", cube, 4096)

	synthetic := convertSyntheticBar(t)
	if err := gcode.ValidateExperimentalFile(synthetic); err == nil {
		t.Fatal("synthetic output must remain outside the fingerprint allowlist")
	}
	synthPath := writeTempXcode(t, "synthetic.xcode", synthetic)
	synthMock := newTranslatedUploadMock(synthetic, 1048576)
	synth := ExecuteTranslatedUpload(context.Background(), synthMock.deps(t), synthPath, "synthetic.xcode", true, 1048576)
	if synth.Outcome != TranslatedUploadStoredVerified || synth.SHA256 == result.SHA256 {
		t.Fatalf("synthetic %+v", synth)
	}
	assertTranslatedChunks(t, synthMock.sock.writes, "synthetic.xcode", synthetic, 1048576)
}

func TestTranslatedUploadPayloadIntegrity(t *testing.T) {
	cube := convertPublicValidBar(t)
	path := writeTempXcode(t, "cube.xcode", cube)
	planned, err := PlanTranslatedUpload(path, "cube.xcode", nil, 4096)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("replaced-after-validation"), 0o644); err != nil {
		t.Fatal(err)
	}
	payload, err := planned.TransmissionPayload()
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(payload, cube) {
		t.Fatal("source replacement changed the verified payload")
	}

	caller := append([]byte(nil), cube...)
	bound, err := BindTranslatedUpload("caller.xcode", "caller.xcode", nil, 4096, caller)
	if err != nil {
		t.Fatal(err)
	}
	caller[0] ^= 0xff
	held, err := bound.TransmissionPayload()
	if err != nil || !bytes.Equal(held, cube) {
		t.Fatal("caller mutation changed the retained payload")
	}
	held[0] ^= 0xff
	again, err := bound.TransmissionPayload()
	if err != nil || !bytes.Equal(again, cube) {
		t.Fatal("returned-buffer mutation changed the retained payload")
	}

	bound.payload[0] ^= 0xff
	if _, err := bound.TransmissionPayload(); err == nil {
		t.Fatal("corrupted retained payload accepted")
	}

	if err := os.WriteFile(path, cube, 0o644); err != nil {
		t.Fatal(err)
	}
	mock := newTranslatedUploadMock(cube, 4096)
	mock.replaceAfterPlan = path
	result := ExecuteTranslatedUpload(context.Background(), mock.deps(t), path, "cube.xcode", true, 4096)
	if result.Outcome != TranslatedUploadStoredVerified {
		t.Fatalf("%+v", result)
	}
	assertTranslatedChunks(t, mock.sock.writes, "cube.xcode", cube, 4096)
}

func TestTranslatedUploadRejectsInconsistentMetadata(t *testing.T) {
	cube := convertPublicValidBar(t)
	planned, err := BindTranslatedUpload("cube.xcode", "cube.xcode", nil, 4096, cube)
	if err != nil {
		t.Fatal(err)
	}
	payload, err := planned.TransmissionPayload()
	if err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		name string
		mut  func(*TranslatedUploadPlan)
	}{
		{"name", func(p *TranslatedUploadPlan) { p.Name = "other.xcode" }},
		{"declare", func(p *TranslatedUploadPlan) { p.Declare = "fileUpload,-2,cube.xcode,1,1,1," }},
		{"size", func(p *TranslatedUploadPlan) { p.Plan.Size = 1 }},
		{"hash", func(p *TranslatedUploadPlan) { p.Plan.SHA256 = "00" }},
		{"chunks", func(p *TranslatedUploadPlan) { p.Chunks = []int64{1} }},
		{"init", func(p *TranslatedUploadPlan) { p.Init = "fileUpload,-1,1" }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			mut := planned
			mut.Chunks = append([]int64(nil), planned.Chunks...)
			mut.Plan.Chunks = append([]int64(nil), planned.Plan.Chunks...)
			tc.mut(&mut)
			if err := verifyTranslatedTransmission(mut, payload, "cube.xcode", 4096); err == nil {
				t.Fatal("inconsistent metadata accepted")
			}
		})
	}
}

func TestTranslatedUploadRejectsInvalidOversizedAndNames(t *testing.T) {
	cube := convertPublicValidBar(t)
	unsafe := bytes.Replace(cube, []byte("M104 S225\r\nM105\r\nG28"), []byte("M140 S1\r\nM105\r\nG28"), 1)
	mock := newTranslatedUploadMock(cube, 4096)
	result := ExecuteTranslatedUpload(context.Background(), mock.deps(t), writeTempXcode(t, "unsafe.xcode", unsafe), "unsafe.xcode", true, 4096)
	if result.Outcome != TranslatedUploadNotAttempted || mock.uploadCalls != 0 {
		t.Fatalf("unsafe %+v calls %d", result, mock.uploadCalls)
	}

	dir := t.TempDir()
	huge := filepath.Join(dir, "huge.xcode")
	if err := os.WriteFile(huge, bytes.Repeat([]byte("A"), gcode.MaxInputBytes+1), 0o644); err != nil {
		t.Fatal(err)
	}
	mock = newTranslatedUploadMock(cube, 4096)
	result = ExecuteTranslatedUpload(context.Background(), mock.deps(t), huge, "huge.xcode", true, 4096)
	if result.Outcome != TranslatedUploadNotAttempted || mock.uploadCalls != 0 || !strings.Contains(result.Message, "exceeds") {
		t.Fatalf("oversized %+v", result)
	}

	path := writeTempXcode(t, "cube.xcode", cube)
	mock = newTranslatedUploadMock(cube, 4096)
	result = ExecuteTranslatedUpload(context.Background(), mock.deps(t), path, "cube.gcode", true, 4096)
	if result.Outcome != TranslatedUploadNotAttempted || mock.uploadCalls != 0 {
		t.Fatalf("invalid name %+v", result)
	}

	mock = newTranslatedUploadMock(cube, 4096)
	mock.names = []string{"cube.xcode"}
	result = ExecuteTranslatedUpload(context.Background(), mock.deps(t), path, "cube.xcode", true, 4096)
	if result.Outcome != TranslatedUploadNotAttempted || mock.uploadCalls != 0 || !strings.Contains(result.Message, "already present") {
		t.Fatalf("duplicate %+v", result)
	}

	mock = newTranslatedUploadMock(cube, 4096)
	result = ExecuteTranslatedUpload(context.Background(), mock.deps(t), path, "cube.xcode", false, 4096)
	if result.Outcome != TranslatedUploadNotAttempted || mock.uploadCalls != 0 || mock.dialCalls != 0 {
		t.Fatalf("unapproved %+v", result)
	}
}

func TestTranslatedUploadReadiness(t *testing.T) {
	cube := convertPublicValidBar(t)
	path := writeTempXcode(t, "cube.xcode", cube)

	idle := newTranslatedUploadMock(cube, 4096)
	if result := ExecuteTranslatedUpload(context.Background(), idle.deps(t), path, "cube.xcode", true, 4096); result.Outcome != TranslatedUploadStoredVerified {
		t.Fatalf("idle %+v", result)
	}
	completed := newTranslatedUploadMock(cube, 4096)
	completed.state = []byte(`{"func":"getState","result":1}`)
	completed.info = []byte(`{"func":"getPrintInfo","result":{"Status":1,"Print_Status":7,"RecoveryPrint":false,"Message":"Printer is ready."}}`)
	if result := ExecuteTranslatedUpload(context.Background(), completed.deps(t), path, "cube.xcode", true, 4096); result.Outcome != TranslatedUploadStoredVerified {
		t.Fatalf("completed %+v", result)
	}

	rejects := []struct {
		name  string
		state string
		info  string
	}{
		{"busy", `{"func":"getState","result":2}`, `{"func":"getPrintInfo","result":{"Status":2,"Print_Status":2,"RecoveryPrint":false}}`},
		{"paused", `{"func":"getState","result":1}`, `{"func":"getPrintInfo","result":{"Status":1,"Print_Status":3,"RecoveryPrint":false}}`},
		{"recovery", `{"func":"getState","result":1}`, `{"func":"getPrintInfo","result":{"Status":1,"Print_Status":1,"RecoveryPrint":true}}`},
		{"fault", `{"func":"getState","result":0}`, `{"func":"getPrintInfo","result":{"Status":0,"Print_Status":0,"RecoveryPrint":false}}`},
		{"unknown", `{"func":"getState","result":1}`, `{"func":"getPrintInfo","result":{"Status":1,"Print_Status":4,"RecoveryPrint":false}}`},
		{"status5", `{"func":"getState","result":5}`, `{"func":"getPrintInfo","result":{"Status":5,"Print_Status":5,"RecoveryPrint":false}}`},
		{"inconsistent", `{"func":"getState","result":1}`, `{"func":"getPrintInfo","result":{"Status":2,"Print_Status":1,"RecoveryPrint":false}}`},
		{"message-only", `{"func":"getState","result":2}`, `{"func":"getPrintInfo","result":{"Status":2,"Print_Status":2,"Message":"Printer is ready."}}`},
	}
	for _, tc := range rejects {
		t.Run(tc.name, func(t *testing.T) {
			mock := newTranslatedUploadMock(cube, 4096)
			mock.state = []byte(tc.state)
			mock.info = []byte(tc.info)
			result := ExecuteTranslatedUpload(context.Background(), mock.deps(t), path, "cube.xcode", true, 4096)
			if result.Outcome != TranslatedUploadNotAttempted || mock.uploadCalls != 0 {
				t.Fatalf("%s %+v calls %d", tc.name, result, mock.uploadCalls)
			}
		})
	}

	failedStatus := newTranslatedUploadMock(cube, 4096)
	failedStatus.statusErr = fmt.Errorf("status request failed")
	result := ExecuteTranslatedUpload(context.Background(), failedStatus.deps(t), path, "cube.xcode", true, 4096)
	if result.Outcome != TranslatedUploadNotAttempted || failedStatus.uploadCalls != 0 {
		t.Fatalf("status failure %+v", result)
	}
	failedList := newTranslatedUploadMock(cube, 4096)
	failedList.listErr = fmt.Errorf("inventory request failed")
	result = ExecuteTranslatedUpload(context.Background(), failedList.deps(t), path, "cube.xcode", true, 4096)
	if result.Outcome != TranslatedUploadNotAttempted || failedList.uploadCalls != 0 {
		t.Fatalf("inventory failure %+v", result)
	}
}

func TestTranslatedUploadProtocolFailures(t *testing.T) {
	cube := convertPublicValidBar(t)
	path := writeTempXcode(t, "cube.xcode", cube)

	ack := newTranslatedUploadMock(cube, 4096)
	ack.sock.reads[0] = []byte(`{"func":"fileUpload","seq":-1,"result":-1}`)
	result := ExecuteTranslatedUpload(context.Background(), ack.deps(t), path, "cube.xcode", true, 4096)
	if result.Outcome != TranslatedUploadUncertain || ack.uploadCalls != 1 || result.PrintStartRequested {
		t.Fatalf("ack %+v calls %d", result, ack.uploadCalls)
	}

	interrupt := newTranslatedUploadMock(cube, 4096)
	interrupt.sock.reads = interrupt.sock.reads[:1]
	result = ExecuteTranslatedUpload(context.Background(), interrupt.deps(t), path, "cube.xcode", true, 4096)
	if result.Outcome != TranslatedUploadUncertain || interrupt.uploadCalls != 1 {
		t.Fatalf("interrupt %+v calls %d", result, interrupt.uploadCalls)
	}

	retry := newTranslatedUploadMock(cube, 4096)
	retry.sock.reads = nil
	result = ExecuteTranslatedUpload(context.Background(), retry.deps(t), path, "cube.xcode", true, 4096)
	if result.Outcome != TranslatedUploadUncertain || retry.uploadCalls != 1 || retry.dialCalls != 1 {
		t.Fatalf("retry %+v uploads %d dials %d", result, retry.uploadCalls, retry.dialCalls)
	}
}

func TestTranslatedUploadDownloadVerification(t *testing.T) {
	cube := convertPublicValidBar(t)
	path := writeTempXcode(t, "cube.xcode", cube)

	ok := newTranslatedUploadMock(cube, 4096)
	result := ExecuteTranslatedUpload(context.Background(), ok.deps(t), path, "cube.xcode", true, 4096)
	if result.Outcome != TranslatedUploadStoredVerified || !result.Verified {
		t.Fatalf("verified %+v", result)
	}

	fail := newTranslatedUploadMock(cube, 4096)
	fail.downloadErr = fmt.Errorf("download failed")
	result = ExecuteTranslatedUpload(context.Background(), fail.deps(t), path, "cube.xcode", true, 4096)
	if result.Outcome != TranslatedUploadStoredUnverified || result.Verified {
		t.Fatalf("download failure %+v", result)
	}

	trunc := newTranslatedUploadMock(cube, 4096)
	trunc.download = cube[:len(cube)/2]
	result = ExecuteTranslatedUpload(context.Background(), trunc.deps(t), path, "cube.xcode", true, 4096)
	if result.Outcome != TranslatedUploadStoredUnverified || result.Verified {
		t.Fatalf("truncated %+v", result)
	}

	over := newTranslatedUploadMock(cube, 4096)
	over.download = append(append([]byte(nil), cube...), 'x')
	result = ExecuteTranslatedUpload(context.Background(), over.deps(t), path, "cube.xcode", true, 4096)
	if result.Outcome != TranslatedUploadStoredUnverified || result.Verified {
		t.Fatalf("oversized download %+v", result)
	}

	diff := newTranslatedUploadMock(cube, 4096)
	changed := append([]byte(nil), cube...)
	changed[len(changed)-3] ^= 0xff
	diff.download = changed
	result = ExecuteTranslatedUpload(context.Background(), diff.deps(t), path, "cube.xcode", true, 4096)
	if result.Outcome != TranslatedUploadStoredUnverified || result.Verified {
		t.Fatalf("hash mismatch %+v", result)
	}
}

func TestTranslatedUploadStatus5AfterStore(t *testing.T) {
	cube := convertPublicValidBar(t)
	path := writeTempXcode(t, "cube.xcode", cube)
	mock := newTranslatedUploadMock(cube, 4096)
	mock.postState = []byte(`{"func":"getState","result":5}`)
	mock.postInfo = []byte(`{"func":"getPrintInfo","result":{"Status":5,"Print_Status":5,"RecoveryPrint":false,"Message":"File is uploading."}}`)
	result := ExecuteTranslatedUpload(context.Background(), mock.deps(t), path, "cube.xcode", true, 4096)
	if result.Outcome != TranslatedUploadStoredVerified || !result.Verified || !result.Status5 {
		t.Fatalf("%+v", result)
	}
	if !strings.Contains(result.Message, "operator recovery may be required") || mock.uploadCalls != 1 || mock.startRequested {
		t.Fatalf("status 5 handling %+v uploads %d", result, mock.uploadCalls)
	}

	unverified := newTranslatedUploadMock(cube, 4096)
	unverified.downloadErr = fmt.Errorf("download failed")
	unverified.postState = mock.postState
	unverified.postInfo = mock.postInfo
	result = ExecuteTranslatedUpload(context.Background(), unverified.deps(t), path, "cube.xcode", true, 4096)
	if result.Outcome != TranslatedUploadStoredUnverified || result.Verified || !result.Status5 || unverified.uploadCalls != 1 {
		t.Fatalf("status 5 unverified %+v", result)
	}
}

type translatedUploadMock struct {
	payload          []byte
	download         []byte
	downloadErr      error
	downloadName     string
	downloadBound    int64
	names            []string
	state            []byte
	info             []byte
	postState        []byte
	postInfo         []byte
	statusErr        error
	postStatusErr    error
	listErr          error
	statusCalls      int
	uploadCalls      int
	dialCalls        int
	startRequested   bool
	replaceAfterPlan string
	sock             *sendSocket
}

func newTranslatedUploadMock(payload []byte, maxLen int64) *translatedUploadMock {
	chunks, err := printer.ChunkLengths(int64(len(payload)), maxLen)
	if err != nil {
		panic(err)
	}
	reads := [][]byte{
		[]byte(`{"func":"fileUpload","seq":-1,"result":0}`),
		[]byte(fmt.Sprintf(`{"func":"fileUpload","seq":-2,"totalSeq":%d,"maxLen":%d,"result":0}`, len(chunks), maxLen)),
	}
	for i := range chunks {
		reads = append(reads, []byte(fmt.Sprintf(`{"func":"fileUpload","seq":%d,"totalSeq":%d,"result":0}`, i+1, len(chunks))))
	}
	return &translatedUploadMock{
		payload:  append([]byte(nil), payload...),
		download: append([]byte(nil), payload...),
		state:    []byte(`{"func":"getState","result":1}`),
		info:     []byte(`{"func":"getPrintInfo","result":{"Status":1,"Print_Status":1,"RecoveryPrint":false,"Message":"Printer is ready."}}`),
		sock:     &sendSocket{reads: reads},
	}
}

func (m *translatedUploadMock) deps(t *testing.T) TranslatedUploadDeps {
	t.Helper()
	return TranslatedUploadDeps{
		Status: func(context.Context) ([]byte, []byte, error) {
			m.statusCalls++
			if m.statusErr != nil {
				return nil, nil, m.statusErr
			}
			if m.statusCalls > 1 && m.postStatusErr != nil {
				return nil, nil, m.postStatusErr
			}
			if m.statusCalls > 1 && m.postState != nil {
				return m.postState, m.postInfo, nil
			}
			return m.state, m.info, nil
		},
		List: func(context.Context) ([]string, error) {
			if m.listErr != nil {
				return nil, m.listErr
			}
			return append([]string(nil), m.names...), nil
		},
		Dial: func(context.Context) (printer.TextSocket, error) {
			m.dialCalls++
			m.uploadCalls++
			if m.replaceAfterPlan != "" {
				_ = os.WriteFile(m.replaceAfterPlan, []byte("replaced-during-upload"), 0o644)
			}
			return m.sock, nil
		},
		Download: func(_ context.Context, name string, bound int64) ([]byte, error) {
			m.downloadName = name
			m.downloadBound = bound
			if m.downloadErr != nil {
				return nil, m.downloadErr
			}
			return append([]byte(nil), m.download...), nil
		},
		Start: func(context.Context, string) error {
			m.startRequested = true
			t.Fatal("print start requested")
			return nil
		},
	}
}

func assertTranslatedChunks(t *testing.T, writes [][]byte, name string, payload []byte, maxLen int64) {
	t.Helper()
	if len(writes) < 3 || string(writes[0]) != "fileUpload,-1,0" {
		t.Fatalf("writes %d init %q", len(writes), writes[0])
	}
	wantDeclare := fmt.Sprintf("fileUpload,-2,%s,%d,1,1,", name, len(payload))
	if string(writes[1]) != wantDeclare {
		t.Fatalf("declare %q want %q", writes[1], wantDeclare)
	}
	chunks, err := printer.ChunkLengths(int64(len(payload)), maxLen)
	if err != nil {
		t.Fatal(err)
	}
	if len(writes) != 2+len(chunks) {
		t.Fatalf("write count %d chunks %d", len(writes), len(chunks))
	}
	offset := 0
	for i, n := range chunks {
		seq, got, err := printer.SplitChunkMessage(writes[i+2])
		if err != nil || seq != i+1 || !bytes.Equal(got, payload[offset:offset+int(n)]) {
			t.Fatalf("chunk %d seq %d err %v", i+1, seq, err)
		}
		offset += int(n)
	}
}
