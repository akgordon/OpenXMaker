package app

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
)

func TestNativeStructureAcceptsGenuineSample(t *testing.T) {
	native, err := os.ReadFile(filepath.Join("..", "..", "testdata", "public", "synthetic_native.xcode"))
	if err != nil {
		t.Fatal(err)
	}
	if err := ClassifyNativeStructure(native); err != nil {
		t.Fatal(err)
	}
	class, err := ClassifyPrintContent(native)
	if err != nil || class != PrintClassNative {
		t.Fatalf("class %s %v", class, err)
	}
}

func TestNativeStructureRejectsMalformedSyntax(t *testing.T) {
	native, err := os.ReadFile(filepath.Join("..", "..", "testdata", "public", "synthetic_native.xcode"))
	if err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		name string
		body []byte
	}{
		{"missing-arg", bytes.Replace(native, []byte("M104 S225"), []byte("M104"), 1)},
		{"malformed-number", bytes.Replace(native, []byte("W0 F6000 X54.372 Y54.372 Z0.3"), []byte("W0 F6000 X54.372 Y54.372 Zabc"), 1)},
		{"header-exec", append([]byte("M104 S225\r\n"), native...)},
		{"duplicate-header", bytes.Replace(native, []byte(";End of header"), []byte(";End of header\r\n;End of header"), 1)},
		{"control", append(append([]byte(nil), native...), 0x01)},
		{"multi-command", bytes.Replace(native, []byte("W0 F6000 X54.372 Y54.372 Z0.3"), []byte("W0 F6000 X54.372 Y54.372 Z0.3 K1 X1 Y1 E1"), 1)},
		{"missing-w0-xy", bytes.Replace(native, []byte("W0 F6000 X54.372 Y54.372 Z0.3"), []byte("W0 F6000"), 1)},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if err := ClassifyNativeStructure(tc.body); err == nil {
				t.Fatal("malformed native content accepted")
			}
			class, err := ClassifyPrintContent(tc.body)
			if class == PrintClassNative || (err == nil && ProductionStartAllowed(class) == nil) {
				t.Fatalf("class %s %v", class, err)
			}
		})
	}
}
