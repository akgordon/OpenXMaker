//go:build private

package gcode

import (
	"bytes"
	"crypto/sha256"
	"fmt"
	"runtime"
	"strings"
	"testing"
)

func TestPhase5B3E2DefaultWidthLimits(t *testing.T) {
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
	if limits.MaxVolumetric != 8 || limits.FlowTolerance != 0.15 {
		t.Fatalf("flow limits %g + %g", limits.MaxVolumetric, limits.FlowTolerance)
	}
}

func TestPhase5B3E2WidthRangeConvertAndValidate(t *testing.T) {
	cube := readCubeSample(t)
	accept := []string{"0.08", "0.0909198", "0.160967", "0.29", "0.30", "0.70", "0.737283", "0.75"}
	for _, width := range accept {
		t.Run("accept-"+width, func(t *testing.T) {
			mut := replaceFirstWidth(t, cube, width)
			out, _, err := Convert(mut, Options{})
			if err != nil {
				t.Fatal(err)
			}
			if _, err := ValidateTranslatedXcode(out, DefaultMachineLimits()); err != nil {
				t.Fatal(err)
			}
		})
	}
	reject := []string{"0.079999", "0.07", "0", "-0.08", "0.750001", "0.76", "10"}
	for _, width := range reject {
		t.Run("reject-"+width, func(t *testing.T) {
			mut := replaceFirstWidth(t, cube, width)
			_, _, err := Convert(mut, Options{})
			if err == nil || !strings.Contains(err.Error(), "WIDTH") {
				t.Fatalf("convert got %v", err)
			}
			if !strings.Contains(err.Error(), "line ") {
				t.Fatalf("missing line diagnostic: %v", err)
			}
		})
	}
}

func TestPhase5B3E2RejectsMalformedWidth(t *testing.T) {
	cube := readCubeSample(t)
	for _, width := range []string{"", "abc", "NaN", "Inf", "-Inf", "0.08mm", "1e-2"} {
		t.Run("malformed-"+width, func(t *testing.T) {
			mut := bytes.Replace(cube, []byte(";WIDTH:0.48\n"), []byte(";WIDTH:"+width+"\n"), 1)
			if bytes.Equal(mut, cube) {
				t.Fatal("WIDTH mutation did not apply")
			}
			_, _, err := Convert(mut, Options{})
			if err == nil || !strings.Contains(err.Error(), "WIDTH") {
				t.Fatalf("got %v", err)
			}
		})
	}
}

func TestPhase5B3E2TypeCannotBypassWidthValidation(t *testing.T) {
	cube := readCubeSample(t)
	cases := []struct {
		name  string
		typ   string
		width string
	}{
		{"gap-infill-narrow", ";TYPE:Gap infill\n", "0.07"},
		{"internal-solid-wide", ";TYPE:Internal solid infill\n", "0.76"},
		{"outer-wall-narrow", ";TYPE:Outer wall\n", "0.07"},
		{"custom-wide", ";TYPE:Custom\n", "0.76"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			mut := bytes.Replace(cube, []byte(";TYPE:Inner wall\n"), []byte(tc.typ), 1)
			mut = replaceFirstWidth(t, mut, tc.width)
			_, _, err := Convert(mut, Options{})
			if err == nil || !strings.Contains(err.Error(), "WIDTH") {
				t.Fatalf("got %v", err)
			}
		})
	}
}

func TestPhase5B3E2AcceptedWidthCannotBypassCrossSection(t *testing.T) {
	cube := readCubeSample(t)
	for _, width := range []string{"0.08", "0.75"} {
		t.Run("convert-"+width, func(t *testing.T) {
			mut := inflateCubeExtrusion(t, replaceFirstWidth(t, cube, width))
			_, _, err := Convert(mut, Options{})
			if err == nil || !strings.Contains(err.Error(), "cross-section") {
				t.Fatalf("got %v", err)
			}
		})
		t.Run("independent-"+width, func(t *testing.T) {
			out, _, err := Convert(replaceFirstWidth(t, cube, width), Options{})
			if err != nil {
				t.Fatal(err)
			}
			mut := bytes.Replace(out, []byte("G1 X54.37 Y65.63 E5.0837\r\n"), []byte("G1 X54.37 Y65.63 E50\r\n"), 1)
			if bytes.Equal(mut, out) {
				t.Fatal("Xcode extrusion mutation did not apply")
			}
			_, err = ValidateTranslatedXcode(mut, DefaultMachineLimits())
			if err == nil || !strings.Contains(err.Error(), "cross-section") {
				t.Fatalf("got %v", err)
			}
		})
	}
}

func TestPhase5B3E2AcceptedWidthCannotBypassFlow(t *testing.T) {
	for _, width := range []string{"0.08", "0.75"} {
		t.Run("convert-"+width, func(t *testing.T) {
			src := replaceSyntheticWidth(t, syntheticBarGcode(t), width)
			src = inflateSyntheticFlow(t, src)
			_, _, err := Convert(src, Options{})
			if err == nil || !strings.Contains(err.Error(), "volumetric flow") {
				t.Fatalf("got %v", err)
			}
		})
		t.Run("independent-"+width, func(t *testing.T) {
			src := replaceSyntheticWidth(t, syntheticBarGcode(t), width)
			out, _, err := Convert(src, Options{})
			if err != nil {
				t.Fatal(err)
			}
			if _, err := ValidateTranslatedXcode(out, DefaultMachineLimits()); err != nil {
				t.Fatal(err)
			}
			mut := inflateSyntheticFlowXcode(t, out)
			_, err = ValidateTranslatedXcode(mut, DefaultMachineLimits())
			if err == nil || !strings.Contains(err.Error(), "volumetric flow") {
				t.Fatalf("got %v", err)
			}
		})
	}
}

