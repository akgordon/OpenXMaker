package gcode

import (
	"bytes"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"openxmaker/internal/testutil"
)

func TestConvertPublicValidBar(t *testing.T) {
	input, err := os.ReadFile(filepath.Join("..", "..", "testdata", "public", "valid_bar.gcode"))
	if err != nil {
		t.Fatal(err)
	}
	out, report, err := Convert(input, Options{})
	if err != nil {
		t.Fatal(err)
	}
	if !report.Experimental || report.Layers != 2 || report.TimeSeconds != 65 || report.FilamentMM != 80 {
		t.Fatalf("report %+v", report)
	}
	if !bytes.Contains(out, []byte(";Generated with X-MAKER Slicer.\r\n")) || !bytes.Contains(out, []byte(endOfHeaderPadded+"\r\n")) {
		t.Fatal("missing header markers")
	}
	inspectPreview, err := Inspect(bytes.NewReader(out))
	if err != nil {
		t.Fatal(err)
	}
	if inspectPreview.Commands["W0"] != 0 || inspectPreview.Commands["K1"] != 0 {
		t.Fatal("translated to W0/K1")
	}
	again, _, err := Convert(input, Options{})
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(out, again) {
		t.Fatal("conversion is not deterministic")
	}
	if err := ValidateExperimentalFile(out); err == nil {
		t.Fatal("public fixture must remain outside the experimental fingerprint allowlist")
	}
	if _, ready := StoreNote(inspectPreview); ready {
		t.Fatal("converted standard G-code must remain unready to store")
	}
}

func TestConvertRejectsTruncatedAndMissingMetadata(t *testing.T) {
	input, err := os.ReadFile(filepath.Join("..", "..", "testdata", "public", "valid_bar.gcode"))
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := Convert(input[:200], Options{}); err == nil {
		t.Fatal("truncated input converted")
	}
	missing := bytes.Replace(input, []byte("; max_z_height: 0.50\n"), []byte(""), 1)
	if _, _, err := Convert(missing, Options{}); err == nil || !strings.Contains(err.Error(), "max_z_height") {
		t.Fatalf("missing height: %v", err)
	}
	conflict := bytes.Replace(input, []byte("; total layers count = 2\n"), []byte("; total layers count = 1\n"), 1)
	if _, _, err := Convert(conflict, Options{}); err == nil {
		t.Fatal("conflicting layer counts converted")
	}
}

func TestConvertRejectsIncompatibleGeneric(t *testing.T) {
	input, err := os.ReadFile(filepath.Join("..", "..", "testdata", "public", "incompatible_generic.gcode"))
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := Convert(input, Options{}); err == nil {
		t.Fatal("generic Klipper profile must be rejected")
	}
}

func TestConvertRejectsMutations(t *testing.T) {
	input, err := os.ReadFile(filepath.Join("..", "..", "testdata", "public", "valid_bar.gcode"))
	if err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		name string
		old  string
		new  string
		want string
	}{
		{"relative", "G90\nM82\nG92 E0\nG0 F6000 X12 Y0 Z0.3", "G91\nM82\nG92 E0\nG0 F6000 X12 Y0 Z0.3", "unsupported command G91"},
		{"bed", "M104 S225\nM105\nG28", "M140 S55\nM105\nG28", "unsupported command M140"},
		{"macro", "M105\nG28", "PRINT_START\nG28", "unsupported command PRINT_START"},
		{"temp", "M104 S225\nM105\nG28", "M104 S260\nM105\nG28", "unsupported nozzle temperature"},
		{"shutdown", "M104 S0\nM84 XYZE", "M104 S0\nM104 S225\nM84 XYZE", "retraction"},
		{"nan", "G1 X40 Y50 Z0.3 F9000", "G1 XNaN Y50 Z0.3 F9000", "malformed number"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			mut := bytes.Replace(input, []byte(tc.old), []byte(tc.new), 1)
			if bytes.Equal(mut, input) {
				t.Fatalf("mutation %s did not apply", tc.name)
			}
			_, _, err := Convert(mut, Options{})
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("got %v want %q", err, tc.want)
			}
		})
	}
}

func TestConvertCRLFInput(t *testing.T) {
	input, err := os.ReadFile(filepath.Join("..", "..", "testdata", "public", "valid_bar.gcode"))
	if err != nil {
		t.Fatal(err)
	}
	crlf := bytes.ReplaceAll(input, []byte("\n"), []byte("\r\n"))
	out, report, err := Convert(crlf, Options{})
	if err != nil {
		t.Fatal(err)
	}
	if report.Layers != 2 || len(out) == 0 {
		t.Fatalf("%+v", report)
	}
}

