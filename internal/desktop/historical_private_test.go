//go:build private

package desktop

import (
	"os"
	"path/filepath"
	"testing"

	"openxmaker/internal/testutil"
)

func TestPrivateCubePrepareAndValidate(t *testing.T) {
	ctrl := prepareController(t)
	path := writePrivateFixture(t, "XMaker_Cube_Test_01.gcode")
	if _, err := ctrl.SelectModel(path); err != nil {
		t.Fatal(err)
	}
	view, err := ctrl.ConvertAndValidate()
	if err != nil {
		t.Fatal(err)
	}
	if view.ModelState != ModelPassed || view.ModelConversion != "Conversion succeeded" || view.ModelValidation != "Validation passed" {
		t.Fatalf("%+v", view)
	}
	if view.ModelLayers != "63" {
		t.Fatalf("cube layers %q", view.ModelLayers)
	}
}

func TestPrivateCableClipUploadPreparation(t *testing.T) {
	ctrl := prepareController(t)
	path := writePrivateFixture(t, "OpenXMaker_Cable_Clip_6mm_0.2mm_PLA_Generic Klipper Printer_6m48s.gcode")
	if _, err := ctrl.SelectModel(path); err != nil {
		t.Fatal(err)
	}
	view, err := ctrl.ConvertAndValidate()
	if err != nil {
		t.Fatal(err)
	}
	if view.ModelState != ModelPassed {
		t.Fatalf("%+v", view)
	}
}

func writePrivateFixture(t *testing.T, name string) string {
	t.Helper()
	body := testutil.PrivateBytes(t, name)
	path := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(path, body, 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}