func TestPhase5B3E2IndependentWidthMutations(t *testing.T) {
	out, _, err := Convert(syntheticBarGcode(t), Options{})
	if err != nil {
		t.Fatal(err)
	}
	for _, width := range []string{"0.08", "0.75"} {
		mut := bytes.Replace(out, []byte(";WIDTH:0.4\r\n"), []byte(";WIDTH:"+width+"\r\n"), 1)
		if bytes.Equal(mut, out) {
			t.Fatal("Xcode WIDTH mutation did not apply")
		}
		if _, err := ValidateTranslatedXcode(mut, DefaultMachineLimits()); err != nil {
			t.Fatalf("accepted WIDTH %s: %v", width, err)
		}
	}
	for _, width := range []string{"0.07", "0.76", "10", "NaN"} {
		mut := bytes.Replace(out, []byte(";WIDTH:0.4\r\n"), []byte(";WIDTH:"+width+"\r\n"), 1)
		if bytes.Equal(mut, out) {
			t.Fatal("Xcode WIDTH mutation did not apply")
		}
		_, err := ValidateTranslatedXcode(mut, DefaultMachineLimits())
		if err == nil || !strings.Contains(err.Error(), "WIDTH") {
			t.Fatalf("rejected WIDTH %s: %v", width, err)
		}
	}
}

func TestPhase5B3E2ExistingModelsUnchanged(t *testing.T) {
	historicalCube := requireHistoricalAuthorizedXcode(t, "Phase5_Cube.xcode", experimentalTranslatorCubeSize, experimentalTranslatorCubeSHA256)
	historicalPlate := requireHistoricalAuthorizedXcode(t, "Phase5B2_Calibration_Plate.xcode", experimentalCalibrationPlateSize, experimentalCalibrationPlateSHA256)
	assertRegeneratedAuthorizedModel(t, "XMaker_Cube_Test_01.gcode", historicalCube, experimentalTranslatorCubeSize, experimentalTranslatorCubeSHA256)
	assertRegeneratedAuthorizedModel(t, "Phase5B2_Calibration_Plate.gcode", historicalPlate, experimentalCalibrationPlateSize, experimentalCalibrationPlateSHA256)

	cubeOut, cubeReport, err := Convert(readCubeSample(t), Options{})
	if err != nil {
		t.Fatal(err)
	}
	if cubeReport.HeaderWidth != 13 || cubeReport.HeaderDepth != 13 || cubeReport.HeaderHeight != 13 {
		t.Fatalf("cube header %+v", cubeReport)
	}
	if _, err := ValidateTranslatedXcode(cubeOut, DefaultMachineLimits()); err != nil {
		t.Fatal(err)
	}

	clipIn := privateSampleBytes(t, "OpenXMaker_Cable_Clip_6mm_0.2mm_PLA_Generic Klipper Printer_6m48s.gcode")
	clipOut, clipReport, err := Convert(clipIn, Options{})
	if err != nil {
		t.Fatal(err)
	}
	if clipReport.RoundingContinuations != 1 {
		t.Fatalf("cable clip continuations %d", clipReport.RoundingContinuations)
	}
	validated, err := ValidateTranslatedXcode(clipOut, DefaultMachineLimits())
	if err != nil {
		t.Fatal(err)
	}
	if !validated.Valid || validated.RoundingContinuations != 1 {
		t.Fatalf("cable clip independent validation %+v", validated)
	}
	if err := ValidateExperimentalFile(clipOut); err == nil {
		t.Fatal("cable clip must remain outside the experimental fingerprint allowlist")
	}
	again, _, err := Convert(clipIn, Options{})
	if err != nil {
		t.Fatal(err)
	}
	if err := compareExecutableSemantics(clipOut, again); err != nil {
		t.Fatal(err)
	}
	if err := compareXcodeThumbnailPixels(clipOut, again); err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS == "windows" {
		if clipReport.OutputSize != 293156 || clipReport.OutputSHA256 != "78120734af1df500a5807a635f43a7aa39d59b2ce41c4df963356da158ccfe01" {
			t.Fatalf("cable clip Windows identity changed: %d %s", clipReport.OutputSize, clipReport.OutputSHA256)
		}
	}

	native := privateSampleBytes(t, "cube_0_01_125709.xcode")
	if sum := fmt.Sprintf("%x", sha256.Sum256(native)); sum != "2eed483a4a9520200bc7fd08aa9ba00b0bf6deeb47814d742eaae3c0154a701d" {
		t.Fatalf("native sample hash %s", sum)
	}
}

func replaceSyntheticWidth(t *testing.T, src []byte, width string) []byte {
	t.Helper()
	mut := bytes.Replace(src, []byte(";WIDTH:0.4\n"), []byte(";WIDTH:"+width+"\n"), 1)
	if bytes.Equal(mut, src) {
		t.Fatal("synthetic WIDTH mutation did not apply")
	}
	return mut
}

func inflateSyntheticFlow(t *testing.T, src []byte) []byte {
	t.Helper()
	mut := bytes.Replace(src, []byte("G1 F1200\nG1 X60 Y50 E5.5\n"), []byte("G1 F9000\nG1 X60 Y50 E5.5\n"), 1)
	if bytes.Equal(mut, src) {
		t.Fatal("synthetic flow mutation did not apply")
	}
	return mut
}

func inflateSyntheticFlowXcode(t *testing.T, out []byte) []byte {
	t.Helper()
	mut := bytes.Replace(out, []byte("G1 F1200\r\nG1 X60 Y50 E5.5\r\n"), []byte("G1 F9000\r\nG1 X60 Y50 E5.5\r\n"), 1)
	if bytes.Equal(mut, out) {
		t.Fatal("Xcode flow mutation did not apply")
	}
	return mut
}
