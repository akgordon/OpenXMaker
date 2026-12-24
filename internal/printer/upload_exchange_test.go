package printer

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/gorilla/websocket"
)

type scriptSocket struct {
	writes [][]byte
	reads  [][]byte
	readN  int
	closed int
}

func (s *scriptSocket) WriteMessage(kind int, data []byte) error {
	if kind != websocket.TextMessage {
		return fmt.Errorf("kind %d", kind)
	}
	s.writes = append(s.writes, append([]byte(nil), data...))
	return nil
}

func (s *scriptSocket) ReadMessage() (int, []byte, error) {
	if s.readN >= len(s.reads) {
		return 0, nil, fmt.Errorf("unexpected read")
	}
	raw := s.reads[s.readN]
	s.readN++
	return websocket.TextMessage, raw, nil
}

func (s *scriptSocket) Close() error {
	s.closed++
	return nil
}

func TestExchangeUploadCountZero(t *testing.T) {
	file := []byte("abc,def\r\n\x00")
	sock := &scriptSocket{reads: [][]byte{
		[]byte(`{"func":"fileUpload","seq":-1,"result":0}`),
		[]byte(`{"func":"fileUpload","seq":-2,"totalSeq":1,"maxLen":1048576,"result":0}`),
		[]byte(`{"func":"fileUpload","seq":1,"totalSeq":1,"result":0}`),
	}}
	if err := ExchangeUpload(context.Background(), true, sock, "OpenXMaker_Test_02.xcode", file, nil); err != nil {
		t.Fatal(err)
	}
	if len(sock.writes) != 3 {
		t.Fatalf("writes %d", len(sock.writes))
	}
	if string(sock.writes[0]) != UploadInitText {
		t.Fatalf("init %q", sock.writes[0])
	}
	if string(sock.writes[1]) != "fileUpload,-2,OpenXMaker_Test_02.xcode,10,1,1," {
		t.Fatalf("declare %q", sock.writes[1])
	}
	seq, payload, err := SplitChunkMessage(sock.writes[2])
	if err != nil || seq != 1 || !bytes.Equal(payload, file) {
		t.Fatalf("chunk seq=%d err=%v payload=%q", seq, err, payload)
	}
	if sock.closed != 1 {
		t.Fatalf("closed %d", sock.closed)
	}
}

func TestExchangeUploadRejectsBadChunkSeq(t *testing.T) {
	sock := &scriptSocket{reads: [][]byte{
		[]byte(`{"func":"fileUpload","seq":-1,"result":0}`),
		[]byte(`{"func":"fileUpload","seq":-2,"totalSeq":1,"maxLen":8,"result":0}`),
		[]byte(`{"func":"fileUpload","seq":9,"totalSeq":1,"result":0}`),
	}}
	err := ExchangeUpload(context.Background(), true, sock, "a.xcode", []byte("01234567"), nil)
	if err == nil {
		t.Fatal("bad seq accepted")
	}
	if len(sock.writes) != 3 {
		t.Fatalf("stopped after %d writes", len(sock.writes))
	}
	if sock.closed != 1 {
		t.Fatalf("failed exchange closed %d", sock.closed)
	}
}

func TestExchangeUploadStopsWhenCanceled(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	sock := &scriptSocket{}
	err := ExchangeUpload(ctx, true, sock, "a.xcode", []byte("0123"), nil)
	pe, ok := err.(*Error)
	if !ok || pe.Kind != KindCanceled {
		t.Fatalf("err = %v", err)
	}
	if len(sock.writes) != 0 {
		t.Fatalf("canceled exchange wrote %d", len(sock.writes))
	}
	if sock.closed != 0 {
		t.Fatalf("canceled exchange closed %d", sock.closed)
	}
}

func TestExchangeUploadRefusesExistingName(t *testing.T) {
	sock := &scriptSocket{}
	err := ExchangeUpload(context.Background(), true, sock, "OpenXMaker_Test_02.xcode", []byte("0123"), []string{"other.xcode", "OpenXMaker_Test_02.xcode"})
	pe, ok := err.(*Error)
	if !ok || pe.Kind != KindLocal {
		t.Fatalf("err = %v", err)
	}
	if len(sock.writes) != 0 {
		t.Fatalf("existing name wrote %d", len(sock.writes))
	}
	if sock.closed != 0 {
		t.Fatalf("existing name closed %d", sock.closed)
	}
}

func TestExchangeUploadRequiresApproval(t *testing.T) {
	sock := &scriptSocket{}
	err := ExchangeUpload(context.Background(), false, sock, "a.xcode", []byte("0123"), nil)
	pe, ok := err.(*Error)
	if !ok || pe.Kind != KindConfig {
		t.Fatalf("err = %v", err)
	}
	if len(sock.writes) != 0 || sock.closed != 0 {
		t.Fatalf("writes %d closed %d", len(sock.writes), sock.closed)
	}
}

func TestCheckedUploadComparesBytes(t *testing.T) {
	file := []byte("01234567")
	sock := successSocket(file)
	sum, err := CheckedUpload(context.Background(), true, sock, "a.xcode", file, nil, append([]byte(nil), file...))
	if err != nil || len(sum) != 64 {
		t.Fatalf("sum %q err %v", sum, err)
	}
	sock = successSocket(file)
	if _, err := CheckedUpload(context.Background(), true, sock, "a.xcode", file, nil, []byte("01234568")); err == nil {
		t.Fatal("mismatched download accepted")
	}
}

func TestCheckedUploadDoesNotRetry(t *testing.T) {
	sock := &scriptSocket{reads: [][]byte{
		[]byte(`{"func":"fileUpload","seq":-1,"result":0}`),
		[]byte(`{"func":"fileUpload","seq":-2,"totalSeq":1,"maxLen":8,"result":0}`),
		[]byte(`{"func":"fileUpload","seq":9,"totalSeq":1,"result":0}`),
	}}
	_, err := CheckedUpload(context.Background(), true, sock, "a.xcode", []byte("01234567"), nil, []byte("01234567"))
	if err == nil {
		t.Fatal("bad seq accepted")
	}
	if len(sock.writes) != 3 || sock.closed != 1 {
		t.Fatalf("writes %d closed %d", len(sock.writes), sock.closed)
	}
}

func TestRehearseUploadFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "sample.xcode")
	file := []byte("abc,def\r\n\x00")
	if err := os.WriteFile(path, file, 0o644); err != nil {
		t.Fatal(err)
	}
	sock := successSocket(file)
	sum, err := RehearseUploadFile(context.Background(), true, sock, path, "a.xcode", nil, file)
	if err != nil || len(sum) != 64 {
		t.Fatalf("sum %q err %v", sum, err)
	}
	_, payload, err := SplitChunkMessage(sock.writes[2])
	if err != nil || !bytes.Equal(payload, file) {
		t.Fatalf("payload %q err %v", payload, err)
	}
	sock = &scriptSocket{}
	if _, err := RehearseUploadFile(context.Background(), false, sock, path, "a.xcode", nil, file); err == nil || len(sock.writes) != 0 {
		t.Fatalf("unapproved err=%v writes=%d", err, len(sock.writes))
	}
}

func successSocket(file []byte) *scriptSocket {
	return &scriptSocket{reads: [][]byte{
		[]byte(`{"func":"fileUpload","seq":-1,"result":0}`),
		[]byte(fmt.Sprintf(`{"func":"fileUpload","seq":-2,"totalSeq":1,"maxLen":%d,"result":0}`, len(file))),
		[]byte(`{"func":"fileUpload","seq":1,"totalSeq":1,"result":0}`),
	}}
}
