//go:build private

package gcode

import (
	"bytes"
	"crypto/sha256"
	"fmt"
	"strings"
	"testing"
)

func TestPhase5B2ADefaultWidthLimits(t *testing.T) {
	limits := DefaultMachineLimits()
	if limits.MinWidth != 0.08 {
		t.Fatalf("MinWidth %g", limits.MinWidth)
	}
	if limits.MaxWidth != 0.75 {
		t.Fatalf("MaxWidth %g", limits.MaxWidth)
	}
	if limits.MaxCrossSection != 0.40 {
		t.Fatalf("MaxCrossSection %g", limits.MaxCrossSection)
	}
}

func TestPhase5B2AWidthRange(t *testing.T) {
	cube := readCubeSample(t)
	accept := []string{"0.645612", "0.70", "0.65", "0.29", "0.71"}
	for _, width := range accept {
		t.Run("accept-"+width, func(t *testing.T) {
			mut := replaceFirstWidth(t, cube, width)
			if _, _, err := Convert(mut, Options{}); err != nil {
				t.Fatal(err)
			}
		})
	}
	reject := []string{"0.750001", "0.76", "10", "0.079999"}
	for _, width := range reject {
		t.Run("reject-"+width, func(t *testing.T) {
			mut := replaceFirstWidth(t, cube, width)
			_, _, err := Convert(mut, Options{})
			if err == nil || !strings.Contains(err.Error(), "WIDTH") {
				t.Fatalf("got %v", err)
			}
			if !strings.Contains(err.Error(), "line ") {
				t.Fatalf("missing line diagnostic: %v", err)
			}
		})
	}
}

func TestPhase5B2AOrdinaryExtrusionAcceptsWidth065(t *testing.T) {
	mut := replaceFirstWidth(t, readCubeSample(t), "0.65")
	if _, _, err := Convert(mut, Options{}); err != nil {
		t.Fatal(err)
	}
}

func TestPhase5B2AExcessiveExtrusionIgnoresWidthAndType(t *testing.T) {
	cube := readCubeSample(t)
	cases := []struct {
		name string
		mut  func([]byte) []byte
	}{
		{"width-065", func(in []byte) []byte {
			mut := replaceFirstWidth(t, in, "0.65")
			return inflateCubeExtrusion(t, mut)
		}},
		{"width-070", func(in []byte) []byte {
			mut := replaceFirstWidth(t, in, "0.70")
			return inflateCubeExtrusion(t, mut)
		}},
		{"outer-wall-width-065", func(in []byte) []byte {
			mut := bytes.Replace(in, []byte(";TYPE:Inner wall\n"), []byte(";TYPE:Outer wall\n"), 1)
			mut = replaceFirstWidth(t, mut, "0.65")
			return inflateCubeExtrusion(t, mut)
		}},
		{"internal-solid-width-070", func(in []byte) []byte {
			mut := bytes.Replace(in, []byte(";TYPE:Inner wall\n"), []byte(";TYPE:Internal solid infill\n"), 1)
			mut = replaceFirstWidth(t, mut, "0.70")
			return inflateCubeExtrusion(t, mut)
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, _, err := Convert(tc.mut(cube), Options{})
			if err == nil || !strings.Contains(err.Error(), "cross-section") {
				t.Fatalf("got %v", err)
			}
		})
	}
}

