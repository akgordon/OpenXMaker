//go:build private

package gcode

import (
	"bytes"
	"strings"
	"testing"
)

func TestPhase5B2BAllowlistPreservesCubeFingerprints(t *testing.T) {
	if len(experimentalAllowlist) != 3 {
		t.Fatalf("allowlist size %d", len(experimentalAllowlist))
	}
	if experimentalAllowlist[0].size != experimentalCubeSize || experimentalAllowlist[0].sha256 != experimentalCubeSHA256 {
		t.Fatal("original cube fingerprint changed")
	}
	if experimentalAllowlist[1].size != experimentalTranslatorCubeSize || experimentalAllowlist[1].sha256 != experimentalTranslatorCubeSHA256 {
		t.Fatal("translator cube fingerprint changed")
	}
	if experimentalAllowlist[2].size != experimentalCalibrationPlateSize || experimentalAllowlist[2].sha256 != experimentalCalibrationPlateSHA256 {
		t.Fatal("calibration plate fingerprint missing")
	}
}

func TestPhase5B2BAcceptsExactCalibrationPlate(t *testing.T) {
	out := convertCalibrationPlate(t)
	if len(out) != experimentalCalibrationPlateSize {
		t.Fatalf("plate size %d", len(out))
	}
	if err := ValidateExperimentalFile(out); err != nil {
		t.Fatal(err)
	}
}

func TestPhase5B2BRejectsModifiedCalibrationPlate(t *testing.T) {
	out := convertCalibrationPlate(t)
	modified := append([]byte{}, out...)
	modified[0] ^= 0x01
	if err := ValidateExperimentalFile(modified); err == nil || !strings.Contains(err.Error(), "SHA256 mismatch") {
		t.Fatalf("single-byte modification: %v", err)
	}
	if err := ValidateExperimentalFile(out[:len(out)-1]); err == nil || !strings.Contains(err.Error(), "unexpected size") {
		t.Fatalf("truncated plate: %v", err)
	}
	extended := append(append([]byte{}, out...), 0)
	if err := ValidateExperimentalFile(extended); err == nil || !strings.Contains(err.Error(), "unexpected size") {
		t.Fatalf("extended plate: %v", err)
	}
	unrelated := bytes.Repeat([]byte{0x5a}, experimentalCalibrationPlateSize)
	if err := ValidateExperimentalFile(unrelated); err == nil || !strings.Contains(err.Error(), "SHA256 mismatch") {
		t.Fatalf("unrelated same-size file: %v", err)
	}
}

func TestPhase5B2BCubeFingerprintsStillAccepted(t *testing.T) {
	_, original, err := readGoldenXcode()
	if err != nil {
		t.Fatalf("required private fixture missing: %v", err)
	}
	if err := ValidateExperimentalFile(original); err != nil {
		t.Fatal(err)
	}
	input := privateSampleBytes(t, "XMaker_Cube_Test_01.gcode")
	cube, _, err := Convert(input, Options{})
	if err != nil {
		t.Fatal(err)
	}
	if err := ValidateExperimentalFile(cube); err != nil {
		t.Fatal(err)
	}
}

func convertCalibrationPlate(t *testing.T) []byte {
	t.Helper()
	input := privateSampleBytes(t, "Phase5B2_Calibration_Plate.gcode")
	out, _, err := Convert(input, Options{})
	if err != nil {
		t.Fatal(err)
	}
	return out
}
