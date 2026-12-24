package gcode

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"openxmaker/internal/testutil"
)

func TestValidateTranslatedPublicValidBar(t *testing.T) {
	out := convertPublicValidBar(t)
	report, err := ValidateTranslatedXcode(out, DefaultMachineLimits())
	if err != nil {
		t.Fatal(err)
	}
	if !report.Valid || report.Size != 2159 || report.SHA256 != "2ded1e30129a0a964ba75b4b159e910717ec7a432c8e594906e5c839fb94e6af" {
		t.Fatalf("report %+v", report)
	}
	if report.Layers != 2 || !report.MotionObserved {
		t.Fatalf("missing bounds %+v", report)
	}
	if err := ValidateExperimentalFile(out); err == nil {
		t.Fatal("public fixture must remain outside the experimental fingerprint allowlist")
	}
}

func TestValidateTranslatedSyntheticBar(t *testing.T) {
	out, _, err := Convert(syntheticBarGcode(t), Options{})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ValidateTranslatedXcode(out, DefaultMachineLimits()); err != nil {
		t.Fatal(err)
	}
	if err := ValidateExperimentalFile(out); err == nil {
		t.Fatal("synthetic output must remain outside the fingerprint allowlist")
	}
}

func TestValidateTranslatedThumbnailReencode(t *testing.T) {
	out := convertPublicValidBar(t)
	reencoded := reencodeTranslatedThumbnails(t, out)
	if bytes.Equal(out, reencoded) {
		t.Fatal("re-encoded thumbnails did not change bytes")
	}
	if sha256.Sum256(out) == sha256.Sum256(reencoded) {
		t.Fatal("re-encoded file kept the original hash")
	}
	if _, err := ValidateTranslatedXcode(reencoded, DefaultMachineLimits()); err != nil {
		t.Fatal(err)
	}
	if err := ValidateExperimentalFile(reencoded); err == nil {
		t.Fatal("re-encoded file must not keep fingerprint authorization")
	}
}

func TestValidateTranslatedHarmlessModificationChangesHash(t *testing.T) {
	out := convertPublicValidBar(t)
	mut := bytes.Replace(out, []byte(provenanceComment), []byte("; advisory provenance comment"), 1)
	if bytes.Equal(mut, out) {
		t.Fatal("provenance mutation did not apply")
	}
	report, err := ValidateTranslatedXcode(mut, DefaultMachineLimits())
	if err != nil {
		t.Fatal(err)
	}
	if report.SHA256 == fmt.Sprintf("%x", sha256.Sum256(out)) {
		t.Fatal("harmless modification kept the original hash")
	}
	headerMut := bytes.Replace(out, []byte(";TIME:65\r\n"), []byte(";TIME:66\r\n"), 1)
	if bytes.Equal(headerMut, out) {
		t.Fatal("TIME mutation did not apply")
	}
	if _, err := ValidateTranslatedXcode(headerMut, DefaultMachineLimits()); err != nil {
		t.Fatal(err)
	}
}

func TestValidateTranslatedRejectsContainerMutations(t *testing.T) {
	out := convertPublicValidBar(t)
	cases := []struct {
		name string
		mut  func([]byte) []byte
		want string
	}{
		{"missing-generator", func(in []byte) []byte {
			return bytes.Replace(in, []byte(";Generated with X-MAKER Slicer.\r\n"), []byte(";Generated with Other Slicer.\r\n"), 1)
		}, "generator"},
		{"duplicate-header", func(in []byte) []byte {
			return bytes.Replace(in, []byte(endOfHeaderPadded+"\r\n"), []byte(endOfHeaderPadded+"\r\n"+endOfHeaderPadded+"\r\n"), 1)
		}, "end-of-header"},
		{"malformed-header-end", func(in []byte) []byte {
			return bytes.Replace(in, []byte(endOfHeaderPadded), []byte(";End of header"), 1)
		}, "end-of-header"},
		{"hidden-header-command", func(in []byte) []byte {
			return bytes.Replace(in, []byte(";PRINTER:X-MAKER JOY AI+\r\n"), []byte("M104 S225\r\n"), 1)
		}, "header"},
		{"missing-image", func(in []byte) []byte {
			return bytes.Replace(in, []byte(";Start Of Image\r\n"), []byte(";Start Of Picture\r\n"), 1)
		}, "image"},
		{"command-after-end", func(in []byte) []byte {
			return append(append([]byte{}, in...), []byte("G1 X1 Y1 F6000\r\n")...)
		}, "after ;End of Gcode"},
		{"truncated", func(in []byte) []byte {
			return in[:len(in)/2]
		}, ""},
		{"lf-only", func(in []byte) []byte {
			return bytes.ReplaceAll(in, []byte("\r\n"), []byte("\n"))
		}, "CRLF"},
		{"extended-comment", func(in []byte) []byte {
			return append(append([]byte{}, in...), []byte("; extra\r\n")...)
		}, "after ;End of Gcode"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			mut := tc.mut(out)
			if bytes.Equal(mut, out) && tc.name != "truncated" {
				t.Fatalf("mutation %s did not apply", tc.name)
			}
			_, err := ValidateTranslatedXcode(mut, DefaultMachineLimits())
			if err == nil {
				t.Fatal("expected rejection")
			}
			if tc.want != "" && !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("got %v want %q", err, tc.want)
			}
		})
	}
}

