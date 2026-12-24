package printer

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
)

const (
	opState = "getState"
	opInfo  = "getPrintInfo"
)

// Known getPrintInfo names inside the nested result object. Presence in this
// list is not a claim about meaning.
var printInfoFields = []string{
	"Model",
	"System",
	"Version",
	"SizeX",
	"SizeY",
	"SizeZ",
	"Status",
	"Print_Status",
	"RecoveryPrint",
	"LastName",
	"MessageCode",
}

// State is a decoded GET /api/getState body. Result is the raw JSON value of
// the numeric result field when that field is a JSON number. Extra holds every
// other top-level key, with nested values left intact.
type State struct {
	Func   *string
	Result json.RawMessage
	Extra  map[string]json.RawMessage
	Raw    []byte
}

// PrintInfo is a decoded GET /api/getPrintInfo body. Known holds present
// fields from the nested result object. ResultExtra holds unknown keys inside
// result. TopExtra holds unknown keys beside func and result. Nested objects
// and arrays are preserved as their original JSON.
type PrintInfo struct {
	Func        *string
	Known       map[string]json.RawMessage
	ResultExtra map[string]json.RawMessage
	TopExtra    map[string]json.RawMessage
	Raw         []byte
}

// StatusReport is both read-only calls. A failing call leaves its decoded
// value nil and sets the matching error; the other call still runs.
type StatusReport struct {
	State         *State
	StateExchange Exchange
	StateErr      error

	Info         *PrintInfo
	InfoExchange Exchange
	InfoErr      error
}

// Status calls getState and getPrintInfo. The second request runs even when
// the first fails.
func (c *Client) Status(ctx context.Context) StatusReport {
	var report StatusReport
	report.State, report.StateExchange, report.StateErr = c.GetState(ctx)
	report.Info, report.InfoExchange, report.InfoErr = c.GetPrintInfo(ctx)
	return report
}

// GetState fetches GET /api/getState.
func (c *Client) GetState(ctx context.Context) (*State, Exchange, error) {
	ex, err := c.get(ctx, opState, "/api/getState")
	if err != nil {
		return nil, ex, err
	}
	state, err := decodeState(ex.Raw)
	if err != nil {
		var pe *Error
		if errors.As(err, &pe) {
			pe.Op = opState
			pe.URL = ex.URL
			pe.Status = ex.StatusCode
			pe.Raw = ex.Raw
		}
		return nil, ex, err
	}
	return state, ex, nil
}

// GetPrintInfo fetches GET /api/getPrintInfo.
func (c *Client) GetPrintInfo(ctx context.Context) (*PrintInfo, Exchange, error) {
	ex, err := c.get(ctx, opInfo, "/api/getPrintInfo")
	if err != nil {
		return nil, ex, err
	}
	info, err := decodePrintInfo(ex.Raw)
	if err != nil {
		var pe *Error
		if errors.As(err, &pe) {
			pe.Op = opInfo
			pe.URL = ex.URL
			pe.Status = ex.StatusCode
			pe.Raw = ex.Raw
		}
		return nil, ex, err
	}
	return info, ex, nil
}

func decodeState(raw []byte) (*State, error) {
	fields, err := decodeObject(raw)
	if err != nil {
		return nil, err
	}
	state := &State{
		Extra: map[string]json.RawMessage{},
		Raw:   append([]byte(nil), raw...),
	}
	for key, value := range fields {
		switch key {
		case "func":
			if s, ok := jsonString(value); ok {
				state.Func = &s
				continue
			}
		case "result":
			if jsonNumber(value) {
				state.Result = append(json.RawMessage(nil), value...)
				continue
			}
		}
		state.Extra[key] = append(json.RawMessage(nil), value...)
	}
	return state, nil
}

func decodePrintInfo(raw []byte) (*PrintInfo, error) {
	fields, err := decodeObject(raw)
	if err != nil {
		return nil, err
	}
	info := &PrintInfo{
		Known:       map[string]json.RawMessage{},
		ResultExtra: map[string]json.RawMessage{},
		TopExtra:    map[string]json.RawMessage{},
		Raw:         append([]byte(nil), raw...),
	}
	var result json.RawMessage
	for key, value := range fields {
		switch key {
		case "func":
			if s, ok := jsonString(value); ok {
				info.Func = &s
				continue
			}
		case "result":
			result = value
			continue
		}
		info.TopExtra[key] = append(json.RawMessage(nil), value...)
	}
	if len(result) == 0 {
		return nil, &Error{Kind: KindShape, Err: errors.New("result is missing")}
	}
	nested, err := decodeObject(result)
	if err != nil {
		var pe *Error
		if errors.As(err, &pe) && pe.Kind == KindJSON {
			return nil, err
		}
		return nil, &Error{Kind: KindShape, Err: errors.New("result is not an object")}
	}
	known := map[string]struct{}{}
	for _, name := range printInfoFields {
		known[name] = struct{}{}
	}
	for key, value := range nested {
		copied := append(json.RawMessage(nil), value...)
		if _, ok := known[key]; ok {
			info.Known[key] = copied
			continue
		}
		info.ResultExtra[key] = copied
	}
	return info, nil
}

func decodeObject(raw []byte) (map[string]json.RawMessage, error) {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	token, err := dec.Token()
	if err != nil {
		return nil, &Error{Kind: KindJSON, Err: err}
	}
	delim, ok := token.(json.Delim)
	if !ok || delim != '{' {
		return nil, &Error{Kind: KindShape, Err: errors.New("JSON value is not an object")}
	}
	fields := make(map[string]json.RawMessage)
	for dec.More() {
		keyToken, err := dec.Token()
		if err != nil {
			return nil, &Error{Kind: KindJSON, Err: err}
		}
		key, ok := keyToken.(string)
		if !ok {
			return nil, &Error{Kind: KindJSON, Err: errors.New("object key is not a string")}
		}
		var value json.RawMessage
		if err := dec.Decode(&value); err != nil {
			return nil, &Error{Kind: KindJSON, Err: err}
		}
		fields[key] = value
	}
	end, err := dec.Token()
	if err != nil {
		return nil, &Error{Kind: KindJSON, Err: err}
	}
	if endDelim, ok := end.(json.Delim); !ok || endDelim != '}' {
		return nil, &Error{Kind: KindJSON, Err: errors.New("object was not closed")}
	}
	var trailing any
	if err := dec.Decode(&trailing); !errors.Is(err, io.EOF) {
		if err == nil {
			return nil, &Error{Kind: KindJSON, Err: errors.New("trailing JSON value")}
		}
		return nil, &Error{Kind: KindJSON, Err: err}
	}
	return fields, nil
}

// jsonString reports whether raw is a JSON string and returns its contents.
func jsonString(raw json.RawMessage) (string, bool) {
	dec := json.NewDecoder(bytes.NewReader(raw))
	tok, err := dec.Token()
	if err != nil {
		return "", false
	}
	s, ok := tok.(string)
	if !ok {
		return "", false
	}
	var extra any
	if err := dec.Decode(&extra); !errors.Is(err, io.EOF) {
		return "", false
	}
	return s, true
}

func jsonNumber(raw json.RawMessage) bool {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	tok, err := dec.Token()
	if err != nil {
		return false
	}
	if _, ok := tok.(json.Number); !ok {
		return false
	}
	var extra any
	return errors.Is(dec.Decode(&extra), io.EOF)
}