func TestPhase5B2ACalibrationPlateConvertsAndStaysUnauthorized(t *testing.T) {
	stl := privateSampleBytes(t, "Phase5B2_Calibration_Plate.stl")
	if len(stl) == 0 {
		t.Fatal("empty calibration plate STL")
	}
	input := privateSampleBytes(t, "Phase5B2_Calibration_Plate.gcode")
	if err := rejectExecutableBedHeating(input); err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(input, []byte(";WIDTH:0.645612\n")) {
		t.Fatal("plate fixture is missing the observed 0.645612 mm WIDTH")
	}
	out, report, err := Convert(input, Options{})
	if err != nil {
		t.Fatal(err)
	}
	if !report.Experimental || report.Layers != 24 || report.TimeSeconds != 444 || report.FilamentMM != 419 || report.WeightG != 1 {
		t.Fatalf("report %+v", report)
	}
	if report.HeaderHeight != 5 {
		t.Fatalf("header height %+v", report)
	}
	inspectPreview, err := Inspect(bytes.NewReader(out))
	if err != nil {
		t.Fatal(err)
	}
	if inspectPreview.Commands["W0"] != 0 || inspectPreview.Commands["K1"] != 0 {
		t.Fatal("translated to W0/K1")
	}
	if _, ready := StoreNote(inspectPreview); ready {
		t.Fatal("converted plate must remain unready to store")
	}
}

func TestPhase5B2ACubeFingerprintUnchanged(t *testing.T) {
	input := readCubeSample(t)
	out, _, err := Convert(input, Options{})
	if err != nil {
		t.Fatal(err)
	}
	if len(out) != experimentalTranslatorCubeSize {
		t.Fatalf("cube size %d", len(out))
	}
	sum := fmt.Sprintf("%x", sha256.Sum256(out))
	if sum != experimentalTranslatorCubeSHA256 {
		t.Fatalf("cube hash %s", sum)
	}
	if err := ValidateExperimentalFile(out); err != nil {
		t.Fatal(err)
	}
	if experimentalAllowlist[0].size != experimentalCubeSize || experimentalAllowlist[0].sha256 != experimentalCubeSHA256 {
		t.Fatal("original cube fingerprint changed")
	}
	if experimentalAllowlist[1].size != experimentalTranslatorCubeSize || experimentalAllowlist[1].sha256 != experimentalTranslatorCubeSHA256 {
		t.Fatal("translator cube fingerprint changed")
	}
}

func TestPhase5B2ARejectsOneDegreeBedWorkaround(t *testing.T) {
	mut := bytes.Replace(readCubeSample(t), []byte("M104 S225\nM105\nG28"), []byte("M140 S1\nM105\nG28"), 1)
	_, _, err := Convert(mut, Options{})
	if err == nil {
		t.Fatal("startup replacement with M140 S1 converted")
	}
}

func replaceFirstWidth(t *testing.T, src []byte, width string) []byte {
	t.Helper()
	mut := bytes.Replace(src, []byte(";WIDTH:0.48\n"), []byte(";WIDTH:"+width+"\n"), 1)
	if bytes.Equal(mut, src) {
		t.Fatal("WIDTH mutation did not apply")
	}
	return mut
}

func inflateCubeExtrusion(t *testing.T, src []byte) []byte {
	t.Helper()
	mut := bytes.Replace(src, []byte("G1 X54.37 Y65.63 E5.0837\n"), []byte("G1 X54.37 Y65.63 E50\n"), 1)
	if bytes.Equal(mut, src) {
		t.Fatal("extrusion mutation did not apply")
	}
	return mut
}

func rejectExecutableBedHeating(input []byte) error {
	parsed, err := parseInput(input)
	if err != nil {
		return err
	}
	inExec := false
	for _, line := range parsed.Lines {
		text := strings.TrimSpace(string(line.Text))
		if text == "; EXECUTABLE_BLOCK_START" {
			inExec = true
			continue
		}
		if text == "; EXECUTABLE_BLOCK_END" {
			break
		}
		if !inExec || text == "" || strings.HasPrefix(text, ";") {
			continue
		}
		body := text
		if i := strings.IndexByte(body, ';'); i >= 0 {
			body = strings.TrimSpace(body[:i])
		}
		fields := strings.Fields(body)
		if len(fields) == 0 {
			continue
		}
		switch fields[0] {
		case "M140", "M190", "M141":
			return fmt.Errorf("line %d: executable bed-heating command %s", line.Number, fields[0])
		}
	}
	return nil
}
