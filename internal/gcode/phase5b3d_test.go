//go:build private

package gcode

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"fmt"
	"image"
	"image/png"
	"math"
	"os"
	"runtime"
	"strconv"
	"strings"
	"testing"
)

func TestMaxRoundingExtrusionBound(t *testing.T) {
	state := newState(DefaultMachineLimits())
	got := state.maxRoundingExtrusion()
	want := 0.40 * math.Sqrt(2) * 0.001 / filamentArea()
	if math.Abs(got-want) > 1e-15 {
		t.Fatalf("bound %g want %g", got, want)
	}
	if math.Abs(got-0.0002351846703430808) > 1e-16 {
		t.Fatalf("current-limit bound %g", got)
	}
}

func TestRoundingContinuationObservedIncrement(t *testing.T) {
	src := withLayer1Continuation(t, syntheticBarGcode(t), "G1 X40 Y50 E7.00004\n", 7.00004)
	out, report, err := Convert(src, Options{})
	if err != nil {
		t.Fatal(err)
	}
	if report.RoundingContinuations != 1 {
		t.Fatalf("continuations %d", report.RoundingContinuations)
	}
	if !bytes.Contains(out, []byte("G1 X40 Y50 E7.00004\r\n")) {
		t.Fatal("original continuation command was not preserved")
	}
	validated, err := ValidateTranslatedXcode(out, DefaultMachineLimits())
	if err != nil {
		t.Fatal(err)
	}
	if validated.RoundingContinuations != 1 {
		t.Fatalf("independent continuations %d", validated.RoundingContinuations)
	}
	if err := ValidateExperimentalFile(out); err == nil {
		t.Fatal("rounding-continuation output must remain outside the fingerprint allowlist")
	}
}

func TestRoundingContinuationThresholdBoundary(t *testing.T) {
	bound := newState(DefaultMachineLimits()).maxRoundingExtrusion()
	acceptE := 7.0 + bound
	accept := withLayer1Continuation(t, syntheticBarGcode(t), fmt.Sprintf("G1 X40 Y50 E%s\n", formatE(acceptE)), acceptE)
	if _, report, err := Convert(accept, Options{}); err != nil {
		t.Fatal(err)
	} else if report.RoundingContinuations != 1 {
		t.Fatalf("accepted continuations %d", report.RoundingContinuations)
	}
	rejectE := 7.0 + bound + 1e-7
	reject := withLayer1Continuation(t, syntheticBarGcode(t), fmt.Sprintf("G1 X40 Y50 E%s\n", formatE(rejectE)), rejectE)
	if _, _, err := Convert(reject, Options{}); err == nil || !strings.Contains(err.Error(), "rounding continuation extrusion") {
		t.Fatalf("over-bound continuation: %v", err)
	}
}

