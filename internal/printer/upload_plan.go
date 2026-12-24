package printer

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"strings"
)

// UploadInitText is the count-0 initialization observed on 17 December 2026.
// Count 0 skipped the print start and still left status 5 until a power cycle.
// It is not a production upload.
const UploadInitText = "fileUpload,-1,0"

// ChunkLengths splits size into pieces of at most maxLen. The 17 December 2026
// transfer of 4529828 bytes with maxLen 1048576 produced five lengths ending in 335524.
func ChunkLengths(size, maxLen int64) ([]int64, error) {
	if size < 0 {
		return nil, &Error{Kind: KindConfig, Op: "upload", Err: fmt.Errorf("file size %d is negative", size)}
	}
	if maxLen <= 0 {
		return nil, &Error{Kind: KindProtocol, Op: "upload", Err: fmt.Errorf("maxLen %d is not positive", maxLen)}
	}
	if size == 0 {
		return []int64{}, nil
	}
	out := make([]int64, 0, int(size/maxLen)+1)
	for left := size; left > 0; left -= maxLen {
		n := maxLen
		if left < maxLen {
			n = left
		}
		out = append(out, n)
	}
	return out, nil
}

// DeclareText builds the seq -2 declaration. The trailing ",1,1," matches both live uploads.
// Name must be a single basename. This text does not send anything.
func DeclareText(name string, size int64) (string, error) {
	if size < 0 {
		return "", &Error{Kind: KindConfig, Op: "upload", Err: fmt.Errorf("file size %d is negative", size)}
	}
	if name == "" || strings.ContainsAny(name, ",/\\\r\n") || strings.Contains(name, "..") {
		return "", &Error{Kind: KindConfig, Op: "upload", Err: fmt.Errorf("upload name %q is not a single basename", name)}
	}
	if !strings.HasSuffix(strings.ToLower(name), ".xcode") {
		return "", &Error{Kind: KindConfig, Op: "upload", Err: fmt.Errorf("upload name %q is not a .xcode file", name)}
	}
	return fmt.Sprintf("fileUpload,-2,%s,%d,1,1,", name, size), nil
}

// UploadAck is one fileUpload acknowledgement. Unknown JSON fields are kept.
type UploadAck struct {
	Func     string
	Seq      int
	TotalSeq *int
	MaxLen   *int64
	Result   int
	Extra    map[string]json.RawMessage
	Raw      []byte
}

// ChunkMessage builds fileUpload,<seq>,<length>, plus the raw payload bytes.
// The payload is copied unchanged. seq starts at 1. This does not send the message.
func ChunkMessage(seq int, payload []byte) ([]byte, error) {
	if seq < 1 {
		return nil, &Error{Kind: KindProtocol, Op: "upload", Err: fmt.Errorf("chunk seq %d", seq)}
	}
	header := fmt.Sprintf("fileUpload,%d,%d,", seq, len(payload))
	out := make([]byte, len(header)+len(payload))
	copy(out, header)
	copy(out[len(header):], payload)
	return out, nil
}

// SplitChunkMessage reads the fixed fileUpload header and returns the payload.
// Commas inside the payload are not field separators. The payload length must match the header.
func SplitChunkMessage(msg []byte) (int, []byte, error) {
	const prefix = "fileUpload,"
	if !bytes.HasPrefix(msg, []byte(prefix)) {
		return 0, nil, &Error{Kind: KindProtocol, Op: "upload", Err: fmt.Errorf("chunk header missing")}
	}
	rest := msg[len(prefix):]
	seq, rest, err := takeDecimal(rest)
	if err != nil {
		return 0, nil, err
	}
	length, rest, err := takeDecimal(rest)
	if err != nil {
		return 0, nil, err
	}
	if length < 0 || length != len(rest) {
		return 0, nil, &Error{Kind: KindProtocol, Op: "upload", Err: fmt.Errorf("chunk length %d, payload %d", length, len(rest))}
	}
	payload := append([]byte(nil), rest...)
	return seq, payload, nil
}

