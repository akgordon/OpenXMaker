package app

import (
	"bytes"
	"fmt"
	"regexp"
	"strings"
)

// nativeExecutableCommands is the executable command set observed throughout
// the genuine native sample. This is structural evidence, not a complete
// proprietary motion validator and not cryptographic proof of native origin.
var nativeExecutableCommands = map[string]bool{
	"W0":                   true,
	"K1":                   true,
	"SET_PRINT_STATS_INFO": true,
	"M104":                 true,
	"G92":                  true,
	"G0":                   true,
	"G1":                   true,
	"M105":                 true,
	"M82":                  true,
	"M106":                 true,
	"G28":                  true,
	"M109":                 true,
	"M107":                 true,
	"M84":                  true,
}

var nativeNumber = regexp.MustCompile(`^-?(?:0|[1-9][0-9]*)(?:\.[0-9]+)?$`)
var nativeLayerArg = regexp.MustCompile(`^(TOTAL_LAYER|CURRENT_LAYER)=(?:0|[1-9][0-9]*)$`)

type nativeExecLine struct {
	number int
	word   string
	rest   []byte
}

// ClassifyNativeStructure inspects executable content throughout the file.
// StoreNote alone is not native authorization. Absence of translated comments
// is not native authorization.
func ClassifyNativeStructure(body []byte) error {
	if err := rejectNativeControlChars(body); err != nil {
		return err
	}
	lines := bytes.Split(body, []byte("\n"))
	headerEnds := 0
	inBody := false
	var exec []nativeExecLine
	firstMotion := -1
	lastMotion := -1
	sawW0 := false
	sawK1 := false
	for i, raw := range lines {
		line := bytes.TrimRight(raw, "\r")
		trimmed := bytes.TrimSpace(line)
		if bytes.Equal(trimmed, []byte(";End of header")) {
			headerEnds++
			if headerEnds > 1 {
				return fmt.Errorf("line %d: duplicate end-of-header marker", i+1)
			}
			inBody = true
			continue
		}
		if !inBody {
			if len(trimmed) == 0 || trimmed[0] == ';' {
				continue
			}
			return fmt.Errorf("line %d: executable content before end-of-header", i+1)
		}
		if len(trimmed) == 0 || trimmed[0] == ';' {
			continue
		}
		word, rest, err := nativeCommandWord(trimmed)
		if err != nil {
			return fmt.Errorf("line %d: %v", i+1, err)
		}
		if !nativeExecutableCommands[word] {
			return fmt.Errorf("line %d: unsupported native command %s", i+1, word)
		}
		if err := validateNativeArgs(word, rest); err != nil {
			return fmt.Errorf("line %d: %v", i+1, err)
		}
		exec = append(exec, nativeExecLine{number: i + 1, word: word, rest: rest})
		if word == "W0" {
			sawW0 = true
		}
		if word == "K1" {
			sawK1 = true
		}
		if word == "W0" || word == "K1" {
			if firstMotion < 0 {
				firstMotion = len(exec) - 1
			}
			lastMotion = len(exec) - 1
		}
	}
	if headerEnds != 1 {
		return fmt.Errorf("native structure requires exactly one end-of-header marker")
	}
	if !sawW0 || !sawK1 || firstMotion < 0 {
		return fmt.Errorf("native structure requires W0 and K1 layer motion")
	}
	for i, line := range exec {
		if i <= firstMotion || i > lastMotion {
			continue
		}
		if line.word == "G0" || line.word == "G1" {
			return fmt.Errorf("line %d: mixed native and translated motion representation", line.number)
		}
	}
	return nil
}

func rejectNativeControlChars(body []byte) error {
	for i, b := range body {
		if b < 32 && b != '\t' && b != '\n' && b != '\r' {
			return fmt.Errorf("unexpected control character at byte %d", i)
		}
		if b == 127 {
			return fmt.Errorf("unexpected control character at byte %d", i)
		}
	}
	return nil
}

