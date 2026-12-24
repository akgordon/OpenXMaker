//go:build private

package gcode

import (
	"crypto/sha256"
	"fmt"
	"testing"

	"openxmaker/internal/testutil"
)

func TestValidateReviewedTranslatedArtifacts(t *testing.T) {
	want := map[string]struct {
		size int
		hash string
	}{
		"Phase5_Cube.xcode":                {experimentalTranslatorCubeSize, experimentalTranslatorCubeSHA256},
		"Phase5B2_Calibration_Plate.xcode": {experimentalCalibrationPlateSize, experimentalCalibrationPlateSHA256},
	}
	for name, expected := range want {
		body := testutil.PrivateBytes(t, name)
		sum := sha256.Sum256(body)
		hash := fmt.Sprintf("%x", sum[:])
		if len(body) != expected.size || hash != expected.hash {
			t.Fatalf("%s size %d sha256 %s, want %d %s", name, len(body), hash, expected.size, expected.hash)
		}
		report, err := ValidateTranslatedXcode(body, DefaultMachineLimits())
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if !report.Valid || report.Size != int64(expected.size) || report.SHA256 != expected.hash {
			t.Fatalf("%s report %+v", name, report)
		}
	}
}

func TestHistoricalCubeFingerprintUnchanged(t *testing.T) {
	original := testutil.PrivateBytes(t, "XMaker_Cube_Test_01_UNVALIDATED.xcode")
	if len(original) != experimentalCubeSize {
		t.Fatalf("historical cube size %d", len(original))
	}
	sum := sha256.Sum256(original)
	if fmt.Sprintf("%x", sum[:]) != experimentalCubeSHA256 {
		t.Fatalf("historical cube hash %x", sum[:])
	}
	if err := ValidateExperimentalFile(original); err != nil {
		t.Fatal(err)
	}
}