func TestRoundingContinuationRejectsAbuse(t *testing.T) {
	base := syntheticBarGcode(t)
	cases := []struct {
		name string
		mut  func([]byte) []byte
		want string
	}{
		{"excessive-0.001", func(in []byte) []byte {
			return withLayer1Continuation(t, in, "G1 X40 Y50 E7.001\n", 7.001)
		}, "rounding continuation extrusion"},
		{"excessive-4.5", func(in []byte) []byte {
			return withLayer1Continuation(t, in, "G1 X40 Y50 E11.5\n", 11.5)
		}, "rounding continuation extrusion"},
		{"second-continuation", func(in []byte) []byte {
			return withLayer1Continuation(t, in, "G1 X40 Y50 E7.00004\nG1 X40 Y50 E7.00008\n", 7.00008)
		}, "unretract without outstanding retraction"},
		{"missing-xy", func(in []byte) []byte {
			return withLayer1Continuation(t, in, "G1 E7.00004\n", 7.00004)
		}, "unretract without outstanding retraction"},
		{"after-travel", func(in []byte) []byte {
			return withLayer1Continuation(t, in, "G1 X41 Y50 F9000\nG1 X41 Y50 E7.00004\n", 7.00004)
		}, "unretract without outstanding retraction"},
		{"after-g92", func(in []byte) []byte {
			return withLayer1Continuation(t, in, "G92 E0\nG1 X40 Y50 E0.00004\n", 0.00004)
		}, "unretract without outstanding retraction"},
		{"after-layer-change", func(in []byte) []byte {
			return bytes.Replace(in, []byte("G1 X40 Y50 Z0.5 F9000\nG1 E4.5 F2100\n"), []byte("G1 X40 Y50 Z0.5 F9000\nG1 E4.5 F2100\nG1 X40 Y50 E4.50004\n"), 1)
		}, "unretract without outstanding retraction"},
		{"during-prime", func(in []byte) []byte {
			return bytes.Replace(in, []byte("G1 X12 E27\n"), []byte("G1 X12 E27\nG1 X12 Y0 E27.00004\n"), 1)
		}, "unretract without outstanding retraction"},
		{"during-shutdown", func(in []byte) []byte {
			return bytes.Replace(in, []byte("G1 F2100 E-2\n"), []byte("G1 X40 Y50 E0.00004\nG1 F2100 E-2\n"), 1)
		}, ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			mut := tc.mut(base)
			if bytes.Equal(mut, base) {
				t.Fatal("mutation did not apply")
			}
			_, _, err := Convert(mut, Options{})
			if err == nil {
				t.Fatal("abuse case converted")
			}
			if tc.want != "" && !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("got %v want %q", err, tc.want)
			}
		})
	}
}

func TestRoundingContinuationOutstandingRetraction(t *testing.T) {
	base := syntheticBarGcode(t)
	unretract := withLayer1Continuation(t, base, "G1 E2.5 F2100\nG1 X40 Y50 E2.50004\nG1 E7 F2100\n", 7.0)
	if _, report, err := Convert(unretract, Options{}); err != nil {
		t.Fatal(err)
	} else if report.RoundingContinuations != 0 {
		t.Fatalf("outstanding tiny increment was classified as rounding: %d", report.RoundingContinuations)
	}
	boundary := withLayer1Continuation(t, base, "G1 E6.999998 F2100\nG1 X40 Y50 E7.000038\n", 7.000038)
	if _, _, err := Convert(boundary, Options{}); err == nil || !strings.Contains(err.Error(), "unretract") {
		t.Fatalf("outstanding boundary: %v", err)
	}
}

func TestRoundingContinuationCombinedLimits(t *testing.T) {
	area := filamentArea()
	path := 10.0
	maxCrossE := DefaultMachineLimits().MaxCrossSection * path / area
	origCrossE := maxCrossE - 0.00005
	crossSrc := replaceLayer1Close(t, syntheticBarGcode(t),
		fmt.Sprintf("G1 X40 Y60 E6.5\nG1 X40 Y50 E%s\nG1 X40 Y50 E%s\n;LAYER_CHANGE\n", formatE(6.5+origCrossE), formatE(6.5+origCrossE+0.0001)),
		6.5+origCrossE+0.0001)
	if _, _, err := Convert(crossSrc, Options{}); err == nil || !strings.Contains(err.Error(), "cross-section") {
		t.Fatalf("combined cross-section: %v", err)
	}
	alone := replaceLayer1Close(t, syntheticBarGcode(t),
		fmt.Sprintf("G1 X40 Y60 E6.5\nG1 X40 Y50 E%s\n;LAYER_CHANGE\n", formatE(6.5+origCrossE)),
		6.5+origCrossE)
	if _, _, err := Convert(alone, Options{}); err != nil {
		t.Fatalf("original segment should pass alone: %v", err)
	}

	feed := 1500.0
	maxFlowE := (DefaultMachineLimits().MaxVolumetric + DefaultMachineLimits().FlowTolerance) * path / (area * feed / 60)
	origFlowE := maxFlowE - 0.00005
	if origFlowE*area/path >= DefaultMachineLimits().MaxCrossSection {
		t.Fatal("flow fixture exceeded cross-section; choose a higher feed")
	}
	flowSrc := replaceLayer1Close(t, syntheticBarGcode(t),
		fmt.Sprintf("G1 X40 Y60 E6.5\nG1 X40 Y50 E%s F1500\nG1 X40 Y50 E%s\n;LAYER_CHANGE\n", formatE(6.5+origFlowE), formatE(6.5+origFlowE+0.0001)),
		6.5+origFlowE+0.0001)
	if _, _, err := Convert(flowSrc, Options{}); err == nil || !strings.Contains(err.Error(), "volumetric flow") {
		t.Fatalf("combined flow: %v", err)
	}
}

