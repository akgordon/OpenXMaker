package app

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"strings"
)

func strictJSONObject(raw []byte) (map[string]json.RawMessage, error) {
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

func exactJSONField(obj map[string]json.RawMessage, name string) (json.RawMessage, bool, error) {
	if raw, ok := obj[name]; ok {
		return raw, true, nil
	}
	for key := range obj {
		if strings.EqualFold(key, name) {
			return nil, false, fmt.Errorf("ambiguous JSON field %q", key)
		}
	}
	return nil, false, nil
}

func requiredJSONString(obj map[string]json.RawMessage, name, want string) error {
	raw, ok, err := exactJSONField(obj, name)
	if err != nil {
		return err
	}
	if !ok {
		return fmt.Errorf("%s is missing", name)
	}
	if bytes.Equal(bytes.TrimSpace(raw), []byte("null")) {
		return fmt.Errorf("%s is null", name)
	}
	var got string
	if err := json.Unmarshal(raw, &got); err != nil {
		return fmt.Errorf("%s is not a string", name)
	}
	if got != want {
		return fmt.Errorf("%s %q, want %q", name, got, want)
	}
	return nil
}

func requiredJSONInt(obj map[string]json.RawMessage, name string) (int64, error) {
	raw, ok, err := exactJSONField(obj, name)
	if err != nil {
		return 0, err
	}
	if !ok {
		return 0, fmt.Errorf("%s is missing", name)
	}
	return parseJSONInt(raw, name)
}

func parseJSONInt(raw json.RawMessage, name string) (int64, error) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 {
		return 0, fmt.Errorf("%s is missing", name)
	}
	if bytes.Equal(trimmed, []byte("null")) {
		return 0, fmt.Errorf("%s is null", name)
	}
	if trimmed[0] == '"' || trimmed[0] == '{' || trimmed[0] == '[' || bytes.Equal(trimmed, []byte("true")) || bytes.Equal(trimmed, []byte("false")) {
		return 0, fmt.Errorf("%s is not an integer", name)
	}
	var n json.Number
	if err := json.Unmarshal(trimmed, &n); err != nil {
		return 0, fmt.Errorf("%s is not an integer", name)
	}
	value, err := n.Int64()
	if err != nil {
		return 0, fmt.Errorf("%s is not an integer", name)
	}
	return value, nil
}

func optionalJSONBool(obj map[string]json.RawMessage, name string) (value, seen bool, err error) {
	raw, ok, err := exactJSONField(obj, name)
	if err != nil {
		return false, false, err
	}
	if !ok {
		return false, false, nil
	}
	trimmed := bytes.TrimSpace(raw)
	if bytes.Equal(trimmed, []byte("null")) {
		return false, true, fmt.Errorf("%s is null", name)
	}
	if !bytes.Equal(trimmed, []byte("true")) && !bytes.Equal(trimmed, []byte("false")) {
		return false, true, fmt.Errorf("%s is not a boolean", name)
	}
	return bytes.Equal(trimmed, []byte("true")), true, nil
}

func requiredJSONObject(obj map[string]json.RawMessage, name string) (map[string]json.RawMessage, error) {
	raw, ok, err := exactJSONField(obj, name)
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, fmt.Errorf("%s is missing", name)
	}
	if bytes.Equal(bytes.TrimSpace(raw), []byte("null")) {
		return nil, fmt.Errorf("%s is null", name)
	}
	nested, err := strictJSONObject(raw)
	if err != nil {
		return nil, fmt.Errorf("%s is not an object", name)
	}
	return nested, nil
}
