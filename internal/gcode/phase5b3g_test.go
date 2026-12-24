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

func insertAfterStartupFan(t *testing.T, src []byte, command string) []byte {
	t.Helper()
	mut := bytes.Replace(src, []byte("M106 S0\n"), []byte("M106 S0\n"+command+"\n"), 1)
	if bytes.Equal(mut, src) {
		t.Fatal("startup fan insertion point missing")
	}
	return mut
}

func TestBedTemperaturePlaceholdersAreRemoved(t *testing.T) {
	base := syntheticBarGcode(t)
	commands := []string{
		"M140 S0",
		"M140 S1",
		"M190 S0",
		"M190 S1",
		"M140 S0 ; placeholder",
		"M190 S1.0 ; wait placeholder",
		"M140 S00",
		"M190 S1.000",
		"M140 S0.0",
		"M190 S01",
	}
	for _, command := range commands {
		t.Run(command, func(t *testing.T) {
			src := insertAfterStartupFan(t, base, command)
			out, report, err := Convert(src, Options{})
			if err != nil {
				t.Fatal(err)
			}
			if report.BedTemperatureCommandsRemoved != 1 {
				t.Fatalf("removed %d", report.BedTemperatureCommandsRemoved)
			}
			if bytes.Contains(out, []byte("M140")) || bytes.Contains(out, []byte("M190")) {
				t.Fatal("translated output still contains a bed temperature command")
			}
			if !bytes.Contains(out, []byte("M104 S225\r\n")) || !bytes.Contains(out, []byte("M109 S225\r\n")) || !bytes.Contains(out, []byte("M104 S0\r\n")) {
				t.Fatal("nozzle temperature commands changed")
			}
			if _, err := ValidateTranslatedXcode(out, DefaultMachineLimits()); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestBedTemperatureRejectsUnsupportedAndMalformed(t *testing.T) {
	base := syntheticBarGcode(t)
	cases := []struct {
		name    string
		command string
		want    string
	}{
		{"unsupported-2", "M140 S2", "unsupported command M140"},
		{"unsupported-55", "M190 S55", "unsupported command M190"},
		{"negative", "M140 S-1", "unsupported command M140"},
		{"fraction", "M190 S0.5", "unsupported command M190"},
		{"missing-s", "M140", "expected S parameter"},
		{"duplicate-s", "M140 S1 S1", "expected S parameter"},
		{"extra-param", "M190 S1 P1", "expected S parameter"},
		{"nan", "M140 SNaN", "non-finite number"},
		{"inf", "M190 SInf", "non-finite number"},
		{"malformed", "M140 S1mm", "unsupported numeric form"},
		{"two-commands", "M140 S1 M104 S225", "expected S parameter"},
		{"m141", "M141 S1", "unsupported command M141"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			src := insertAfterStartupFan(t, base, tc.command)
			_, _, err := Convert(src, Options{})
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("got %v want %q", err, tc.want)
			}
		})
	}
}

func TestBedTemperatureDoesNotBypassSequencing(t *testing.T) {
	base := syntheticBarGcode(t)
	replaced := bytes.Replace(base, []byte("M104 S225\nM105\nG28"), []byte("M140 S1\nM105\nG28"), 1)
	if bytes.Equal(replaced, base) {
		t.Fatal("startup mutation did not apply")
	}
	if _, _, err := Convert(replaced, Options{}); err == nil {
		t.Fatal("startup replacement converted")
	}
	afterEnd := bytes.Replace(base, []byte(";End of Gcode\n"), []byte("M140 S1\n;End of Gcode\n"), 1)
	if _, _, err := Convert(afterEnd, Options{}); err == nil {
		t.Fatal("bed command after shutdown converted")
	}
}

func TestBedTemperatureDoesNotBypassRoundingRestrictions(t *testing.T) {
	src := withLayer1Continuation(t, syntheticBarGcode(t), "M140 S1\nG1 X40 Y50 E7.00004\n", 7.00004)
	_, _, err := Convert(src, Options{})
	if err == nil {
		t.Fatal("bed command between deposit and continuation converted")
	}
}

func TestIndependentValidatorRejectsBedTemperatureCommands(t *testing.T) {
	out, _, err := Convert(syntheticBarGcode(t), Options{})
	if err != nil {
		t.Fatal(err)
	}
	for _, command := range []string{"M140 S0", "M140 S1", "M190 S0", "M190 S1"} {
		mut := bytes.Replace(out, []byte("M104 S225\r\nM105\r\nG28"), []byte(command+"\r\nM105\r\nG28"), 1)
		if bytes.Equal(mut, out) {
			t.Fatalf("validator mutation for %s did not apply", command)
		}
		if _, err := ValidateTranslatedXcode(mut, DefaultMachineLimits()); err == nil || !strings.Contains(err.Error(), "unsupported command") {
			t.Fatalf("%s: %v", command, err)
		}
	}
}

func TestHistoricalOutputsUnchangedWithoutBedCommands(t *testing.T) {
	historicalCube := requireHistoricalAuthorizedXcode(t, "Phase5_Cube.xcode", experimentalTranslatorCubeSize, experimentalTranslatorCubeSHA256)
	historicalPlate := requireHistoricalAuthorizedXcode(t, "Phase5B2_Calibration_Plate.xcode", experimentalCalibrationPlateSize, experimentalCalibrationPlateSHA256)
	historicalClip := requireHistoricalCableClipXcode(t)

	assertHistoricalModelWithoutBedCommands(t, "XMaker_Cube_Test_01.gcode", historicalCube, 0)
	assertRegeneratedAuthorizedModel(t, "XMaker_Cube_Test_01.gcode", historicalCube, experimentalTranslatorCubeSize, experimentalTranslatorCubeSHA256)

	assertHistoricalModelWithoutBedCommands(t, "Phase5B2_Calibration_Plate.gcode", historicalPlate, 0)
	assertRegeneratedAuthorizedModel(t, "Phase5B2_Calibration_Plate.gcode", historicalPlate, experimentalCalibrationPlateSize, experimentalCalibrationPlateSHA256)

	assertHistoricalCableClipUnchangedWithoutBedCommands(t, historicalClip)
}

func assertHistoricalModelWithoutBedCommands(t *testing.T, sample string, historical []byte, wantContinuations int) {
	t.Helper()
	input := privateSampleBytes(t, sample)
	out, report, err := Convert(input, Options{})
	if err != nil {
		t.Fatal(err)
	}
	if report.BedTemperatureCommandsRemoved != 0 {
		t.Fatalf("%s removed %d", sample, report.BedTemperatureCommandsRemoved)
	}
	if report.RoundingContinuations != wantContinuations {
		t.Fatalf("%s rounding continuations %d", sample, report.RoundingContinuations)
	}
	if _, err := ValidateTranslatedXcode(out, DefaultMachineLimits()); err != nil {
		t.Fatal(err)
	}
	if err := compareExecutableSemantics(historical, out); err != nil {
		t.Fatalf("%s executable semantics differ from the historical fixture: %v", sample, err)
	}
	if err := compareXcodeThumbnailPixels(historical, out); err != nil {
		t.Fatalf("%s thumbnail pixels differ from the historical fixture: %v", sample, err)
	}
}

func requireHistoricalCableClipXcode(t *testing.T) []byte {
	t.Helper()
	body, path, err := readReviewedTranslatedXcode("Phase5B3D_Cable_Clip.xcode")
	if err != nil {
		t.Fatalf("historical cable clip fixture missing: %v", err)
	}
	got := fmt.Sprintf("%x", sha256.Sum256(body))
	if len(body) != 293156 || got != "78120734af1df500a5807a635f43a7aa39d59b2ce41c4df963356da158ccfe01" {
		t.Fatalf("%s size %d sha256 %s, want 293156 78120734af1df500a5807a635f43a7aa39d59b2ce41c4df963356da158ccfe01", path, len(body), got)
	}
	return body
}

func assertHistoricalCableClipUnchangedWithoutBedCommands(t *testing.T, historical []byte) {
	t.Helper()
	sample := "OpenXMaker_Cable_Clip_6mm_0.2mm_PLA_Generic Klipper Printer_6m48s.gcode"
	assertHistoricalModelWithoutBedCommands(t, sample, historical, 1)
	input := privateSampleBytes(t, sample)
	out, report, err := Convert(input, Options{})
	if err != nil {
		t.Fatal(err)
	}
	if err := ValidateExperimentalFile(out); err == nil {
		t.Fatal("cable clip must remain outside the experimental fingerprint allowlist")
	}
	if runtime.GOOS == "windows" {
		if report.OutputSize != 293156 || report.OutputSHA256 != "78120734af1df500a5807a635f43a7aa39d59b2ce41c4df963356da158ccfe01" {
			t.Fatalf("cable clip Windows identity changed: %d %s", report.OutputSize, report.OutputSHA256)
		}
		return
	}
	if report.OutputSize == 293156 && report.OutputSHA256 == "78120734af1df500a5807a635f43a7aa39d59b2ce41c4df963356da158ccfe01" {
		return
	}
	if err := compareExecutableSemantics(historical, out); err != nil {
		t.Fatalf("cable clip executable semantics differ from the historical fixture: %v", err)
	}
	if err := compareXcodeThumbnailPixels(historical, out); err != nil {
		t.Fatalf("cable clip thumbnail pixels differ from the historical fixture: %v", err)
	}
}
