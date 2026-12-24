//go:build private

package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"openxmaker/internal/gcode"
	"openxmaker/internal/testutil"
)

func TestTranslatedUploadPlanReviewedAndFreshCubePlate(t *testing.T) {
	freshCube := convertPrivateCLI(t, "XMaker_Cube_Test_01.gcode")
	freshPlate := convertPrivateCLI(t, "Phase5B2_Calibration_Plate.gcode")
	assertTranslatedPlanAccepts(t, writeTempXcode(t, "fresh-cube.xcode", freshCube), "fresh-cube.xcode", 99376, "6c8568e7178f6ffd8c46743c49c7e6c9045800dd2c1ad0126f3112e820795724", 63)
	assertTranslatedPlanAccepts(t, writeTempXcode(t, "fresh-plate.xcode", freshPlate), "fresh-plate.xcode", 200926, "90fc03a28ee07c72019e4affe663569bd26fe3139794fbc086a99b0680a463d1", 24)

	for _, tc := range []struct {
		file   string
		name   string
		size   int
		hash   string
		layers int
	}{
		{"Phase5_Cube.xcode", "Phase5_Cube.xcode", 99376, "6c8568e7178f6ffd8c46743c49c7e6c9045800dd2c1ad0126f3112e820795724", 63},
		{"Phase5B2_Calibration_Plate.xcode", "Phase5B2_Calibration_Plate.xcode", 200926, "90fc03a28ee07c72019e4affe663569bd26fe3139794fbc086a99b0680a463d1", 24},
	} {
		body := testutil.PrivateBytes(t, tc.file)
		path := writeTempXcode(t, tc.name, body)
		assertTranslatedPlanAccepts(t, path, tc.name, tc.size, tc.hash, tc.layers)
	}
}

func TestUploadPlanCalibrationPlateRequiresExperimentalFlag(t *testing.T) {
	input := testutil.PrivateBytes(t, "Phase5B2_Calibration_Plate.gcode")
	out, _, err := gcode.Convert(input, gcode.Options{})
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	path := filepath.Join(dir, "Phase5B2_Calibration_Plate.xcode")
	if err := os.WriteFile(path, out, 0o644); err != nil {
		t.Fatal(err)
	}

	var stdout, stderr bytes.Buffer
	code := run([]string{"upload", "plan", "--file", path, "--name", "Phase5B2_Calibration_Plate.xcode"}, &stdout, &stderr)
	if code != 2 || strings.Contains(stdout.String(), "fileUpload") || !strings.Contains(stderr.String(), "not ready to store") {
		t.Fatalf("normal plan exit %d\n%s\n%s", code, stdout.String(), stderr.String())
	}

	stdout.Reset()
	stderr.Reset()
	code = run([]string{"upload", "plan", "--file", path, "--name", "Phase5B2_Calibration_Plate.xcode", "--experimental-gcode"}, &stdout, &stderr)
	if code != 0 {
		t.Fatalf("experimental plan exit %d %s", code, stderr.String())
	}
	text := stdout.String()
	if !strings.Contains(text, "size: 200926") || !strings.Contains(text, "sha256: 90fc03a28ee07c72019e4affe663569bd26fe3139794fbc086a99b0680a463d1") || !strings.Contains(text, "init: fileUpload,-1,0") || !strings.Contains(text, "declare: fileUpload,-2,Phase5B2_Calibration_Plate.xcode,200926,1,1,") || !strings.Contains(text, "chunk 1: 200926") {
		t.Fatalf("experimental plan:\n%s", text)
	}
	if strings.Contains(text, "fileUpload,-1,1") {
		t.Fatalf("count 1 was planned:\n%s", text)
	}
}

func convertPrivateCLI(t *testing.T, name string) []byte {
	t.Helper()
	input := testutil.PrivateBytes(t, name)
	out, _, err := gcode.Convert(input, gcode.Options{})
	if err != nil {
		t.Fatal(err)
	}
	return out
}