func TestValidateTranslatedRejectsThumbnailMutations(t *testing.T) {
	out := convertPublicValidBar(t)
	parsed, err := parseInput(out)
	if err != nil {
		t.Fatal(err)
	}
	badBase64 := replaceLine(out, parsed.Lines[5].Text, []byte(";!!!!"))
	if _, err := ValidateTranslatedXcode(badBase64, DefaultMachineLimits()); err == nil {
		t.Fatal("malformed base64 accepted")
	}
	wrongSize := replaceLine(out, parsed.Lines[5].Text, []byte(encodeTestPNGLine(t, 47, 47)))
	if _, err := ValidateTranslatedXcode(wrongSize, DefaultMachineLimits()); err == nil {
		t.Fatal("wrong thumbnail size accepted")
	}
	oversized := replaceLine(out, parsed.Lines[6].Text, []byte(";"+base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{0x89}, maxThumbnailDecoded+1))))
	if _, err := ValidateTranslatedXcode(oversized, DefaultMachineLimits()); err == nil {
		t.Fatal("oversized thumbnail accepted")
	}
}

func TestValidateTranslatedRejectsExecutableMutations(t *testing.T) {
	out := convertPublicValidBar(t)
	cases := []struct {
		name string
		old  string
		new  string
		want string
	}{
		{"m140", "M104 S225\r\nM105\r\nG28", "M140 S1\r\nM105\r\nG28", "unsupported command M140"},
		{"m190", "M104 S225\r\nM105\r\nG28", "M190 S1\r\nM105\r\nG28", "unsupported command M190"},
		{"m141", "M104 S225\r\nM105\r\nG28", "M141 S1\r\nM105\r\nG28", "unsupported command M141"},
		{"w0", "M105\r\nG28", "W0\r\nG28", "unsupported command W0"},
		{"k1", "M105\r\nG28", "K1\r\nG28", "unsupported command K1"},
		{"dup-param", "G1 X40 Y50 Z0.3 F600", "G1 X40 X50 Z0.3 F600", "duplicate parameter"},
		{"nan", "G1 X40 Y50 Z0.3 F600", "G1 XNaN Y50 Z0.3 F600", "malformed number"},
		{"inf", "G1 X40 Y50 Z0.3 F600", "G1 XInf Y50 Z0.3 F600", "malformed number"},
		{"envelope", "G1 X40 Y50 Z0.3 F600", "G1 X200 Y50 Z0.3 F600", "outside the printable envelope"},
		{"temp", "M104 S225\r\nM105\r\nG28", "M104 S260\r\nM105\r\nG28", "unsupported nozzle temperature"},
		{"feed", "G1 X40 Y50 Z0.3 F600", "G1 X40 Y50 Z0.3 F20000", "feed"},
		{"accel", "SET_VELOCITY_LIMIT ACCEL=1500", "SET_VELOCITY_LIMIT ACCEL=2000", "ACCEL"},
		{"retract", "G1 E-4.5 F2100", "G1 E-9 F2100", "retraction"},
		{"startup", "G0 F600 X12 Y0 Z0.3", "G0 F600 X12 Y0 Z0.4", "startup"},
		{"shutdown", "M84 XYZE", "M84 XY", "retraction"},
		{"layers", "SET_PRINT_STATS_INFO TOTAL_LAYER=2", "SET_PRINT_STATS_INFO TOTAL_LAYER=1", "layer statistics"},
		{"width", ";WIDTH:0.4", ";WIDTH:10", "WIDTH"},
		{"height", ";HEIGHT:0.3", ";HEIGHT:1.0", "HEIGHT"},
		{"cross-section", "G1 X60 Y50 E5.5", "G1 X60 Y50 E50", "cross-section"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			mut := bytes.Replace(out, []byte(tc.old), []byte(tc.new), 1)
			if bytes.Equal(mut, out) {
				t.Fatalf("mutation %s did not apply", tc.name)
			}
			_, err := ValidateTranslatedXcode(mut, DefaultMachineLimits())
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("got %v want %q", err, tc.want)
			}
		})
	}
	typeBypass := bytes.Replace(out, []byte(";TYPE:Outer wall"), []byte(";TYPE:Custom"), 1)
	typeBypass = bytes.Replace(typeBypass, []byte("G1 X60 Y50 E5.5"), []byte("G1 X60 Y50 E50"), 1)
	if _, err := ValidateTranslatedXcode(typeBypass, DefaultMachineLimits()); err == nil || !strings.Contains(err.Error(), "cross-section") {
		t.Fatalf("TYPE bypass: %v", err)
	}
	heightHeader := bytes.Replace(out, []byte(";HEIGHT:1\r\n"), []byte(";HEIGHT:99\r\n"), 1)
	if _, err := ValidateTranslatedXcode(heightHeader, DefaultMachineLimits()); err != nil {
		t.Fatalf("header HEIGHT must not override independent checks: %v", err)
	}
}