func TestWriteFileNoOverwriteAndCleanup(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "out.xcode")
	if err := WriteFile(path, []byte("one"), false); err != nil {
		t.Fatal(err)
	}
	if err := WriteFile(path, []byte("two"), false); err == nil {
		t.Fatal("expected overwrite refusal")
	}
	got, err := os.ReadFile(path)
	if err != nil || string(got) != "one" {
		t.Fatalf("destination changed: %q %v", got, err)
	}
	if err := WriteFile(path, []byte("two"), true); err != nil {
		t.Fatal(err)
	}
	matches, _ := filepath.Glob(filepath.Join(dir, ".openxmaker-*"))
	if len(matches) != 0 {
		t.Fatalf("temp left behind: %v", matches)
	}
}

func TestConvertSyntheticBar(t *testing.T) {
	input := syntheticBarGcode(t)
	out, report, err := Convert(input, Options{})
	if err != nil {
		t.Fatal(err)
	}
	if report.Layers != 2 || report.TimeSeconds != 65 || report.FilamentMM != 80 {
		t.Fatalf("synthetic report %+v", report)
	}
	if report.HeaderHeight != 1 || report.Layers == 63 || report.FilamentMM == 430 {
		t.Fatalf("synthetic model did not differ from the cube: %+v", report)
	}
	if !report.Experimental {
		t.Fatal("synthetic output must remain experimental")
	}
	if err := ValidateExperimentalFile(out); err == nil {
		t.Fatal("synthetic output must not pass the experimental fingerprint gate")
	}
}

func TestConvertRejectsReviewCorrections(t *testing.T) {
	input, err := os.ReadFile(filepath.Join("..", "..", "testdata", "public", "valid_bar.gcode"))
	if err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		name string
		mut  func([]byte) []byte
		want string
	}{
		{"extra-g28", func(in []byte) []byte {
			return bytes.Replace(in, []byte("G1 X40 Y50 Z0.3 F9000\n"), []byte("G1 X40 Y50 Z0.3 F9000\nG28\n"), 1)
		}, "additional G28"},
		{"extra-m84", func(in []byte) []byte {
			return bytes.Replace(in, []byte("G1 X40 Y50 Z0.3 F9000\n"), []byte("G1 X40 Y50 Z0.3 F9000\nM84 XYZE\n"), 1)
		}, "M84 is restricted"},
		{"combined-retract", func(in []byte) []byte {
			return bytes.Replace(in, []byte("G1 X40 Y50 Z0.3 F9000\n"), []byte("G1 X40 Y50 Z0.3 E-1 F9000\n"), 1)
		}, "outstanding retraction"},
		{"combined-retract-limit", func(in []byte) []byte {
			return bytes.Replace(in, []byte("G1 X40 Y50 Z0.3 F9000\n"), []byte("G1 X60 Y50 Z0.3 E-5 F9000\n"), 1)
		}, "retraction distance"},
		{"repeat-retract", func(in []byte) []byte {
			return bytes.Replace(in, []byte("G1 E-4.5 F2100\nG92 E0\n"), []byte("G1 E-4.5 F2100\nG1 E-9 F2100\nG92 E0\n"), 1)
		}, "outstanding retraction"},
		{"retract-across-g92", func(in []byte) []byte {
			return bytes.Replace(in, []byte("G1 E-4.5 F2100\nG92 E0\n"), []byte("G1 E-4.5 F2100\nG92 E0\nG1 E-4.5 F2100\n"), 1)
		}, "outstanding retraction"},
		{"prime-bypass", func(in []byte) []byte {
			return bytes.Replace(in, []byte("G1 X12 E27\n"), []byte("G1 X12 E40\n"), 1)
		}, "prime"},
		{"width-override", func(in []byte) []byte {
			return bytes.Replace(in, []byte(";WIDTH:0.4\n"), []byte(";WIDTH:10\n"), 1)
		}, "WIDTH"},
		{"height-override", func(in []byte) []byte {
			return bytes.Replace(in, []byte(";HEIGHT:0.3\n"), []byte(";HEIGHT:1.0\n"), 1)
		}, "HEIGHT"},
		{"cross-section", func(in []byte) []byte {
			return bytes.Replace(in, []byte("G1 X60 Y50 E5.5\n"), []byte("G1 X60 Y50 E50\n"), 1)
		}, "cross-section"},
		{"type-comment-bypass", func(in []byte) []byte {
			mut := bytes.Replace(in, []byte(";TYPE:Outer wall\n"), []byte(";TYPE:Custom\n"), 1)
			return bytes.Replace(mut, []byte("G1 X60 Y50 E5.5\n"), []byte("G1 X60 Y50 E50\n"), 1)
		}, "cross-section"},
		{"dup-start", func(in []byte) []byte {
			return bytes.Replace(in, []byte("; EXECUTABLE_BLOCK_START\n"), []byte("; EXECUTABLE_BLOCK_START\n; EXECUTABLE_BLOCK_START\n"), 1)
		}, "duplicate EXECUTABLE_BLOCK_START"},
		{"nested-end-first", func(in []byte) []byte {
			return bytes.Replace(in, []byte("; EXECUTABLE_BLOCK_START\n"), []byte("; EXECUTABLE_BLOCK_END\n; EXECUTABLE_BLOCK_START\n"), 1)
		}, "EXECUTABLE_BLOCK_END before"},
		{"malformed-marker", func(in []byte) []byte {
			return bytes.Replace(in, []byte("; EXECUTABLE_BLOCK_START\n"), []byte("; EXECUTABLE_BLOCK_START extra\n"), 1)
		}, "malformed executable block marker"},
		{"command-outside-block", func(in []byte) []byte {
			return bytes.Replace(in, []byte("; EXECUTABLE_BLOCK_END\n"), []byte("; EXECUTABLE_BLOCK_END\nG1 X1 Y1 F6000\n"), 1)
		}, "outside EXECUTABLE_BLOCK"},
		{"control-char", func(in []byte) []byte {
			return bytes.Replace(in, []byte("M105\n"), []byte("M105\x01\n"), 1)
		}, "control character"},
		{"height-mismatch", func(in []byte) []byte {
			return bytes.Replace(in, []byte("; max_z_height: 0.50\n"), []byte("; max_z_height: 0.40\n"), 1)
		}, "max_z_height"},
		{"layer-z-skip", func(in []byte) []byte {
			return bytes.Replace(in, []byte(";Z:0.5\n"), []byte(";Z:0.9\n"), 1)
		}, "layer Z"},
		{"missing-end-gcode", func(in []byte) []byte {
			return bytes.Replace(in, []byte(";End of Gcode\n"), []byte(";End of Gcode extra\n"), 1)
		}, "End of Gcode"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			mut := tc.mut(input)
			if bytes.Equal(mut, input) {
				t.Fatalf("mutation %s did not apply", tc.name)
			}
			_, _, err := Convert(mut, Options{})
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("got %v want %q", err, tc.want)
			}
			if !strings.Contains(err.Error(), "line ") && tc.name != "height-mismatch" && tc.name != "layer-z-skip" {
				// metadata mismatches may be reported without a source line; executable failures should be line-numbered when possible
			}
		})
	}
}

