package gcode

import (
	"bufio"
	"bytes"
	"fmt"
	"io"
	"os"
)

const maxLine = 256

// Report describes a local Xcode or G-code file. It does not execute commands
// and it does not assign units to TIME_ELAPSED or motion values.
type Report struct {
	Size             int64
	CRLF             int
	LFOnly           int
	Header           []string
	ImageLines       int
	LongLines        int
	EndOfGcode       bool
	TimeElapsedFirst string
	TimeElapsedLast  string
	TimeElapsedCount int
	TotalLayer       int
	TotalLayerSeen   bool
	CurrentLayers    int
	CurrentLayerMin  int
	CurrentLayerMax  int
	EndOfHeader      bool
	Fields           map[string]string
	LayerComments    int
	LayerMin         int
	LayerMax         int
	LayerGaps        int
	LayerFirstGap    int
	Commands         map[string]int
	Preamble         map[string]int
	HeatFan          map[string]int
	MoveE            map[string]int
	W0Feed           map[string]int
	Types            map[string]int
	layerValues      map[int]struct{}
	seenLayer        bool
}

// StoreNote reports whether a local file has the X-MAKER header and both W0 and K1 lines.
func StoreNote(report Report) (string, bool) {
	note := fmt.Sprintf("size: %d, W0: %d, K1: %d", report.Size, report.Commands["W0"], report.Commands["K1"])
	header := len(report.Header) > 0 && report.Header[0] == ";Generated with X-MAKER Slicer."
	switch {
	case !header:
		note += ". This file is not ready to store. It does not start with the X-MAKER slicer line."
		if len(report.Header) > 0 {
			note += " The first line is " + report.Header[0] + "."
		}
		return note, false
	case !report.EndOfHeader:
		return note + ". This file is not ready to store. It has no end-of-header line.", false
	case report.Commands["W0"] == 0:
		return note + ". This file is not ready to store. It has no W0 line.", false
	case report.Commands["K1"] == 0:
		return note + ". This file is not ready to store. It has no K1 line.", false
	default:
		return note + ". This file has the X-MAKER header and W0 and K1 lines.", true
	}
}

// InspectFile reads path without rewriting it.
func InspectFile(path string) (Report, error) {
	file, err := os.Open(path)
	if err != nil {
		return Report{}, err
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		return Report{}, err
	}
	report, err := Inspect(file)
	if err != nil {
		return Report{}, err
	}
	report.Size = info.Size()
	return report, nil
}

// Inspect scans r. The caller keeps the original bytes.
func Inspect(r io.Reader) (Report, error) {
	report := Report{Commands: map[string]int{}, Fields: map[string]string{}, Types: map[string]int{}, Preamble: map[string]int{}, HeatFan: map[string]int{}, MoveE: map[string]int{}, W0Feed: map[string]int{}}
	reader := bufio.NewReader(r)
	headerOpen := true
	var line []byte
	overflow := false
	var prev byte
	for {
		b, err := reader.ReadByte()
		if err == io.EOF {
			break
		}
		if err != nil {
			return Report{}, err
		}
		if b == '\n' {
			if prev == '\r' {
				report.CRLF++
			} else {
				report.LFOnly++
			}
			classify(&report, line, overflow, &headerOpen)
			line = line[:0]
			overflow = false
			prev = b
			continue
		}
		if !overflow {
			if len(line) == maxLine {
				overflow = true
			} else {
				line = append(line, b)
			}
		}
		prev = b
	}
	if len(line) > 0 || overflow {
		classify(&report, line, overflow, &headerOpen)
	}
	summarizeLayers(&report)
	return report, nil
}

func classify(report *Report, line []byte, overflow bool, headerOpen *bool) {
	if overflow {
		if bytes.HasPrefix(line, []byte(";Start Of Image")) {
			report.ImageLines++
		} else {
			report.LongLines++
		}
		*headerOpen = false
		return
	}
	trimmed := bytes.TrimRight(line, "\r")
	if len(trimmed) == 0 {
		return
	}
	if bytes.Equal(trimmed, []byte(";End of Gcode")) {
		report.EndOfGcode = true
	}
	if bytes.Equal(bytes.TrimSpace(trimmed), []byte(";End of header")) {
		report.EndOfHeader = true
	}
	noteField(report, trimmed)
	noteLayerComment(report, trimmed)
	noteType(report, trimmed)
	const timeKey = ";TIME_ELAPSED:"
	if bytes.HasPrefix(trimmed, []byte(timeKey)) {
		value := string(trimmed[len(timeKey):])
		if report.TimeElapsedCount == 0 {
			report.TimeElapsedFirst = value
		}
		report.TimeElapsedLast = value
		report.TimeElapsedCount++
	}
	if *headerOpen && trimmed[0] == ';' && !bytes.HasPrefix(trimmed, []byte(";Start Of Image")) && len(report.Header) < 8 {
		report.Header = append(report.Header, string(trimmed))
		return
	}
	*headerOpen = false
	if trimmed[0] == ';' {
		if bytes.HasPrefix(trimmed, []byte(";Start Of Image")) {
			report.ImageLines++
		}
		return
	}
	word := trimmed
	if i := bytes.IndexByte(trimmed, ' '); i >= 0 {
		word = trimmed[:i]
	}
	if len(word) == 0 || word[0] < 'A' || word[0] > 'Z' {
		return
	}
	report.Commands[string(word)]++
	if !report.seenLayer {
		report.Preamble[string(word)]++
	}
	if wordEq(word, "M104") || wordEq(word, "M109") || wordEq(word, "M106") || wordEq(word, "M107") {
		text := trimmed
		if i := bytes.IndexByte(text, ';'); i >= 0 {
			text = bytes.TrimSpace(text[:i])
		}
		report.HeatFan[string(text)]++
	}
	if wordEq(word, "W0") || wordEq(word, "K1") || wordEq(word, "G0") || wordEq(word, "G1") {
		key := string(word)
		if hasExtrusion(trimmed) {
			key += " E"
		} else {
			key += " noE"
		}
		report.MoveE[key]++
		if wordEq(word, "W0") {
			feed := "noF"
			for _, field := range bytes.Fields(trimmed)[1:] {
				if len(field) > 1 && field[0] == 'F' && (field[1] == '+' || field[1] == '-' || (field[1] >= '0' && field[1] <= '9')) {
					feed = string(field)
					break
				}
			}
			report.W0Feed[feed]++
		}
	}
	if bytes.Equal(word, []byte("SET_PRINT_STATS_INFO")) {
		noteLayer(report, trimmed[len(word):])
	}
}

