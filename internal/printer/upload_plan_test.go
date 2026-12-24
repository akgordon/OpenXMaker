package printer

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestChunkLengthsMatchCountZeroTransfer(t *testing.T) {
	got, err := ChunkLengths(4529828, 1048576)
	if err != nil {
		t.Fatal(err)
	}
	want := []int64{1048576, 1048576, 1048576, 1048576, 335524}
	if len(got) != len(want) {
		t.Fatalf("len %d", len(got))
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("chunk %d = %d, want %d", i, got[i], want[i])
		}
	}
}

func TestChunkLengthsRejectsBadMax(t *testing.T) {
	if _, err := ChunkLengths(10, 0); err == nil {
		t.Fatal("expected error")
	}
}

func TestDeclareTextRejectsComma(t *testing.T) {
	got, err := DeclareText("OpenXMaker_Test_02.xcode", 4529828)
	if err != nil {
		t.Fatal(err)
	}
	if got != "fileUpload,-2,OpenXMaker_Test_02.xcode,4529828,1,1," {
		t.Fatalf("declare = %q", got)
	}
	if _, err := DeclareText("a,b.xcode", 1); err == nil {
		t.Fatal("comma was accepted")
	}
}

func TestChunkMessageKeepsPayloadBytes(t *testing.T) {
	payload := []byte("a,b\r\n\x00W0")
	msg, err := ChunkMessage(1, payload)
	if err != nil {
		t.Fatal(err)
	}
	seq, got, err := SplitChunkMessage(msg)
	if err != nil {
		t.Fatal(err)
	}
	if seq != 1 || string(got) != string(payload) {
		t.Fatalf("seq=%d payload=%q", seq, got)
	}
	if _, _, err := SplitChunkMessage([]byte("fileUpload,1,2,x")); err == nil {
		t.Fatal("short payload accepted")
	}
	if _, err := ChunkMessage(0, payload); err == nil {
		t.Fatal("seq 0 accepted")
	}
}

func TestParseUploadAckRequiresResultAndSeq(t *testing.T) {
	ack, err := ParseUploadAck([]byte(`{"func":"fileUpload","seq":-2,"totalSeq":5,"maxLen":1048576,"result":0,"note":1}`), -2)
	if err != nil {
		t.Fatal(err)
	}
	if ack.TotalSeq == nil || *ack.TotalSeq != 5 || ack.MaxLen == nil || *ack.MaxLen != 1048576 {
		t.Fatalf("%#v", ack)
	}
	if _, ok := ack.Extra["note"]; !ok {
		t.Fatal("extra field dropped")
	}
	if _, err := ParseUploadAck([]byte(`{"func":"fileUpload","seq":-2,"result":-1}`), -2); err == nil {
		t.Fatal("result -1 accepted")
	}
	if _, err := ParseUploadAck([]byte(`{"func":"fileUpload","seq":1,"result":0}`), 2); err == nil {
		t.Fatal("wrong seq accepted")
	}
	if _, err := ParseUploadAck([]byte(`not-json`), -1); err == nil {
		t.Fatal("malformed JSON accepted")
	}
}

func TestCompareContent(t *testing.T) {
	local := []byte("abc\r\n")
	sum, err := CompareContent(local, append([]byte(nil), local...))
	if err != nil || len(sum) != 64 {
		t.Fatalf("sum %q err %v", sum, err)
	}
	if _, err := CompareContent(local, []byte("abc\n")); err == nil {
		t.Fatal("different bytes matched")
	}
}

func TestReadUploadFileKeepsBytes(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "sample.xcode")
	body := []byte("a,b\r\n\x00")
	if err := os.WriteFile(path, body, 0o644); err != nil {
		t.Fatal(err)
	}
	got, err := ReadUploadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != string(body) {
		t.Fatalf("got %q", got)
	}
	if _, err := ReadUploadFile(dir); err == nil {
		t.Fatal("directory accepted")
	}
	if _, err := ReadUploadFile(""); err == nil {
		t.Fatal("empty path accepted")
	}
}

func TestPlanUploadCountZero(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "sample.xcode")
	body := []byte("0123456789")
	if err := os.WriteFile(path, body, 0o644); err != nil {
		t.Fatal(err)
	}
	plan, err := PlanUpload(path, "a.xcode", nil, 4)
	if err != nil {
		t.Fatal(err)
	}
	if plan.Init != "fileUpload,-1,0" || plan.Declare != "fileUpload,-2,a.xcode,10,1,1," || plan.Size != 10 {
		t.Fatalf("%#v", plan)
	}
	if len(plan.Chunks) != 3 || plan.Chunks[0] != 4 || plan.Chunks[2] != 2 {
		t.Fatalf("chunks %v", plan.Chunks)
	}
	if len(plan.SHA256) != 64 {
		t.Fatalf("sha %q", plan.SHA256)
	}
	if _, err := PlanUpload(path, "a.xcode", []string{"a.xcode"}, 4); err == nil {
		t.Fatal("existing name planned")
	}
}

func TestPlanUploadBytesUsesProvidedBuffer(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "sample.xcode")
	body := []byte("0123456789")
	if err := os.WriteFile(path, body, 0o644); err != nil {
		t.Fatal(err)
	}
	held := append([]byte(nil), body...)
	if err := os.WriteFile(path, []byte("changed-bytes"), 0o644); err != nil {
		t.Fatal(err)
	}
	plan, err := PlanUploadBytes(held, "a.xcode", nil, 4)
	if err != nil {
		t.Fatal(err)
	}
	if plan.Init != "fileUpload,-1,0" || plan.Size != 10 || plan.Declare != "fileUpload,-2,a.xcode,10,1,1," {
		t.Fatalf("%#v", plan)
	}
	if len(plan.Chunks) != 3 || plan.Chunks[0] != 4 || plan.Chunks[2] != 2 {
		t.Fatalf("chunks %v", plan.Chunks)
	}
	reread, err := PlanUpload(path, "a.xcode", nil, 4)
	if err != nil {
		t.Fatal(err)
	}
	if reread.Size == plan.Size || reread.SHA256 == plan.SHA256 {
		t.Fatal("path reread unexpectedly matched the earlier buffer")
	}
}

func TestUploadStateFailsClosed(t *testing.T) {
	if err := UploadState(1, 1, 1); err != nil {
		t.Fatal(err)
	}
	for _, sample := range [][3]int{{5, 5, 5}, {1, 2, 2}, {1, 1, 2}, {0, 1, 1}} {
		if err := UploadState(sample[0], sample[1], sample[2]); err == nil {
			t.Fatalf("accepted %v", sample)
		}
	}
}

func TestUploadStateFromJSON(t *testing.T) {
	state := []byte(`{"func":"getState","result":1}`)
	info := []byte(`{"func":"getPrintInfo","result":{"Status":1,"Print_Status":1,"Message":"Printer is ready."}}`)
	if err := UploadStateFromJSON(state, info); err != nil {
		t.Fatal(err)
	}
	blocked := []byte(`{"func":"getPrintInfo","result":{"Status":5,"Print_Status":5,"Message":"File is uploading."}}`)
	err := UploadStateFromJSON(state, blocked)
	if err == nil || !strings.Contains(err.Error(), "power-cycle the printer") {
		t.Fatalf("status 5: %v", err)
	}
	if err := UploadStateFromJSON(state, []byte(`{"func":"getPrintInfo","result":{}}`)); err == nil {
		t.Fatal("missing status accepted")
	}
	if err := UploadStateFromJSON([]byte(`not-json`), info); err == nil {
		t.Fatal("malformed state accepted")
	}
}