func TestReadBoundedFileRejectsOversized(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "huge.xcode")
	if err := os.WriteFile(path, bytes.Repeat([]byte("A"), MaxInputBytes+1), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := ReadBoundedFile(path); err == nil || !strings.Contains(err.Error(), "exceeds") {
		t.Fatalf("oversized read: %v", err)
	}
	small := filepath.Join(dir, "small.xcode")
	if err := os.WriteFile(small, []byte("ok"), 0o644); err != nil {
		t.Fatal(err)
	}
	got, err := ReadBoundedFile(small)
	if err != nil || string(got) != "ok" {
		t.Fatalf("supported read %q %v", got, err)
	}
}

func TestValidateTranslatedRejectsOversizedBody(t *testing.T) {
	body := bytes.Repeat([]byte("A"), MaxInputBytes+1)
	if _, err := ValidateTranslatedXcode(body, DefaultMachineLimits()); err == nil || !strings.Contains(err.Error(), "exceeds") {
		t.Fatalf("oversized body: %v", err)
	}
}

func TestValidateTranslatedRejectsLongBase64BeforeDecode(t *testing.T) {
	out := convertPublicValidBar(t)
	parsed, err := parseInput(out)
	if err != nil {
		t.Fatal(err)
	}
	payload := strings.Repeat("A", base64.StdEncoding.EncodedLen(maxThumbnailDecoded)+4)
	mut := replaceLine(out, parsed.Lines[5].Text, []byte(";"+payload))
	_, err = ValidateTranslatedXcode(mut, DefaultMachineLimits())
	if err == nil {
		t.Fatal("long base64 accepted")
	}
}

