package gcode

import (
	"bytes"
	"fmt"
	"io"
	"os"
	"unicode"
	"unicode/utf8"
)

const (
	maxInputBytes   = 8 << 20
	maxOrdinaryLine = 4096
	maxCommentLine  = 32 << 10
	maxLayers       = 2000
)

// MaxInputBytes is the maximum supported G-code or Xcode input size.
const MaxInputBytes = maxInputBytes

// ReadBoundedFile reads at most MaxInputBytes+1 bytes from path by wrapping the
// file in io.LimitReader. The returned slice length is therefore bounded.
// Buffer capacity may exceed the number of bytes read. A file that grows after
// open still cannot exceed that read bound.
func ReadBoundedFile(path string) ([]byte, error) {
	if path == "" {
		return nil, lineErrorf(0, "input path is empty")
	}
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		return nil, err
	}
	if info.IsDir() {
		return nil, lineErrorf(0, "input path is a directory")
	}
	body, err := io.ReadAll(io.LimitReader(file, int64(maxInputBytes)+1))
	if err != nil {
		return nil, err
	}
	if len(body) > maxInputBytes {
		return nil, lineErrorf(0, "input exceeds %d bytes", maxInputBytes)
	}
	return body, nil
}

// LineError is a conversion or validation failure with an optional 1-based source line.
type LineError struct {
	Line int
	Msg  string
}

func (e *LineError) Error() string {
	if e == nil {
		return ""
	}
	if e.Line > 0 {
		return fmt.Sprintf("line %d: %s", e.Line, e.Msg)
	}
	return e.Msg
}

func lineErrorf(line int, format string, args ...any) *LineError {
	return &LineError{Line: line, Msg: fmt.Sprintf(format, args...)}
}

// SourceLine is one input line without its ending. Original bytes are preserved.
type SourceLine struct {
	Number int
	Text   []byte
	CRLF   bool
}

// ParsedFile is a bounded, encoding-checked split of the input.
type ParsedFile struct {
	Lines   []SourceLine
	CRLF    int
	LFOnly  int
	HasCRLF bool
	HasLF   bool
}

func parseInput(input []byte) (*ParsedFile, error) {
	if len(input) == 0 {
		return nil, lineErrorf(0, "input is empty")
	}
	if len(input) > maxInputBytes {
		return nil, lineErrorf(0, "input exceeds %d bytes", maxInputBytes)
	}
	if bytes.IndexByte(input, 0) >= 0 {
		return nil, lineErrorf(0, "input contains NUL")
	}
	if !utf8.Valid(input) {
		return nil, lineErrorf(0, "input is not valid UTF-8")
	}

	parsed := &ParsedFile{}
	start := 0
	number := 1
	for i := 0; i < len(input); i++ {
		if input[i] != '\n' {
			continue
		}
		raw := input[start:i]
		crlf := len(raw) > 0 && raw[len(raw)-1] == '\r'
		if crlf {
			raw = raw[:len(raw)-1]
			parsed.CRLF++
			parsed.HasCRLF = true
		} else {
			parsed.LFOnly++
			parsed.HasLF = true
		}
		if err := checkLineLength(number, raw); err != nil {
			return nil, err
		}
		if err := checkControlChars(number, raw); err != nil {
			return nil, err
		}
		parsed.Lines = append(parsed.Lines, SourceLine{Number: number, Text: raw, CRLF: crlf})
		start = i + 1
		number++
	}
	if start < len(input) {
		raw := input[start:]
		if err := checkLineLength(number, raw); err != nil {
			return nil, err
		}
		if err := checkControlChars(number, raw); err != nil {
			return nil, err
		}
		parsed.Lines = append(parsed.Lines, SourceLine{Number: number, Text: raw})
	}
	if len(parsed.Lines) == 0 {
		return nil, lineErrorf(0, "input has no lines")
	}
	return parsed, nil
}

func checkLineLength(number int, raw []byte) error {
	limit := maxOrdinaryLine
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) > 0 && trimmed[0] == ';' {
		limit = maxCommentLine
	}
	if len(raw) > limit {
		return lineErrorf(number, "line exceeds %d bytes", limit)
	}
	return nil
}

func checkControlChars(number int, raw []byte) error {
	for _, b := range raw {
		if b == '\t' {
			continue
		}
		if b < 0x20 || b == 0x7f {
			return lineErrorf(number, "embedded control character 0x%02x", b)
		}
	}
	return nil
}

func trimComment(line []byte) []byte {
	if i := bytes.IndexByte(line, ';'); i >= 0 {
		return bytes.TrimSpace(line[:i])
	}
	return bytes.TrimSpace(line)
}

func isCommentOrBlank(line []byte) bool {
	trimmed := bytes.TrimSpace(line)
	return len(trimmed) == 0 || trimmed[0] == ';'
}

func commandWord(line []byte) (string, []byte, bool) {
	body := trimComment(line)
	if len(body) == 0 {
		return "", nil, false
	}
	word := body
	rest := []byte(nil)
	if i := bytes.IndexByte(body, ' '); i >= 0 {
		word = body[:i]
		rest = bytes.TrimSpace(body[i+1:])
	} else if i := bytes.IndexByte(body, '\t'); i >= 0 {
		word = body[:i]
		rest = bytes.TrimSpace(body[i+1:])
	}
	return string(word), rest, true
}

func executableLineAmbiguous(line []byte) error {
	if isCommentOrBlank(line) {
		return nil
	}
	for _, r := range string(line) {
		if r > unicode.MaxASCII {
			return fmt.Errorf("non-ASCII executable syntax")
		}
		if unicode.IsSpace(r) && r != ' ' && r != '\t' {
			return fmt.Errorf("unsupported executable whitespace")
		}
	}
	return nil
}
