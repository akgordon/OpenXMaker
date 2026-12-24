package printer

import (
	"context"
	"encoding/json"
	"time"
)

const (
	opTemp     = "getPrintTemp"
	opProgress = "getPrintProgress"
)

// CallOutcome separates a transport or HTTP failure from a decoded body.
type CallOutcome struct {
	Name  string
	Class string
	Err   error
	Raw   []byte
}

// Snapshot is one read-only diagnostic sample. Printer state is whatever the
// decoded bodies contain. It is not a verdict about temperature units or
// status meanings.
type Snapshot struct {
	At    time.Time
	Calls []CallOutcome
}

// Snapshot reads getState, getPrintInfo, getPrintTemp, and getPrintProgress.
// Each call is independent. A failure of one call does not discard the others.
// getPrintProgress was reported by earlier research and is not yet live-accepted.
func (c *Client) Snapshot(ctx context.Context, at time.Time) Snapshot {
	snap := Snapshot{At: at.UTC()}
	state, _, stateErr := c.GetState(ctx)
	snap.Calls = append(snap.Calls, outcome(opState, stateErr, rawOf(stateErr, stateRawOf(state))))
	info, _, infoErr := c.GetPrintInfo(ctx)
	snap.Calls = append(snap.Calls, outcome(opInfo, infoErr, rawOf(infoErr, infoRawOf(info))))
	tempRaw, tempErr := c.GetPrintTemp(ctx)
	snap.Calls = append(snap.Calls, outcome(opTemp, tempErr, rawOf(tempErr, tempRaw)))
	progressRaw, progressErr := c.GetPrintProgress(ctx)
	snap.Calls = append(snap.Calls, outcome(opProgress, progressErr, rawOf(progressErr, progressRaw)))
	return snap
}

// GetPrintTemp fetches GET /api/getPrintTemp and returns the raw JSON object.
func (c *Client) GetPrintTemp(ctx context.Context) ([]byte, error) {
	ex, err := c.get(ctx, opTemp, "/api/getPrintTemp")
	if err != nil {
		return nil, err
	}
	if !json.Valid(ex.Raw) || len(ex.Raw) == 0 || ex.Raw[0] != '{' {
		return nil, &Error{Kind: KindShape, Op: opTemp, URL: ex.URL, Status: ex.StatusCode, Raw: ex.Raw}
	}
	return ex.Raw, nil
}

// GetPrintProgress fetches GET /api/getPrintProgress and returns the raw JSON object.
func (c *Client) GetPrintProgress(ctx context.Context) ([]byte, error) {
	ex, err := c.get(ctx, opProgress, "/api/getPrintProgress")
	if err != nil {
		return nil, err
	}
	if !json.Valid(ex.Raw) || len(ex.Raw) == 0 || ex.Raw[0] != '{' {
		return nil, &Error{Kind: KindShape, Op: opProgress, URL: ex.URL, Status: ex.StatusCode, Raw: ex.Raw}
	}
	return ex.Raw, nil
}

func outcome(name string, err error, raw []byte) CallOutcome {
	class := "printer state"
	if err != nil {
		class = "communication"
		var pe *Error
		if asError(err, &pe) && pe.Kind != KindNetwork && pe.Kind != KindTimeout && pe.Kind != KindCanceled {
			class = "response"
		}
	}
	return CallOutcome{Name: name, Class: class, Err: err, Raw: RedactIP(raw)}
}

func asError(err error, target **Error) bool {
	pe, ok := err.(*Error)
	if ok {
		*target = pe
		return true
	}
	return false
}

func stateRawOf(state *State) []byte {
	if state == nil {
		return nil
	}
	return state.Raw
}

func infoRawOf(info *PrintInfo) []byte {
	if info == nil {
		return nil
	}
	return info.Raw
}

func rawOf(err error, raw []byte) []byte {
	if len(raw) > 0 {
		return raw
	}
	var pe *Error
	if asError(err, &pe) {
		return pe.Raw
	}
	return nil
}

// RedactIP replaces every JSON string or number stored under the key IP.
// Other fields are unchanged. Invalid JSON is returned as it was.
func RedactIP(raw []byte) []byte {
	if len(raw) == 0 || !json.Valid(raw) {
		return raw
	}
	var value any
	if err := json.Unmarshal(raw, &value); err != nil {
		return raw
	}
	redactValue(value)
	out, err := json.Marshal(value)
	if err != nil {
		return raw
	}
	return out
}

func redactValue(value any) {
	switch typed := value.(type) {
	case map[string]any:
		for key, child := range typed {
			if key == "IP" {
				typed[key] = "[redacted]"
				continue
			}
			redactValue(child)
		}
	case []any:
		for _, child := range typed {
			redactValue(child)
		}
	}
}
