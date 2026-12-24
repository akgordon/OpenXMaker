package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestGcodeValidateXcodeCube(t *testing.T) {
	dir := t.TempDir()
	out := filepath.Join(dir, "cube.xcode")
	var stdout, stderr bytes.Buffer
	if code := run([]string{"gcode", "convert", "--file", filepath.Join("..", "..", "testdata", "public", "valid_bar.gcode"), "--output", out}, &stdout, &stderr); code != 0 {
		t.Fatalf("convert exit %d %s", code, stderr.String())
	}
	stdout.Reset()
	stderr.Reset()
	code := run([]string{"gcode", "validate-xcode", "--file", out}, &stdout, &stderr)
	if code != 0 {
		t.Fatalf("validate exit %d %s", code, stderr.String())
	}
	text := stdout.String()
	if !strings.Contains(text, "result: valid") || !strings.Contains(text, "layers: 2") || !strings.Contains(text, "sha256: ") || !strings.Contains(text, "max_cross_section: ") || !strings.Contains(text, "does not authorize upload") {
		t.Fatalf("output:\n%s", text)
	}
}

func TestGcodeValidateXcodeRejectsInvalid(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "bad.xcode")
	if err := os.WriteFile(path, []byte(";Generated with X-MAKER Slicer.\r\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	var stdout, stderr bytes.Buffer
	if code := run([]string{"gcode", "validate-xcode", "--file", path}, &stdout, &stderr); code == 0 {
		t.Fatal("invalid file accepted")
	}
	if !strings.Contains(stdout.String(), "result: invalid") || !strings.Contains(stdout.String(), "does not authorize upload") {
		t.Fatalf("stdout:\n%s\nstderr:\n%s", stdout.String(), stderr.String())
	}
}

func TestGcodeValidateXcodeRequiresFile(t *testing.T) {
	var stdout, stderr bytes.Buffer
	if code := run([]string{"gcode", "validate-xcode"}, &stdout, &stderr); code != 2 {
		t.Fatalf("exit %d", code)
	}
}

func TestGcodeValidateXcodeRejectsOversizedFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "huge.xcode")
	if err := os.WriteFile(path, bytes.Repeat([]byte("A"), 8<<20+1), 0o644); err != nil {
		t.Fatal(err)
	}
	var stdout, stderr bytes.Buffer
	if code := run([]string{"gcode", "validate-xcode", "--file", path}, &stdout, &stderr); code == 0 {
		t.Fatal("oversized file accepted")
	}
	if !strings.Contains(stderr.String(), "exceeds") {
		t.Fatalf("stderr %s", stderr.String())
	}
}
