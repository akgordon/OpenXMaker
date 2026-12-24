//go:build private

package app

import (
	"testing"

	"openxmaker/internal/gcode"
	"openxmaker/internal/testutil"
)

func TestTranslatedUploadExperimentalFingerprintsRemain(t *testing.T) {
	fixtures := []struct {
		name string
		file string
		size int
		sum  string
	}{
		{"historical", "XMaker_Cube_Test_01_UNVALIDATED.xcode", 102553, "7a5d195af1207e0a0066d1838598653d5528af7217d9b7bb35aad012ba0d9d9e"},
		{"cube", "Phase5_Cube.xcode", 99376, "6c8568e7178f6ffd8c46743c49c7e6c9045800dd2c1ad0126f3112e820795724"},
		{"plate", "Phase5B2_Calibration_Plate.xcode", 200926, "90fc03a28ee07c72019e4affe663569bd26fe3139794fbc086a99b0680a463d1"},
	}
	for _, fixture := range fixtures {
		t.Run(fixture.name, func(t *testing.T) {
			body := testutil.PrivateBytes(t, fixture.file)
			if len(body) != fixture.size || PayloadSHA256(body) != fixture.sum {
				t.Fatalf("fixture identity %d %s", len(body), PayloadSHA256(body))
			}
			if err := gcode.ValidateExperimentalFile(body); err != nil {
				t.Fatal(err)
			}
		})
	}
}