func nativeCommandWord(line []byte) (string, []byte, error) {
	text := line
	if i := bytes.IndexByte(text, ';'); i >= 0 {
		text = bytes.TrimSpace(text[:i])
	}
	if len(text) == 0 {
		return "", nil, fmt.Errorf("empty executable line")
	}
	fields := bytes.Fields(text)
	if len(fields) == 0 {
		return "", nil, fmt.Errorf("empty executable line")
	}
	word := string(fields[0])
	if word != strings.ToUpper(word) {
		return "", nil, fmt.Errorf("ambiguous command %s", word)
	}
	for _, c := range word {
		if (c < 'A' || c > 'Z') && (c < '0' || c > '9') && c != '_' {
			return "", nil, fmt.Errorf("malformed command %s", word)
		}
	}
	for _, field := range fields[1:] {
		token := string(field)
		if nativeExecutableCommands[token] {
			return "", nil, fmt.Errorf("multiple commands on one line")
		}
	}
	return word, bytes.TrimSpace(text[len(fields[0]):]), nil
}

func validateNativeArgs(word string, rest []byte) error {
	fields := bytes.Fields(rest)
	switch word {
	case "G28", "M105", "M107", "M82":
		if len(fields) != 0 {
			return fmt.Errorf("%s does not take arguments in the native sample", word)
		}
	case "M104", "M109", "M106":
		return requireNativePrefixed(fields, map[byte]bool{'S': true}, []byte{'S'})
	case "G92":
		return requireNativePrefixed(fields, map[byte]bool{'E': true}, []byte{'E'})
	case "M84":
		if len(fields) != 1 || string(fields[0]) != "XYZE" {
			return fmt.Errorf("M84 requires XYZE")
		}
	case "SET_PRINT_STATS_INFO":
		if len(fields) != 1 || !nativeLayerArg.Match(fields[0]) {
			return fmt.Errorf("SET_PRINT_STATS_INFO requires TOTAL_LAYER or CURRENT_LAYER")
		}
	case "G0":
		if err := requireNativePrefixed(fields, map[byte]bool{'F': true, 'X': true, 'Y': true, 'Z': true}, nil); err != nil {
			return err
		}
		if !nativeHasAny(fields, 'X', 'Y', 'Z') {
			return fmt.Errorf("G0 requires X, Y, or Z")
		}
	case "G1":
		if err := requireNativePrefixed(fields, map[byte]bool{'F': true, 'X': true, 'E': true}, []byte{'E'}); err != nil {
			return err
		}
	case "W0":
		if err := requireNativePrefixed(fields, map[byte]bool{'F': true, 'X': true, 'Y': true, 'Z': true}, []byte{'X', 'Y'}); err != nil {
			return err
		}
	case "K1":
		if err := requireNativePrefixed(fields, map[byte]bool{'F': true, 'X': true, 'Y': true, 'E': true}, nil); err != nil {
			return err
		}
		if !nativeHasAny(fields, 'X', 'Y', 'E') {
			return fmt.Errorf("K1 requires X, Y, or E")
		}
	default:
		return fmt.Errorf("unsupported native command %s", word)
	}
	return nil
}

func requireNativePrefixed(fields [][]byte, allowed map[byte]bool, required []byte) error {
	seen := map[byte]bool{}
	for _, field := range fields {
		if len(field) < 2 {
			return fmt.Errorf("malformed argument %s", field)
		}
		prefix := field[0]
		if prefix >= 'a' && prefix <= 'z' {
			return fmt.Errorf("ambiguous argument %s", field)
		}
		if !allowed[prefix] {
			return fmt.Errorf("unexpected argument %s", field)
		}
		if seen[prefix] {
			return fmt.Errorf("duplicate argument %s", field)
		}
		if !nativeNumber.Match(field[1:]) {
			return fmt.Errorf("malformed numeric argument %s", field)
		}
		seen[prefix] = true
	}
	for _, need := range required {
		if !seen[need] {
			return fmt.Errorf("missing required argument %c", need)
		}
	}
	return nil
}

func nativeHasAny(fields [][]byte, letters ...byte) bool {
	for _, field := range fields {
		if len(field) == 0 {
			continue
		}
		for _, letter := range letters {
			if field[0] == letter {
				return true
			}
		}
	}
	return false
}