func takeDecimal(msg []byte) (int, []byte, error) {
	comma := bytes.IndexByte(msg, ',')
	if comma <= 0 {
		return 0, nil, &Error{Kind: KindProtocol, Op: "upload", Err: fmt.Errorf("chunk header field missing")}
	}
	n := 0
	for _, b := range msg[:comma] {
		if b < '0' || b > '9' {
			return 0, nil, &Error{Kind: KindProtocol, Op: "upload", Err: fmt.Errorf("chunk header field %q", msg[:comma])}
		}
		n = n*10 + int(b-'0')
	}
	return n, msg[comma+1:], nil
}

// ParseUploadAck decodes a fileUpload acknowledgement and requires result 0.
func ParseUploadAck(raw []byte, wantSeq int) (UploadAck, error) {
	ack := UploadAck{Raw: append([]byte(nil), raw...)}
	if !json.Valid(raw) {
		return ack, &Error{Kind: KindJSON, Op: "upload", Raw: raw, Err: fmt.Errorf("acknowledgement is not JSON")}
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var body map[string]json.RawMessage
	if err := dec.Decode(&body); err != nil {
		return ack, &Error{Kind: KindJSON, Op: "upload", Raw: raw, Err: err}
	}
	ack.Extra = map[string]json.RawMessage{}
	for key, value := range body {
		switch key {
		case "func":
			if err := json.Unmarshal(value, &ack.Func); err != nil {
				return ack, &Error{Kind: KindShape, Op: "upload", Raw: raw, Err: err}
			}
		case "seq":
			if err := json.Unmarshal(value, &ack.Seq); err != nil {
				return ack, &Error{Kind: KindShape, Op: "upload", Raw: raw, Err: err}
			}
		case "result":
			if err := json.Unmarshal(value, &ack.Result); err != nil {
				return ack, &Error{Kind: KindShape, Op: "upload", Raw: raw, Err: err}
			}
		case "totalSeq":
			var n int
			if err := json.Unmarshal(value, &n); err != nil {
				return ack, &Error{Kind: KindShape, Op: "upload", Raw: raw, Err: err}
			}
			ack.TotalSeq = &n
		case "maxLen":
			var n int64
			if err := json.Unmarshal(value, &n); err != nil {
				return ack, &Error{Kind: KindShape, Op: "upload", Raw: raw, Err: err}
			}
			ack.MaxLen = &n
		default:
			ack.Extra[key] = value
		}
	}
	if ack.Func != "fileUpload" {
		return ack, &Error{Kind: KindProtocol, Op: "upload", Raw: raw, Err: fmt.Errorf("func %q", ack.Func)}
	}
	if ack.Seq != wantSeq {
		return ack, &Error{Kind: KindProtocol, Op: "upload", Raw: raw, Err: fmt.Errorf("seq %d, want %d", ack.Seq, wantSeq)}
	}
	if ack.Result != 0 {
		return ack, &Error{Kind: KindProtocol, Op: "upload", Raw: raw, Err: fmt.Errorf("result %d", ack.Result)}
	}
	return ack, nil
}

// CompareContent checks that remote is the same length and SHA256 as local.
// It is the comparison a later download would use. It does not contact a printer.
func CompareContent(local, remote []byte) (string, error) {
	sum := sha256.Sum256(local)
	got := hex.EncodeToString(sum[:])
	if int64(len(local)) != int64(len(remote)) || sha256.Sum256(remote) != sum {
		return got, &Error{Kind: KindProtocol, Op: "upload", Err: fmt.Errorf("content mismatch: local %d bytes %s", len(local), got)}
	}
	return got, nil
}

// ReadUploadFile reads path as raw bytes. It does not change line endings or upload the file.
func ReadUploadFile(path string) ([]byte, error) {
	if path == "" {
		return nil, &Error{Kind: KindConfig, Op: "upload", Err: fmt.Errorf("upload path is empty")}
	}
	info, err := os.Stat(path)
	if err != nil {
		return nil, &Error{Kind: KindLocal, Op: "upload", Err: err}
	}
	if info.IsDir() {
		return nil, &Error{Kind: KindLocal, Op: "upload", Err: fmt.Errorf("upload path is a directory")}
	}
	body, err := os.ReadFile(path)
	if err != nil {
		return nil, &Error{Kind: KindLocal, Op: "upload", Err: err}
	}
	return body, nil
}

// UploadPlan describes a count-0 upload without sending it.
type UploadPlan struct {
	Size    int64
	SHA256  string
	Init    string
	Declare string
	Chunks  []int64
}

// PlanUpload reads path and returns the count-0 texts and chunk lengths for maxLen.
// An existing name is refused. This does not open a socket.
func PlanUpload(path, name string, existing []string, maxLen int64) (UploadPlan, error) {
	body, err := ReadUploadFile(path)
	if err != nil {
		return UploadPlan{}, err
	}
	return PlanUploadBytes(body, name, existing, maxLen)
}

// PlanUploadBytes returns the count-0 texts and chunk lengths for an already
// read buffer. The size, SHA-256, declaration, and chunks are computed from
// body. This does not open a socket or reread a path.
func PlanUploadBytes(body []byte, name string, existing []string, maxLen int64) (UploadPlan, error) {
	for _, have := range existing {
		if have == name {
			return UploadPlan{}, &Error{Kind: KindLocal, Op: "upload", Err: fmt.Errorf("name %q is already present", name)}
		}
	}
	sum, err := CompareContent(body, body)
	if err != nil {
		return UploadPlan{}, err
	}
	declare, err := DeclareText(name, int64(len(body)))
	if err != nil {
		return UploadPlan{}, err
	}
	chunks, err := ChunkLengths(int64(len(body)), maxLen)
	if err != nil {
		return UploadPlan{}, err
	}
	return UploadPlan{
		Size:    int64(len(body)),
		SHA256:  sum,
		Init:    UploadInitText,
		Declare: declare,
		Chunks:  chunks,
	}, nil
}

// UploadState allows only the observed idle tuple: getState result 1, Status 1, and Print_Status 1.
// Result 5 was observed after count 0, and status 2 was observed after count 1.
// Any other combination is refused because it has not been classified.
func UploadState(result, status, printStatus int) error {
	if result == 1 && status == 1 && printStatus == 1 {
		return nil
	}
	if result == 5 || status == 5 || printStatus == 5 {
		return &Error{Kind: KindProtocol, Op: "upload", Err: fmt.Errorf("printer status 5 remains after upload; power-cycle the printer before another upload")}
	}
	return &Error{Kind: KindProtocol, Op: "upload", Err: fmt.Errorf("state result %d status %d print_status %d is not the observed idle tuple", result, status, printStatus)}
}

// UploadStateFromJSON reads getState result and getPrintInfo result.Status and result.Print_Status.
// Missing or non-integer fields are refused. It does not contact a printer.
func UploadStateFromJSON(stateRaw, infoRaw []byte) error {
	var state struct {
		Result json.RawMessage `json:"result"`
	}
	if err := json.Unmarshal(stateRaw, &state); err != nil {
		return &Error{Kind: KindJSON, Op: "upload", Raw: stateRaw, Err: err}
	}
	result, err := jsonInt(state.Result)
	if err != nil {
		return err
	}
	var info struct {
		Result struct {
			Status      json.RawMessage `json:"Status"`
			PrintStatus json.RawMessage `json:"Print_Status"`
		} `json:"result"`
	}
	if err := json.Unmarshal(infoRaw, &info); err != nil {
		return &Error{Kind: KindJSON, Op: "upload", Raw: infoRaw, Err: err}
	}
	status, err := jsonInt(info.Result.Status)
	if err != nil {
		return err
	}
	printStatus, err := jsonInt(info.Result.PrintStatus)
	if err != nil {
		return err
	}
	return UploadState(result, status, printStatus)
}

func jsonInt(raw json.RawMessage) (int, error) {
	if len(raw) == 0 {
		return 0, &Error{Kind: KindShape, Op: "upload", Err: fmt.Errorf("state field is missing")}
	}
	var n int
	if err := json.Unmarshal(raw, &n); err != nil {
		return 0, &Error{Kind: KindShape, Op: "upload", Raw: raw, Err: err}
	}
	return n, nil
}