func TestRoundingContinuationFeedRates(t *testing.T) {
	higher := replaceLayer1Close(t, syntheticBarGcode(t),
		"G1 X40 Y60 E6.5\nG1 X40 Y50 E7.9 F1200\nG1 X40 Y50 E7.90004 F1500\n;LAYER_CHANGE\n", 7.90004)
	if _, _, err := Convert(higher, Options{}); err == nil || !strings.Contains(err.Error(), "volumetric flow") {
		t.Fatalf("higher continuation feed: %v", err)
	}
	lower := replaceLayer1Close(t, syntheticBarGcode(t),
		"G1 X40 Y60 E6.5\nG1 X40 Y50 E7.84 F1500\nG1 X40 Y50 E7.84004 F1200\n;LAYER_CHANGE\n", 7.84004)
	out, report, err := Convert(lower, Options{})
	if err != nil {
		t.Fatal(err)
	}
	if report.RoundingContinuations != 1 {
		t.Fatalf("lower-feed continuations %d", report.RoundingContinuations)
	}
	validated, err := ValidateTranslatedXcode(out, DefaultMachineLimits())
	if err != nil {
		t.Fatal(err)
	}
	if validated.MaxFlow < 8.0 {
		t.Fatalf("combined flow used the lower continuation feed: %g", validated.MaxFlow)
	}
	overPath := withLayer1Continuation(t, syntheticBarGcode(t), "G1 X40 Y50 E7.00004 F9001\n", 7.00004)
	if _, _, err := Convert(overPath, Options{}); err == nil || !strings.Contains(err.Error(), "feed") {
		t.Fatalf("path feed limit: %v", err)
	}
}

func TestRoundingContinuationShortSegmentAndPairs(t *testing.T) {
	shortOK := replaceLayer1Close(t, syntheticBarGcode(t),
		"G1 X40 Y60 E6.5\nG1 X40.001 Y60 E6.5001\nG1 X40.001 Y60 E6.50014\n;LAYER_CHANGE\n", 6.50014)
	if _, report, err := Convert(shortOK, Options{}); err != nil {
		t.Fatal(err)
	} else if report.RoundingContinuations != 1 {
		t.Fatalf("short-segment continuations %d", report.RoundingContinuations)
	}
	shortReject := replaceLayer1Close(t, syntheticBarGcode(t),
		"G1 X40 Y60 E6.5\nG1 X40.001 Y60 E6.50016\nG1 X40.001 Y60 E6.50020\n;LAYER_CHANGE\n", 6.50020)
	if _, _, err := Convert(shortReject, Options{}); err == nil || !strings.Contains(err.Error(), "cross-section") {
		t.Fatalf("short-segment loophole: %v", err)
	}

	pairs := withLayer1Continuation(t, syntheticBarGcode(t), "G1 X40 Y50 E7.00004\n", 7.00004)
	pairs = bytes.Replace(pairs, []byte("G1 X40 Y50 E7.0\nG1 E2.5 F2100\n"), []byte("G1 X40 Y50 E7.0\nG1 X40 Y50 E7.00004\nG1 E2.50004 F2100\n"), 1)
	out, report, err := Convert(pairs, Options{})
	if err != nil {
		t.Fatal(err)
	}
	if report.RoundingContinuations != 2 {
		t.Fatalf("pair continuations %d", report.RoundingContinuations)
	}
	if _, err := ValidateTranslatedXcode(out, DefaultMachineLimits()); err != nil {
		t.Fatal(err)
	}
}

