package printer

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"strings"
)

const (
	StartAckAcknowledged = "acknowledged"
	StartAckRejected     = "rejected"
	StartAckUncertain    = "uncertain"
)

// StartAck is the structured classification of one startPrint response.
// No definitive startPrint rejection body has been observed on the printer.
// Unrecognized nonzero RetCode values are therefore uncertain, not explicit
// rejection. Malformed or incomplete acknowledgements are also uncertain.
type StartAck struct {
	Outcome string
	RetCode *int64
	Message string
}

// ParseStartPrintAck classifies a startPrint body. Success requires func
// startPrint, RetCode 0, and RetMessage "Start print done."
func ParseStartPrintAck(raw []byte) StartAck {
	obj, err := strictStartObject(raw)
	if err != nil {
		return StartAck{Outcome: StartAckUncertain, Message: err.Error()}
	}
	fn, err := requiredStartString(obj, "func")
	if err != nil || fn != "startPrint" {
		if err == nil {
			err = fmt.Errorf("func %q, want %q", fn, "startPrint")
		}
		return StartAck{Outcome: StartAckUncertain, Message: err.Error()}
	}
	resultRaw, ok := obj["result"]
	if !ok || bytes.Equal(bytes.TrimSpace(resultRaw), []byte("null")) {
		return StartAck{Outcome: StartAckUncertain, Message: "result is missing or null"}
	}
	result, err := strictStartObject(resultRaw)
	if err != nil {
		return StartAck{Outcome: StartAckUncertain, Message: "result is not an object"}
	}
	codeRaw, ok := result["RetCode"]
	if !ok || bytes.Equal(bytes.TrimSpace(codeRaw), []byte("null")) {
		return StartAck{Outcome: StartAckUncertain, Message: "RetCode is missing or null"}
	}
	code, err := parseStartInt(codeRaw)
	if err != nil {
		return StartAck{Outcome: StartAckUncertain, Message: "RetCode is not an integer"}
	}
	msgRaw, ok := result["RetMessage"]
	if !ok || bytes.Equal(bytes.TrimSpace(msgRaw), []byte("null")) {
		return StartAck{Outcome: StartAckUncertain, RetCode: &code, Message: "RetMessage is missing or null"}
	}
	var msg string
	if err := json.Unmarshal(msgRaw, &msg); err != nil {
		return StartAck{Outcome: StartAckUncertain, RetCode: &code, Message: "RetMessage is not a string"}
	}
	if code == 0 && msg == "Start print done." {
		return StartAck{Outcome: StartAckAcknowledged, RetCode: &code, Message: msg}
	}
	if code == 0 {
		return StartAck{Outcome: StartAckUncertain, RetCode: &code, Message: "unexpected start acknowledgement"}
	}
	if msg == "Start print done." {
		return StartAck{Outcome: StartAckUncertain, RetCode: &code, Message: "contradictory start acknowledgement"}
	}
	return StartAck{Outcome: StartAckUncertain, RetCode: &code, Message: "unrecognized nonzero start acknowledgement"}
}

func strictStartObject(raw []byte) (map[string]json.RawMessage, error) {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	tok, err := dec.Token()
	if err != nil {
		return nil, fmt.Errorf("response is not JSON")
	}
	delim, ok := tok.(json.Delim)
	if !ok || delim != '{' {
		return nil, fmt.Errorf("response is not a JSON object")
	}
	out := map[string]json.RawMessage{}
	folded := map[string]string{}
	for dec.More() {
		keyTok, err := dec.Token()
		if err != nil {
			return nil, fmt.Errorf("response is not JSON")
		}
		key, ok := keyTok.(string)
		if !ok {
			return nil, fmt.Errorf("response field name is not a string")
		}
		if _, exists := out[key]; exists {
			return nil, fmt.Errorf("duplicate JSON field %q", key)
		}
		fold := strings.ToLower(key)
		if prev, exists := folded[fold]; exists && prev != key {
			return nil, fmt.Errorf("conflicting JSON fields %q and %q", prev, key)
		}
		folded[fold] = key
		var value json.RawMessage
		if err := dec.Decode(&value); err != nil {
			return nil, fmt.Errorf("response is not JSON")
		}
		out[key] = append([]byte(nil), value...)
	}
	end, err := dec.Token()
	if err != nil {
		return nil, fmt.Errorf("response is not JSON")
	}
	if delim, ok := end.(json.Delim); !ok || delim != '}' {
		return nil, fmt.Errorf("response is not a JSON object")
	}
	var extra json.RawMessage
	if err := dec.Decode(&extra); err != io.EOF {
		if err == nil {
			return nil, fmt.Errorf("response has trailing JSON data")
		}
		return nil, fmt.Errorf("response has trailing data")
	}
	return out, nil
}

func requiredStartString(obj map[string]json.RawMessage, name string) (string, error) {
	raw, ok := obj[name]
	if !ok {
		return "", fmt.Errorf("%s is missing", name)
	}
	if bytes.Equal(bytes.TrimSpace(raw), []byte("null")) {
		return "", fmt.Errorf("%s is null", name)
	}
	var got string
	if err := json.Unmarshal(raw, &got); err != nil {
		return "", fmt.Errorf("%s is not a string", name)
	}
	return got, nil
}

func parseStartInt(raw json.RawMessage) (int64, error) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || trimmed[0] == '"' || trimmed[0] == '{' || trimmed[0] == '[' {
		return 0, fmt.Errorf("not an integer")
	}
	var n json.Number
	if err := json.Unmarshal(trimmed, &n); err != nil {
		return 0, err
	}
	return n.Int64()
}
