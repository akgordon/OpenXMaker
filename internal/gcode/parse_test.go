package gcode

import (
	"bytes"
	"strings"
	"testing"
)

func TestParseInputLFAndCRLF(t *testing.T) {
	lf, err := parseInput([]byte("G1 X1\nG1 Y2\n"))
	if err != nil {
		t.Fatal(err)
	}
	if lf.LFOnly != 2 || lf.CRLF != 0 || len(lf.Lines) != 2 || string(lf.Lines[0].Text) != "G1 X1" {
		t.Fatalf("%+v", lf)
	}
	crlf, err := parseInput([]byte("G1 X1\r\nG1 Y2\r\n"))
	if err != nil {
		t.Fatal(err)
	}
	if crlf.CRLF != 2 || crlf.LFOnly != 0 || string(crlf.Lines[1].Text) != "G1 Y2" {
		t.Fatalf("%+v", crlf)
	}
}

func TestParseInputRejectsNULAndLongLine(t *testing.T) {
	if _, err := parseInput([]byte("G1\x00X1\n")); err == nil || !strings.Contains(err.Error(), "NUL") {
		t.Fatalf("nul: %v", err)
	}
	long := append(bytes.Repeat([]byte("A"), maxOrdinaryLine+1), '\n')
	if _, err := parseInput(long); err == nil || !strings.Contains(err.Error(), "exceeds") {
		t.Fatalf("long: %v", err)
	}
}

func TestParseInputRejectsControlCharacters(t *testing.T) {
	if _, err := parseInput([]byte("G1 X1\x01\n")); err == nil || !strings.Contains(err.Error(), "control character") {
		t.Fatalf("control: %v", err)
	}
	if _, err := parseInput([]byte("G1 X1\x7f\n")); err == nil || !strings.Contains(err.Error(), "line 1") {
		t.Fatalf("del: %v", err)
	}
}

func TestParseInputMissingFinalNewline(t *testing.T) {
	parsed, err := parseInput([]byte("G1 X1"))
	if err != nil {
		t.Fatal(err)
	}
	if len(parsed.Lines) != 1 || string(parsed.Lines[0].Text) != "G1 X1" {
		t.Fatalf("%+v", parsed)
	}
}

func TestParsePrintTime(t *testing.T) {
	seconds, err := parsePrintTime("12m 34s")
	if err != nil || seconds != 754 {
		t.Fatalf("got %d %v", seconds, err)
	}
}

func TestHeaderRounding(t *testing.T) {
	if headerFilamentMM(430.30) != 430 {
		t.Fatalf("filament %d", headerFilamentMM(430.30))
	}
	if headerWeightG(1.28) != 1 {
		t.Fatalf("weight %d", headerWeightG(1.28))
	}
	if headerVolume(430.30) != 1035 {
		t.Fatalf("volume %d from %g", headerVolume(430.30), volumeMM3(430.30))
	}
	if headerDimension(12.70) != 13 || headerDimension(12.30) != 12 {
		t.Fatalf("dimension rounding")
	}
}

func TestParseFiniteRejectsNonFinite(t *testing.T) {
	for _, raw := range []string{"NaN", "Inf", "+Inf", ""} {
		if _, err := parseFinite(raw); err == nil {
			t.Fatalf("accepted %q", raw)
		}
	}
}

func TestParseFiniteAcceptsSupportedDecimals(t *testing.T) {
	for _, raw := range []string{"0", "0.3", ".3", "-4.5", "65.63", "9000"} {
		if _, err := parseFinite(raw); err != nil {
			t.Fatalf("%q: %v", raw, err)
		}
	}
}

func TestParseFiniteRejectsAmbiguousForms(t *testing.T) {
	for _, raw := range []string{"1e2", "1E-2", "0x1p2", "1_000", "+65.63", "1.2.3", " 1.0e1"} {
		if _, err := parseFinite(raw); err == nil {
			t.Fatalf("accepted %q", raw)
		}
	}
}