func TestRoundingContinuationPreservedContext(t *testing.T) {
	comment := withLayer1Continuation(t, syntheticBarGcode(t), ";TYPE:Outer wall\nG1 X40 Y50 E7.00004\n", 7.00004)
	if _, report, err := Convert(comment, Options{}); err != nil {
		t.Fatal(err)
	} else if report.RoundingContinuations != 1 {
		t.Fatalf("comment preservation continuations %d", report.RoundingContinuations)
	}
	accel := withLayer1Continuation(t, syntheticBarGcode(t), "SET_VELOCITY_LIMIT ACCEL=1500\nG1 X40 Y50 E7.00004\n", 7.00004)
	if _, report, err := Convert(accel, Options{}); err != nil {
		t.Fatal(err)
	} else if report.RoundingContinuations != 1 {
		t.Fatalf("accel preservation continuations %d", report.RoundingContinuations)
	}
}

func TestIndependentValidatorRejectsRoundingExploit(t *testing.T) {
	src := withLayer1Continuation(t, syntheticBarGcode(t), "G1 X40 Y50 E7.00004\n", 7.00004)
	out, _, err := Convert(src, Options{})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ValidateTranslatedXcode(out, DefaultMachineLimits()); err != nil {
		t.Fatal(err)
	}
	reuse := bytes.Replace(out, []byte("G1 X40 Y50 E7.00004\r\n"), []byte("G1 X40 Y50 E7.00004\r\nG1 X40 Y50 E7.00008\r\n"), 1)
	if bytes.Equal(reuse, out) {
		t.Fatal("reuse mutation did not apply")
	}
	if _, err := ValidateTranslatedXcode(reuse, DefaultMachineLimits()); err == nil {
		t.Fatal("independent validator accepted a reused deposition segment")
	}
	over := bytes.Replace(out, []byte("G1 X40 Y50 E7.00004\r\n"), []byte("G1 X40 Y50 E7.001\r\n"), 1)
	if _, err := ValidateTranslatedXcode(over, DefaultMachineLimits()); err == nil {
		t.Fatal("independent validator accepted an over-bound continuation")
	}
	missing := bytes.Replace(out, []byte("G1 X40 Y50 E7.00004\r\n"), []byte("G1 E7.00004\r\n"), 1)
	if _, err := ValidateTranslatedXcode(missing, DefaultMachineLimits()); err == nil {
		t.Fatal("independent validator accepted a continuation without explicit XY")
	}
}

func TestRoundingContinuationLeavesCubeAndPlateFingerprints(t *testing.T) {
	if len(experimentalAllowlist) != 3 {
		t.Fatalf("allowlist size %d", len(experimentalAllowlist))
	}
	historicalCube := requireHistoricalAuthorizedXcode(t, "Phase5_Cube.xcode", experimentalTranslatorCubeSize, experimentalTranslatorCubeSHA256)
	historicalPlate := requireHistoricalAuthorizedXcode(t, "Phase5B2_Calibration_Plate.xcode", experimentalCalibrationPlateSize, experimentalCalibrationPlateSHA256)
	originalCube := privateSampleBytes(t, "XMaker_Cube_Test_01_UNVALIDATED.xcode")
	if len(originalCube) != experimentalCubeSize || fmt.Sprintf("%x", sha256.Sum256(originalCube)) != experimentalCubeSHA256 {
		t.Fatal("historical original cube fingerprint changed")
	}
	if err := ValidateExperimentalFile(originalCube); err != nil {
		t.Fatal(err)
	}
	native := privateSampleBytes(t, "cube_0_01_125709.xcode")
	if fmt.Sprintf("%x", sha256.Sum256(native)) != "2eed483a4a9520200bc7fd08aa9ba00b0bf6deeb47814d742eaae3c0154a701d" {
		t.Fatal("genuine native sample fingerprint changed")
	}

	assertRegeneratedAuthorizedModel(t, "XMaker_Cube_Test_01.gcode", historicalCube, experimentalTranslatorCubeSize, experimentalTranslatorCubeSHA256)
	assertRegeneratedAuthorizedModel(t, "Phase5B2_Calibration_Plate.gcode", historicalPlate, experimentalCalibrationPlateSize, experimentalCalibrationPlateSHA256)
}