func TestValidateTranslatedLayerOrdering(t *testing.T) {
	out := convertPublicValidBar(t)
	cases := []struct {
		name string
		mut  func([]byte) []byte
		want string
	}{
		{"deposit-before-first-layer", func(in []byte) []byte {
			return bytes.Replace(in, []byte("SET_PRINT_STATS_INFO TOTAL_LAYER=2\r\n"), []byte("SET_PRINT_STATS_INFO TOTAL_LAYER=2\r\nG1 X20 Y20 E30\r\n"), 1)
		}, "active layer"},
		{"deposit-before-current-layer", func(in []byte) []byte {
			return bytes.Replace(in, []byte(";LAYER:0\r\nSET_PRINT_STATS_INFO CURRENT_LAYER=1\r\n"), []byte("G1 E4.5 F2100\r\nG1 X60 Y50 Z0.3 E5.5\r\n;LAYER:0\r\nSET_PRINT_STATS_INFO CURRENT_LAYER=1\r\n"), 1)
		}, "active layer"},
		{"misordered-layer-count", func(in []byte) []byte {
			return bytes.Replace(in, []byte(";LAYER_COUNT:2\r\nSET_PRINT_STATS_INFO TOTAL_LAYER=2\r\n"), []byte("SET_PRINT_STATS_INFO TOTAL_LAYER=2\r\n;LAYER_COUNT:2\r\n"), 1)
		}, "TOTAL_LAYER"},
		{"duplicate-z", func(in []byte) []byte {
			return bytes.Replace(in, []byte(";Z:0.3\r\n"), []byte(";Z:0.3\r\n;Z:0.3\r\n"), 1)
		}, "duplicate layer Z"},
		{"missing-layer-comment", func(in []byte) []byte {
			return bytes.Replace(in, []byte(";LAYER:0\r\n"), []byte(""), 1)
		}, "LAYER comment"},
		{"layer-before-z", func(in []byte) []byte {
			mut := bytes.Replace(in, []byte(";Z:0.3\r\n"), []byte(";LAYER:0\r\n;Z:0.3\r\n"), 1)
			return bytes.Replace(mut, []byte(";LAYER:0\r\nSET_PRINT_STATS_INFO CURRENT_LAYER=1\r\n"), []byte("SET_PRINT_STATS_INFO CURRENT_LAYER=1\r\n"), 1)
		}, "LAYER declaration before"},
		{"duplicate-layer", func(in []byte) []byte {
			return bytes.Replace(in, []byte(";LAYER:0\r\n"), []byte(";LAYER:0\r\n;LAYER:0\r\n"), 1)
		}, "duplicate LAYER"},
		{"z-after-layer", func(in []byte) []byte {
			return bytes.Replace(in, []byte(";LAYER:0\r\nSET_PRINT_STATS_INFO CURRENT_LAYER=1\r\n"), []byte(";LAYER:0\r\n;Z:0.3\r\nSET_PRINT_STATS_INFO CURRENT_LAYER=1\r\n"), 1)
		}, "layer Z after LAYER"},
		{"wrong-layer-z", func(in []byte) []byte {
			return bytes.Replace(in, []byte("G1 X40 Y50 Z0.3 F600\r\n"), []byte("G1 X40 Y50 Z0.4 F600\r\n"), 1)
		}, "deposition Z"},
		{"total-layer-late", func(in []byte) []byte {
			mut := bytes.Replace(in, []byte("SET_PRINT_STATS_INFO TOTAL_LAYER=2\r\n"), []byte(""), 1)
			return bytes.Replace(mut, []byte(";LAYER_CHANGE\r\n"), []byte(";LAYER_CHANGE\r\nSET_PRINT_STATS_INFO TOTAL_LAYER=2\r\n"), 1)
		}, "LAYER_CHANGE before TOTAL_LAYER"},
		{"empty-final-layer", func(in []byte) []byte {
			return bytes.Replace(in, []byte("SET_PRINT_STATS_INFO CURRENT_LAYER=2\r\n"), []byte("SET_PRINT_STATS_INFO CURRENT_LAYER=2\r\n;LAYER_CHANGE\r\n"), 1)
		}, "no deposition"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			mut := tc.mut(out)
			if bytes.Equal(mut, out) {
				t.Fatalf("mutation %s did not apply", tc.name)
			}
			_, err := ValidateTranslatedXcode(mut, DefaultMachineLimits())
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("got %v want %q", err, tc.want)
			}
		})
	}
	emptyIntermediate := bytes.Replace(out, []byte("SET_PRINT_STATS_INFO CURRENT_LAYER=2\r\n"), []byte("SET_PRINT_STATS_INFO CURRENT_LAYER=2\r\n;LAYER_CHANGE\r\n"), 1)
	if _, err := ValidateTranslatedXcode(emptyIntermediate, DefaultMachineLimits()); err == nil {
		t.Fatal("empty intermediate layer accepted")
	}
}