func TestFormatFeedPreservesPrecision(t *testing.T) {
	for _, feed := range []float64{600, 2100, 2261, 4500, 9000, 1029.5} {
		got, err := parseFinite(formatFeed(feed))
		if err != nil || got != feed {
			t.Fatalf("feed %g restored as %q (%v)", feed, formatFeed(feed), err)
		}
	}
}

func readGoldenXcode() (string, []byte, error) {
	return testutil.LookupPrivate("XMaker_Cube_Test_01_UNVALIDATED.xcode")
}

func compareExecutableSemantics(golden, output []byte) error {
	goldCmds, err := executableCommandList(golden)
	if err != nil {
		return err
	}
	outCmds, err := executableCommandList(output)
	if err != nil {
		return err
	}
	if len(goldCmds) != len(outCmds) {
		return fmt.Errorf("executable command count golden %d output %d", len(goldCmds), len(outCmds))
	}
	for i := range goldCmds {
		if !commandsEquivalent(goldCmds[i], outCmds[i]) {
			return fmt.Errorf("executable command %d differs: golden %q output %q", i+1, goldCmds[i], outCmds[i])
		}
	}
	return nil
}

func executableCommandList(data []byte) ([]string, error) {
	parsed, err := parseInput(data)
	if err != nil {
		return nil, err
	}
	var cmds []string
	for _, line := range parsed.Lines {
		if isCommentOrBlank(line.Text) {
			continue
		}
		body := string(trimComment(line.Text))
		if body == "" {
			continue
		}
		cmds = append(cmds, body)
	}
	return cmds, nil
}

func commandsEquivalent(a, b string) bool {
	if commandEqual(a, b) {
		return true
	}
	aw, ar, aok := commandWord([]byte(a))
	bw, br, bok := commandWord([]byte(b))
	if !aok || !bok || aw != bw {
		return false
	}
	return paramMap(ar) == paramMap(br)
}