func TestConvertCableClipRoundingContinuation(t *testing.T) {
	stl := privateSampleBytes(t, "OpenXMaker_Cable_Clip_6mm.stl")
	if len(stl) == 0 {
		t.Fatal("empty cable clip STL")
	}
	if fmt.Sprintf("%x", sha256.Sum256(stl)) != "0b750fe91b37a658c391f16013c3e8f235bf847e9c1391cf41c78587bd844199" {
		t.Fatal("cable clip STL contents changed")
	}

	path := privateSamplePath(t, "OpenXMaker_Cable_Clip_6mm_0.2mm_PLA_Generic Klipper Printer_6m48s.gcode")
	input := privateSampleBytes(t, "OpenXMaker_Cable_Clip_6mm_0.2mm_PLA_Generic Klipper Printer_6m48s.gcode")
	sum := sha256.Sum256(input)
	if fmt.Sprintf("%x", sum[:]) != "ab9114c35b2cf0aae9cdb29ef0794e71a118f5c78ae6211e04ac8a995918a511" {
		t.Fatal("cable clip G-code contents changed")
	}
	out, report, err := Convert(input, Options{})
	if err != nil {
		t.Fatal(err)
	}
	if report.RoundingContinuations != 1 {
		t.Fatalf("cable clip continuations %d", report.RoundingContinuations)
	}
	if !bytes.Contains(out, []byte("G1 X55.866 Y59.6 E5.38357\r\n")) {
		t.Fatal("cable clip continuation command was not preserved")
	}
	validated, err := ValidateTranslatedXcode(out, DefaultMachineLimits())
	if err != nil {
		t.Fatal(err)
	}
	if !validated.Valid || validated.RoundingContinuations != 1 {
		t.Fatalf("cable clip independent validation %+v", validated)
	}
	if err := ValidateExperimentalFile(out); err == nil {
		t.Fatal("cable clip output must remain outside the fingerprint allowlist")
	}
	again, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if sha256.Sum256(again) != sum {
		t.Fatal("cable clip source was modified")
	}
}

func requireHistoricalAuthorizedXcode(t *testing.T, name string, size int, hash string) []byte {
	t.Helper()
	body, path, err := readReviewedTranslatedXcode(name)
	if err != nil {
		t.Fatalf("historical authorized fixture %s missing: %v", name, err)
	}
	got := fmt.Sprintf("%x", sha256.Sum256(body))
	if len(body) != size || got != hash {
		t.Fatalf("%s size %d sha256 %s, want %d %s", path, len(body), got, size, hash)
	}
	if err := ValidateExperimentalFile(body); err != nil {
		t.Fatal(err)
	}
	return body
}

