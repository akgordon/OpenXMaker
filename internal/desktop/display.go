package desktop

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math"
	"strings"
	"time"

	"openxmaker/internal/app"
)

type displayFields struct {
	identity      string
	message       string
	recovery      string
	currentFile   string
	nozzleCurrent string
	nozzleTarget  string
	progress      string
	progressValue int
	elapsed       string
}

func classifyReadiness(stateRaw, infoRaw []byte) (ready, label, recovery string) {
	err := app.PrintStartReadiness(stateRaw, infoRaw)
	if err == nil {
		return ReadyReady, "Ready", ""
	}
	text := err.Error()
	if strings.Contains(text, "status 5") {
		return ReadyRecovery, "Recovery required", "Status 5 — power-cycle the printer"
	}
	if strings.Contains(text, "recovery") {
		return ReadyNotReady, "Not ready", "Recovery reported"
	}
	return ReadyNotReady, "Not ready", ""
}

func parseDisplay(stateRaw, infoRaw, tempRaw, progressRaw []byte) displayFields {
	fields := displayFields{
		identity:      unavailable,
		message:       unavailable,
		recovery:      unavailable,
		currentFile:   unavailable,
		nozzleCurrent: unavailable,
		nozzleTarget:  unavailable,
		progress:      unavailable,
		elapsed:       unavailable,
	}
	if info := nestedResult(infoRaw); info != nil {
		if model := jsonString(info["Model"]); model != "" {
			fields.identity = model
		}
		if message := jsonString(info["Message"]); message != "" {
			fields.message = message
		}
		if name := jsonString(info["LastName"]); name != "" {
			fields.currentFile = name
		}
		if recovery, ok := jsonBool(info["RecoveryPrint"]); ok {
			if recovery {
				fields.recovery = "Recovery reported"
			} else {
				fields.recovery = "None"
			}
		}
	}
	if temp := nestedResult(tempRaw); temp != nil {
		if value, ok := jsonFloat(temp["ExtCurrent"]); ok {
			fields.nozzleCurrent = formatTemp(value)
		}
		if value, ok := jsonFloat(temp["ExtTarget"]); ok {
			fields.nozzleTarget = formatTemp(value)
		}
	}
	if progress := nestedResult(progressRaw); progress != nil {
		if value, ok := jsonInt(progress["Progress"]); ok && value >= 0 && value <= 100 {
			fields.progress = fmt.Sprintf("%d%%", value)
			fields.progressValue = int(value)
		}
		if value, ok := jsonInt(progress["TimeUsed"]); ok && value >= 0 {
			fields.elapsed = formatElapsed(int(value))
		}
		if fields.nozzleCurrent == unavailable {
			if value, ok := jsonFloat(progress["ExtCurrent"]); ok {
				fields.nozzleCurrent = formatTemp(value)
			}
		}
		if fields.nozzleTarget == unavailable {
			if value, ok := jsonFloat(progress["ExtTarget"]); ok {
				fields.nozzleTarget = formatTemp(value)
			}
		}
	}
	_ = stateRaw
	return fields
}

func nestedResult(raw []byte) map[string]json.RawMessage {
	if len(raw) == 0 {
		return nil
	}
	var body struct {
		Result json.RawMessage `json:"result"`
	}
	if err := json.Unmarshal(raw, &body); err != nil || len(body.Result) == 0 || bytes.Equal(bytes.TrimSpace(body.Result), []byte("null")) {
		return nil
	}
	var nested map[string]json.RawMessage
	if err := json.Unmarshal(body.Result, &nested); err != nil {
		return nil
	}
	return nested
}

func jsonString(raw json.RawMessage) string {
	if len(raw) == 0 || bytes.Equal(bytes.TrimSpace(raw), []byte("null")) {
		return ""
	}
	var value string
	if err := json.Unmarshal(raw, &value); err != nil {
		return ""
	}
	return value
}

func jsonBool(raw json.RawMessage) (bool, bool) {
	if len(raw) == 0 {
		return false, false
	}
	trimmed := bytes.TrimSpace(raw)
	if bytes.Equal(trimmed, []byte("true")) {
		return true, true
	}
	if bytes.Equal(trimmed, []byte("false")) {
		return false, true
	}
	return false, false
}

func jsonFloat(raw json.RawMessage) (float64, bool) {
	if len(raw) == 0 {
		return 0, false
	}
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) || trimmed[0] == '"' || trimmed[0] == '{' || trimmed[0] == '[' {
		return 0, false
	}
	var value float64
	if err := json.Unmarshal(trimmed, &value); err != nil {
		return 0, false
	}
	if math.IsNaN(value) || math.IsInf(value, 0) {
		return 0, false
	}
	return value, true
}

func jsonInt(raw json.RawMessage) (int64, bool) {
	if len(raw) == 0 {
		return 0, false
	}
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) || trimmed[0] == '"' || trimmed[0] == '{' || trimmed[0] == '[' {
		return 0, false
	}
	var number json.Number
	if err := json.Unmarshal(trimmed, &number); err != nil {
		return 0, false
	}
	value, err := number.Int64()
	if err != nil {
		return 0, false
	}
	return value, true
}

func formatTemp(value float64) string {
	return fmt.Sprintf("%.1f °C", value)
}

func formatElapsed(seconds int) string {
	if seconds < 0 {
		return unavailable
	}
	h := seconds / 3600
	m := (seconds % 3600) / 60
	s := seconds % 60
	return fmt.Sprintf("%02d:%02d:%02d", h, m, s)
}

func formatUpdate(at time.Time) string {
	if at.IsZero() {
		return unavailable
	}
	return at.Local().Format("15:04:05")
}

func operatorError(err error) string {
	if err == nil {
		return ""
	}
	text := err.Error()
	switch {
	case strings.Contains(text, "timeout"):
		return "The printer did not respond before the timeout."
	case strings.Contains(text, "canceled"):
		return "The printer request was canceled."
	case strings.Contains(text, "malformed") || strings.Contains(text, "JSON") || strings.Contains(text, "shape"):
		return "The printer returned a malformed status response."
	case strings.Contains(text, "network") || strings.Contains(text, "connection"):
		return "The printer could not be reached."
	default:
		return "The printer status request failed."
	}
}
