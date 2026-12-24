package app

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"openxmaker/internal/gcode"
)

func TestClassifyPrintContentNativeTranslatedAndAmbiguous(t *testing.T) {
	native, err := os.ReadFile(filepath.Join("..", "..", "testdata", "public", "synthetic_native.xcode"))
	if err != nil {
		t.Fatal(err)
	}
	class, err := ClassifyPrintContent(native)
	if err != nil || class != PrintClassNative {
		t.Fatalf("native class %s %v", class, err)
	}

	synthetic := convertSyntheticBar(t)
	if err := gcode.ValidateExperimentalFile(synthetic); err == nil {
		t.Fatal("synthetic output must remain outside the fingerprint allowlist")
	}
	class, err = ClassifyPrintContent(synthetic)
	if err != nil || class != PrintClassTranslated {
		t.Fatalf("synthetic class %s %v", class, err)
	}

	marked := append(append([]byte(nil), synthetic...), []byte("W0 X1 Y1\r\nK1 F2100 E-1\r\n")...)
	class, err = ClassifyPrintContent(marked)
	if class != PrintClassAmbiguous && class != PrintClassUnknown {
		t.Fatalf("native-looking translated class %s %v", class, err)
	}
	if err := ProductionStartAllowed(class); err == nil {
		t.Fatal("native-looking translated content was authorized")
	}

	rewritten := bytes.Replace(synthetic, []byte("; Experimental OpenXMaker conversion from OrcaSlicer 2.5.4 - not approved for upload"), []byte("; advisory provenance comment"), 1)
	class, err = ClassifyPrintContent(rewritten)
	if err != nil || class != PrintClassTranslated {
		t.Fatalf("rewritten provenance class %s %v", class, err)
	}

	unknown := []byte(";Generated with X-MAKER Slicer.\r\n;End of header\r\nG0 X1\r\n")
	class, err = ClassifyPrintContent(unknown)
	if class != PrintClassUnknown {
		t.Fatalf("unknown class %s %v", class, err)
	}
	if err := ProductionStartAllowed(class); err == nil {
		t.Fatal("unknown content was authorized")
	}

	w0Only := []byte("W0 X1 Y1\r\nK1 F2100 E-1\r\n")
	class, err = ClassifyPrintContent(w0Only)
	if class == PrintClassNative {
		t.Fatal("W0/K1 alone classified as native")
	}

	stripped := bytes.ReplaceAll(synthetic, []byte(";LAYER_CHANGE\r\n"), nil)
	stripped = bytes.ReplaceAll(stripped, []byte("; Experimental OpenXMaker conversion from OrcaSlicer 2.5.4 - not approved for upload\r\n"), nil)
	class, err = ClassifyPrintContent(stripped)
	if class == PrintClassNative {
		t.Fatal("translated file with removed container markers classified as native")
	}

	mixed := bytes.Replace(native, []byte("W0 F6000 X54.372 Y54.372 Z0.3"), []byte("W0 F6000 X54.372 Y54.372 Z0.3\nG1 X10 Y10 E1"), 1)
	class, err = ClassifyPrintContent(mixed)
	if class == PrintClassNative {
		t.Fatal("native file with injected G1 motion classified as native")
	}
	if err := ProductionStartAllowed(PrintClassTranslated); err == nil {
		t.Fatal("translated production start was allowed")
	}
	if err := ProductionStartAllowed(PrintClassNative); err != nil {
		t.Fatal(err)
	}
	if err := ProductionStartAllowed(PrintClassExperimental); err != nil {
		t.Fatal(err)
	}
}