func assertRegeneratedAuthorizedModel(t *testing.T, sample string, historical []byte, size int, hash string) {
	t.Helper()
	input := privateSampleBytes(t, sample)
	out, report, err := Convert(input, Options{})
	if err != nil {
		t.Fatal(err)
	}
	if report.RoundingContinuations != 0 {
		t.Fatalf("%s rounding continuations %d", sample, report.RoundingContinuations)
	}
	if _, err := ValidateTranslatedXcode(out, DefaultMachineLimits()); err != nil {
		t.Fatal(err)
	}
	again, _, err := Convert(input, Options{})
	if err != nil {
		t.Fatal(err)
	}
	if err := compareExecutableSemantics(out, again); err != nil {
		t.Fatal(err)
	}
	if err := compareExecutableSemantics(historical, out); err != nil {
		t.Fatalf("%s executable semantics differ from the historical authorized fixture: %v", sample, err)
	}
	if err := compareXcodeThumbnailPixels(historical, out); err != nil {
		t.Fatalf("%s thumbnail pixels differ from the historical authorized fixture: %v", sample, err)
	}
	if runtime.GOOS == "windows" {
		if report.OutputSize != int64(size) || report.OutputSHA256 != hash {
			t.Fatalf("%s Windows fingerprint changed: %d %s", sample, report.OutputSize, report.OutputSHA256)
		}
		if err := ValidateExperimentalFile(out); err != nil {
			t.Fatal(err)
		}
		return
	}
	if report.OutputSize == int64(size) && report.OutputSHA256 == hash {
		if err := ValidateExperimentalFile(out); err != nil {
			t.Fatal(err)
		}
		return
	}
	if err := ValidateExperimentalFile(out); err == nil {
		t.Fatalf("%s regenerated output with a non-historical fingerprint was authorized", sample)
	}
}

func compareXcodeThumbnailPixels(a, b []byte) error {
	left, err := parseInput(a)
	if err != nil {
		return err
	}
	right, err := parseInput(b)
	if err != nil {
		return err
	}
	if len(left.Lines) < 7 || len(right.Lines) < 7 {
		return fmt.Errorf("truncated Xcode header")
	}
	for _, index := range []int{5, 6} {
		if err := comparePNGLinePixels(left.Lines[index].Text, right.Lines[index].Text); err != nil {
			return err
		}
	}
	return nil
}

func comparePNGLinePixels(a, b []byte) error {
	left, err := decodeXcodePNGLine(a)
	if err != nil {
		return err
	}
	right, err := decodeXcodePNGLine(b)
	if err != nil {
		return err
	}
	if left.Bounds() != right.Bounds() {
		return fmt.Errorf("thumbnail bounds %v != %v", left.Bounds(), right.Bounds())
	}
	bounds := left.Bounds()
	for y := bounds.Min.Y; y < bounds.Max.Y; y++ {
		for x := bounds.Min.X; x < bounds.Max.X; x++ {
			if left.At(x, y) != right.At(x, y) {
				return fmt.Errorf("thumbnail pixel %d,%d differs", x, y)
			}
		}
	}
	return nil
}

func decodeXcodePNGLine(line []byte) (image.Image, error) {
	raw, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(string(line), ";"))
	if err != nil {
		return nil, err
	}
	return png.Decode(bytes.NewReader(raw))
}

func withLayer1Continuation(t *testing.T, src []byte, insert string, finalE float64) []byte {
	t.Helper()
	needle := []byte("G1 X40 Y50 E7.0\n;LAYER_CHANGE\n")
	if !bytes.Contains(src, needle) {
		t.Fatal("layer 1 deposit close was not found")
	}
	out := bytes.Replace(src, needle, []byte("G1 X40 Y50 E7.0\n"+insert+";LAYER_CHANGE\n"), 1)
	return bumpFirstLayerRetract(t, out, finalE)
}

func replaceLayer1Close(t *testing.T, src []byte, replacement string, finalE float64) []byte {
	t.Helper()
	needle := []byte("G1 X40 Y60 E6.5\nG1 X40 Y50 E7.0\n;LAYER_CHANGE\n")
	if !bytes.Contains(src, needle) {
		t.Fatal("layer 1 close sequence was not found")
	}
	out := bytes.Replace(src, needle, []byte(replacement), 1)
	return bumpFirstLayerRetract(t, out, finalE)
}

func bumpFirstLayerRetract(t *testing.T, src []byte, finalE float64) []byte {
	t.Helper()
	old := []byte("G1 E2.5 F2100\n")
	if !bytes.Contains(src, old) {
		t.Fatal("layer retract was not found")
	}
	next := []byte(fmt.Sprintf("G1 E%s F2100\n", formatE(finalE-4.5)))
	return bytes.Replace(src, old, next, 1)
}

func formatE(v float64) string {
	return strconv.FormatFloat(v, 'f', -1, 64)
}
