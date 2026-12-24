//go:build private

package gcode

import (
	"strings"
	"testing"
)

func TestExperimentalRejectsWrongSize(t *testing.T) {
	err := ValidateExperimentalFile([]byte("G1 X1"))

	if err == nil || !strings.Contains(err.Error(), "unexpected size") {
		t.Fatalf("expected size rejection, got %v", err)
	}
}

func TestExperimentalRejectsWrongHash(t *testing.T) {
	body := make([]byte, experimentalCubeSize)

	err := ValidateExperimentalFile(body)

	if err == nil || !strings.Contains(err.Error(), "SHA256 mismatch") {
		t.Fatalf("expected hash rejection, got %v", err)
	}
}

func TestExperimentalRejectsWrongTranslatorHash(t *testing.T) {
	body := make([]byte, experimentalTranslatorCubeSize)

	err := ValidateExperimentalFile(body)

	if err == nil || !strings.Contains(err.Error(), "SHA256 mismatch") {
		t.Fatalf("expected translator-size hash rejection, got %v", err)
	}
}

func TestExperimentalAcceptsAuthorizedTranslatorCube(t *testing.T) {
	input := privateSampleBytes(t, "XMaker_Cube_Test_01.gcode")
	out, _, err := Convert(input, Options{})
	if err != nil {
		t.Fatal(err)
	}
	if len(out) != experimentalTranslatorCubeSize {
		t.Fatalf("translator cube size %d", len(out))
	}
	if err := ValidateExperimentalFile(out); err != nil {
		t.Fatal(err)
	}
}

func TestExperimentalAcceptsOriginalApprovedCube(t *testing.T) {
	_, body, err := readGoldenXcode()
	if err != nil {
		t.Fatalf("required private fixture missing: %v", err)
	}
	if len(body) != experimentalCubeSize {
		t.Fatalf("original cube size %d", len(body))
	}
	if err := ValidateExperimentalFile(body); err != nil {
		t.Fatal(err)
	}
}
