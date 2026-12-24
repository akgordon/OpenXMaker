//go:build private

package gcode

import (
	"testing"

	"openxmaker/internal/testutil"
)

func TestValidateTranslatedCubeAndPlate(t *testing.T) {
	cube := convertPrivateGcode(t, "XMaker_Cube_Test_01.gcode")
	plate := convertPrivateGcode(t, "Phase5B2_Calibration_Plate.gcode")
	for _, tc := range []struct {
		name string
		body []byte
		size int
		hash string
	}{
		{"fresh-cube", cube, experimentalTranslatorCubeSize, experimentalTranslatorCubeSHA256},
		{"fresh-plate", plate, experimentalCalibrationPlateSize, experimentalCalibrationPlateSHA256},
	} {
		t.Run(tc.name, func(t *testing.T) {
			report, err := ValidateTranslatedXcode(tc.body, DefaultMachineLimits())
			if err != nil {
				t.Fatal(err)
			}
			if !report.Valid || report.Size != int64(tc.size) || report.SHA256 != tc.hash {
				t.Fatalf("report %+v", report)
			}
			if report.Layers == 0 || !report.MotionObserved {
				t.Fatalf("missing bounds %+v", report)
			}
			if err := ValidateExperimentalFile(tc.body); err != nil {
				t.Fatal(err)
			}
		})
	}
	if report, err := ValidateTranslatedXcode(cube, DefaultMachineLimits()); err != nil || report.Layers != 63 {
		t.Fatalf("cube layers %+v %v", report, err)
	}
	if report, err := ValidateTranslatedXcode(plate, DefaultMachineLimits()); err != nil || report.Layers != 24 {
		t.Fatalf("plate layers %+v %v", report, err)
	}
}

func convertPrivateGcode(t *testing.T, name string) []byte {
	t.Helper()
	input := testutil.PrivateBytes(t, name)
	out, _, err := Convert(input, Options{})
	if err != nil {
		t.Fatal(err)
	}
	return out
}
