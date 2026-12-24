//go:build private

package main

import (
	"testing"

	"openxmaker/internal/testutil"
)

func TestProductionExperimentalFingerprintsRemainAuthorized(t *testing.T) {
	for _, name := range []string{"XMaker_Cube_Test_01_UNVALIDATED.xcode", "Phase5_Cube.xcode", "Phase5B2_Calibration_Plate.xcode"} {
		body := testutil.PrivateBytes(t, name)
		class, err := classifyPrintContent(body)
		if err != nil || class != printClassExperimental {
			t.Fatalf("%s class %s %v", name, class, err)
		}
	}
}