func TestValidateTranslatedRejectsAmbiguousSyntax(t *testing.T) {
	out := convertPublicValidBar(t)
	cases := []struct {
		name string
		old  string
		new  string
	}{
		{"scientific", "G1 X40 Y50 Z0.3 F600", "G1 X4.0e1 Y50 Z0.3 F600"},
		{"hex-float", "G1 X40 Y50 Z0.3 F600", "G1 X0x1p5 Y50 Z0.3 F600"},
		{"underscore", "G1 X40 Y50 Z0.3 F600", "G1 X40_0 Y50 Z0.3 F600"},
		{"plus-sign", "G1 X40 Y50 Z0.3 F600", "G1 X+40 Y50 Z0.3 F600"},
		{"two-commands", "M105\r\nG28", "M105 G28\r\nG28"},
		{"nbsp", "G1 X40 Y50 Z0.3 F600", "G1 X40\u00a0Y50 Z0.3 F600"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			mut := bytes.Replace(out, []byte(tc.old), []byte(tc.new), 1)
			if bytes.Equal(mut, out) {
				t.Fatalf("mutation %s did not apply", tc.name)
			}
			if _, err := ValidateTranslatedXcode(mut, DefaultMachineLimits()); err == nil {
				t.Fatal("ambiguous syntax accepted")
			}
		})
	}
	cr := bytes.Replace(out, []byte("M105\r\n"), []byte("M105\r\r\n"), 1)
	if _, err := ValidateTranslatedXcode(cr, DefaultMachineLimits()); err == nil {
		t.Fatal("embedded CR accepted")
	}
}

func FuzzParseTranslatedContainer(f *testing.F) {
	if body, err := os.ReadFile(filepath.Join("..", "..", "testdata", "public", "valid_bar.gcode")); err == nil {
		if out, _, err := Convert(body, Options{}); err == nil {
			f.Add(out)
		}
	}
	f.Add([]byte(";Generated with X-MAKER Slicer.\r\n"))
	f.Add([]byte{0, 1, 2})
	f.Fuzz(func(t *testing.T, data []byte) {
		if len(data) > 1<<20 {
			return
		}
		_, _, _ = parseTranslatedContainer(data)
	})
}

func FuzzValidateTranslatedXcode(f *testing.F) {
	if body, err := os.ReadFile(filepath.Join("..", "..", "testdata", "public", "valid_bar.gcode")); err == nil {
		if out, _, err := Convert(body, Options{}); err == nil {
			f.Add(out)
		}
	}
	f.Add([]byte("G1 X1\r\n"))
	f.Fuzz(func(t *testing.T, data []byte) {
		if len(data) > 1<<20 {
			return
		}
		_, _ = ValidateTranslatedXcode(data, DefaultMachineLimits())
	})
}

func convertPublicValidBar(t *testing.T) []byte {
	t.Helper()
	input, err := os.ReadFile(filepath.Join("..", "..", "testdata", "public", "valid_bar.gcode"))
	if err != nil {
		t.Fatal(err)
	}
	out, _, err := Convert(input, Options{})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func readReviewedTranslatedXcode(name string) ([]byte, string, error) {
	path, body, err := testutil.LookupPrivate(name)
	return body, path, err
}

func replaceLine(file, old, new []byte) []byte {
	return bytes.Replace(file, append(append([]byte{}, old...), '\r', '\n'), append(append([]byte{}, new...), '\r', '\n'), 1)
}

func encodeTestPNGLine(t *testing.T, width, height int) string {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, width, height))
	for y := 0; y < height; y++ {
		for x := 0; x < width; x++ {
			img.SetNRGBA(x, y, color.NRGBA{R: 10, G: 20, B: 30, A: 255})
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	return ";" + base64.StdEncoding.EncodeToString(buf.Bytes())
}

func reencodeTranslatedThumbnails(t *testing.T, body []byte) []byte {
	t.Helper()
	parsed, err := parseInput(body)
	if err != nil {
		t.Fatal(err)
	}
	out := body
	for _, index := range []int{5, 6} {
		raw, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(string(parsed.Lines[index].Text), ";"))
		if err != nil {
			t.Fatal(err)
		}
		img, err := png.Decode(bytes.NewReader(raw))
		if err != nil {
			t.Fatal(err)
		}
		var buf bytes.Buffer
		enc := png.Encoder{CompressionLevel: png.BestSpeed}
		if err := enc.Encode(&buf, img); err != nil {
			t.Fatal(err)
		}
		line := []byte(";" + base64.StdEncoding.EncodeToString(buf.Bytes()))
		out = replaceLine(out, parsed.Lines[index].Text, line)
	}
	return out
}
