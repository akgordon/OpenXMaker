//go:build private

package app

import (
	"testing"

	"openxmaker/internal/gcode"
	"openxmaker/internal/testutil"
)

func TestClassifyExperimentalFingerprintsRemain(t *testing.T) {
	fixtures := []struct {
		name string
		file string
	}{
		{"historical", "XMaker_Cube_Test_01_UNVALIDATED.xcode"},
		{"cube", "Phase5_Cube.xcode"},
		{"plate", "Phase5B2_Calibration_Plate.xcode"},
	}
	for _, fixture := range fixtures {
		t.Run(fixture.name, func(t *testing.T) {
			body := testutil.PrivateBytes(t, fixture.file)
			if err := gcode.ValidateExperimentalFile(body); err != nil {
				t.Fatal(err)
			}
			class, err := ClassifyPrintContent(body)
			if err != nil || class != PrintClassExperimental {
				t.Fatalf("class %s %v", class, err)
			}
			if err := ProductionStartAllowed(class); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestPrivateGenuineNativeSample(t *testing.T) {
	native := testutil.PrivateBytes(t, "cube_0_01_125709.xcode")
	if err := ClassifyNativeStructure(native); err != nil {
		t.Fatal(err)
	}
	class, err := ClassifyPrintContent(native)
	if err != nil || class != PrintClassNative {
		t.Fatalf("class %s %v", class, err)
	}
}
