//go:build private

package app

import (
	"testing"

	"openxmaker/internal/gcode"
	"openxmaker/internal/testutil"
)

func TestClassifyHistoricalNativeAndCube(t *testing.T) {
	native := testutil.PrivateBytes(t, "cube_0_01_125709.xcode")
	class, err := ClassifyPrintContent(native)
	if err != nil || class != PrintClassNative {
		t.Fatalf("native class %s %v", class, err)
	}

	input := testutil.PrivateBytes(t, "XMaker_Cube_Test_01.gcode")
	cube, _, err := gcode.Convert(input, gcode.Options{})
	if err != nil {
		t.Fatal(err)
	}
	class, err = ClassifyPrintContent(cube)
	if err != nil || class != PrintClassExperimental {
		t.Fatalf("fingerprint cube class %s %v", class, err)
	}

	mixed := append([]byte(nil), native...)
	old := []byte("W0 F6000 X54.372 Y54.372 Z0.3")
	if !containsBytes(native, old) {
		t.Fatal("historical native sample missing expected W0 command")
	}
	mixed = replaceOnce(mixed, old, []byte("W0 F6000 X54.372 Y54.372 Z0.3\r\nG1 X10 Y10 E1"))
	class, err = ClassifyPrintContent(mixed)
	if class == PrintClassNative {
		t.Fatal("native file with injected G1 motion classified as native")
	}
}

func containsBytes(body, needle []byte) bool {
	return len(body) >= len(needle) && stringIndex(body, needle) >= 0
}

func stringIndex(body, needle []byte) int {
	for i := 0; i+len(needle) <= len(body); i++ {
		if string(body[i:i+len(needle)]) == string(needle) {
			return i
		}
	}
	return -1
}

func replaceOnce(body, old, new []byte) []byte {
	i := stringIndex(body, old)
	if i < 0 {
		return body
	}
	out := append([]byte(nil), body[:i]...)
	out = append(out, new...)
	out = append(out, body[i+len(old):]...)
	return out
}
