package gcode

import (
	"testing"

	"openxmaker/internal/testutil"
)

func TestPublicValidBarConverts(t *testing.T) {
	input := testutil.PublicBytes(t, "valid_bar.gcode")
	out, report, err := Convert(input, Options{})
	if err != nil {
		t.Fatal(err)
	}
	if report.Layers != 2 || len(out) == 0 {
		t.Fatalf("report %+v", report)
	}
}

func TestPublicIncompatibleGcodeRejected(t *testing.T) {
	input := testutil.PublicBytes(t, "incompatible_generic.gcode")
	if _, _, err := Convert(input, Options{}); err == nil {
		t.Fatal("generic incompatible G-code converted")
	}
}