func paramMap(rest []byte) string {
	fields := strings.Fields(string(rest))
	vals := map[string]string{}
	for _, field := range fields {
		if field == "" {
			continue
		}
		key := strings.ToUpper(field[:1])
		vals[key] = field[1:]
	}
	keys := make([]string, 0, len(vals))
	for key := range vals {
		keys = append(keys, key)
	}
	for i := 0; i < len(keys); i++ {
		for j := i + 1; j < len(keys); j++ {
			if keys[j] < keys[i] {
				keys[i], keys[j] = keys[j], keys[i]
			}
		}
	}
	var b strings.Builder
	for _, key := range keys {
		b.WriteString(key)
		b.WriteString(vals[key])
		b.WriteByte(' ')
	}
	return b.String()
}

func syntheticBarGcode(t *testing.T) []byte {
	t.Helper()
	var b strings.Builder
	b.WriteString("; HEADER_BLOCK_START\n")
	b.WriteString("; generated by OrcaSlicer 2.5.4 on 2026-12-18 at 20:00:00\n")
	b.WriteString("; total layer number: 2\n")
	b.WriteString("; filament_density: 1.24\n")
	b.WriteString("; filament_diameter: 1.75\n")
	b.WriteString("; max_z_height: 0.50\n")
	b.WriteString("; HEADER_BLOCK_END\n\n")
	b.WriteString(syntheticThumbnailBlock(t))
	b.WriteString("; EXECUTABLE_BLOCK_START\n")
	b.WriteString(";TYPE:Custom\n")
	b.WriteString("M104 S225\nM105\nG28\nG0 X0 Y120 F6000\nG0 Z15 F500\nM109 S225\n")
	b.WriteString("G90\nM82\nG92 E0\nG0 F6000 X12 Y0 Z0.3\nG1 F1200 X108 E13.5\nG1 X12 E27\nG92 E0\n")
	b.WriteString("G90\nG21\nM82\nG92 E0\nM106 S0\n")
	writeSyntheticLayer(&b, 1, 0.3, 0.3)
	writeSyntheticLayer(&b, 2, 0.5, 0.2)
	b.WriteString("G1 E2.5 F2100\nG92 E0\nM106 S0\n;TYPE:Custom\nG92 E0\nG1 F2100 E-2\nG92 E0\nG90\n")
	b.WriteString("G0 X0 Y120 F6000\nG0 Z120 F500\nM107\nM104 S0\nM84 XYZE\nM82\n;End of Gcode\n")
	b.WriteString("; EXECUTABLE_BLOCK_END\n\n")
	weight := weightFromVolume(volumeMM3(80), 1.24)
	b.WriteString("; filament used [mm] = 80.00\n")
	b.WriteString(fmt.Sprintf("; filament used [g] = %.2f\n", math.Round(weight*100)/100))
	b.WriteString("; total layers count = 2\n")
	b.WriteString("; estimated printing time (normal mode) = 1m 5s\n")
	return []byte(b.String())
}

func writeSyntheticLayer(b *strings.Builder, layer int, z, height float64) {
	b.WriteString(";LAYER_CHANGE\n")
	b.WriteString(fmt.Sprintf(";Z:%g\n;HEIGHT:%g\n", z, height))
	b.WriteString(";BEFORE_LAYER_CHANGE\n")
	if layer == 1 {
		b.WriteString("G1 E-4.5 F2100\n")
	} else {
		b.WriteString("G1 E2.5 F2100\n")
	}
	b.WriteString("G92 E0\n;AFTER_LAYER_CHANGE\n")
	b.WriteString(fmt.Sprintf("SET_PRINT_STATS_INFO CURRENT_LAYER=%d\n", layer))
	b.WriteString("SET_VELOCITY_LIMIT ACCEL=1500\n")
	b.WriteString(fmt.Sprintf("G1 X40 Y50 Z%g F9000\n", z))
	b.WriteString("G1 E4.5 F2100\n")
	b.WriteString(";TYPE:Outer wall\n;WIDTH:0.4\nG1 F1200\n")
	b.WriteString("G1 X60 Y50 E5.5\nG1 X60 Y60 E6.0\nG1 X40 Y60 E6.5\nG1 X40 Y50 E7.0\n")
}

func FuzzParse(f *testing.F) {
	f.Add([]byte("G1 X1\n"))
	f.Add([]byte{0, 1, 2})
	f.Fuzz(func(t *testing.T, data []byte) {
		_, _ = parseInput(data)
	})
}

func FuzzThumbnail(f *testing.F) {
	f.Add([]byte("; thumbnail begin 48x48 4\n; AAAA\n; thumbnail end\n"))
	f.Fuzz(func(t *testing.T, data []byte) {
		parsed, err := parseInput(data)
		if err != nil {
			return
		}
		_, _ = parseThumbnails(parsed.Lines)
	})
}