func hasExtrusion(line []byte) bool {
	for _, field := range bytes.Fields(line)[1:] {
		if len(field) > 1 && field[0] == 'E' && (field[1] == '+' || field[1] == '-' || (field[1] >= '0' && field[1] <= '9')) {
			return true
		}
	}
	return false
}

func wordEq(word []byte, want string) bool {
	return string(word) == want
}

func noteField(report *Report, line []byte) {
	if len(line) == 0 || line[0] != ';' {
		return
	}
	colon := bytes.IndexByte(line, ':')
	if colon <= 1 {
		return
	}
	key := string(line[1:colon])
	switch key {
	case "TIME", "WEIGHT", "WIDTH", "DEPTH", "HEIGHT", "Filament type", "Filament used", "Volume used", "LAYER_COUNT", "Layer height", "PRINTER", "ESMode", "VIDEO_MODE", "SEED":
	default:
		return
	}
	if _, ok := report.Fields[key]; ok {
		return
	}
	report.Fields[key] = string(line[colon+1:])
}

func noteType(report *Report, line []byte) {
	const key = ";TYPE:"
	if !bytes.HasPrefix(line, []byte(key)) || len(line) == len(key) {
		return
	}
	report.Types[string(line[len(key):])]++
}

func noteLayerComment(report *Report, line []byte) {
	const key = ";LAYER:"
	if !bytes.HasPrefix(line, []byte(key)) {
		return
	}
	number, ok := signedDigits(line[len(key):])
	if !ok {
		return
	}
	if report.layerValues == nil {
		report.layerValues = map[int]struct{}{}
	}
	report.layerValues[number] = struct{}{}
	report.LayerComments++
	report.seenLayer = true
}

func summarizeLayers(report *Report) {
	if report.LayerComments == 0 {
		return
	}
	first := true
	for number := range report.layerValues {
		if first || number < report.LayerMin {
			report.LayerMin = number
		}
		if first || number > report.LayerMax {
			report.LayerMax = number
		}
		first = false
	}
	for number := report.LayerMin; number <= report.LayerMax; number++ {
		if _, ok := report.layerValues[number]; ok {
			continue
		}
		if report.LayerGaps == 0 {
			report.LayerFirstGap = number
		}
		report.LayerGaps++
	}
}

func signedDigits(raw []byte) (int, bool) {
	if len(raw) == 0 {
		return 0, false
	}
	sign := 1
	if raw[0] == '-' {
		sign = -1
		raw = raw[1:]
	}
	number, ok := digits(raw)
	if !ok {
		return 0, false
	}
	return sign * number, true
}

func noteLayer(report *Report, rest []byte) {
	rest = bytes.TrimSpace(rest)
	const total = "TOTAL_LAYER="
	const current = "CURRENT_LAYER="
	var key string
	switch {
	case bytes.HasPrefix(rest, []byte(total)):
		key = total
	case bytes.HasPrefix(rest, []byte(current)):
		key = current
	default:
		return
	}
	number, ok := digits(rest[len(key):])
	if !ok {
		return
	}
	if key == total {
		report.TotalLayer = number
		report.TotalLayerSeen = true
		return
	}
	if report.CurrentLayers == 0 || number < report.CurrentLayerMin {
		report.CurrentLayerMin = number
	}
	if report.CurrentLayers == 0 || number > report.CurrentLayerMax {
		report.CurrentLayerMax = number
	}
	report.CurrentLayers++
}

func digits(raw []byte) (int, bool) {
	if len(raw) == 0 {
		return 0, false
	}
	n := 0
	for _, b := range raw {
		if b < '0' || b > '9' {
			return 0, false
		}
		n = n*10 + int(b-'0')
	}
	return n, true
}
