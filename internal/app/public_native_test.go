package app

import (
	"testing"

	"openxmaker/internal/testutil"
)

func TestPublicSyntheticNativeClassifies(t *testing.T) {
	native := testutil.PublicBytes(t, "synthetic_native.xcode")
	if err := ClassifyNativeStructure(native); err != nil {
		t.Fatal(err)
	}
	class, err := ClassifyPrintContent(native)
	if err != nil || class != PrintClassNative {
		t.Fatalf("class %s %v", class, err)
	}
}
