package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

func TestGcodeInspect(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "sample.gcode")
	body := ";Layer height: 0.2\r\nW0 X1\r\n;End of Gcode\r\n"
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	var stdout, stderr bytes.Buffer
	code := run([]string{"gcode", "inspect", "--file", path}, &stdout, &stderr)
	if code != 0 {
		t.Fatalf("exit %d %s", code, stderr.String())
	}
	text := stdout.String()
	if !strings.Contains(text, "size: "+strconv.Itoa(len(body))) || !strings.Contains(text, "crlf: 3") || !strings.Contains(text, "command W0: 1") || !strings.Contains(text, "endOfGcode: true") || !strings.Contains(text, "store: ") || !strings.Contains(text, "not ready to store") || !strings.Contains(text, "X-MAKER slicer line") || !strings.Contains(text, "The first line is ;Layer height: 0.2.") || !strings.Contains(text, "name: sample.gcode") || !strings.Contains(text, "The store name is not a .xcode file.") {
		t.Fatalf("output:\n%s", text)
	}
	xcodePath := filepath.Join(dir, "ready.xcode")
	if err := os.WriteFile(xcodePath, []byte(";Generated with X-MAKER Slicer.\n;End of header\nW0 X1\nK1 X1 E1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	stdout.Reset()
	stderr.Reset()
	if code = run([]string{"gcode", "inspect", "--file", xcodePath}, &stdout, &stderr); code != 0 || strings.Contains(stdout.String(), "not a .xcode file") || !strings.Contains(stdout.String(), "name: ready.xcode") {
		t.Fatalf("exit %d\n%s\n%s", code, stdout.String(), stderr.String())
	}
}

func TestGcodeInspectRequiresFile(t *testing.T) {
	var stdout, stderr bytes.Buffer
	if code := run([]string{"gcode", "inspect"}, &stdout, &stderr); code != 2 {
		t.Fatalf("exit %d", code)
	}
}

func TestGcodeConvertCube(t *testing.T) {
	dir := t.TempDir()
	out := filepath.Join(dir, "cube.xcode")
	var stdout, stderr bytes.Buffer
	code := run([]string{"gcode", "convert", "--file", filepath.Join("..", "..", "testdata", "public", "valid_bar.gcode"), "--output", out}, &stdout, &stderr)
	if code != 0 {
		t.Fatalf("exit %d %s", code, stderr.String())
	}
	text := stdout.String()
	if !strings.Contains(text, "experimental: true") || !strings.Contains(text, "not approved for upload") || !strings.Contains(text, "layers: 2") || !strings.Contains(text, "bed_temperature_commands_removed: 0") {
		t.Fatalf("output:\n%s", text)
	}
	if _, err := os.Stat(out); err != nil {
		t.Fatal(err)
	}
	stdout.Reset()
	stderr.Reset()
	if code = run([]string{"gcode", "convert", "--file", filepath.Join("..", "..", "testdata", "public", "valid_bar.gcode"), "--output", out}, &stdout, &stderr); code == 0 || !strings.Contains(stderr.String(), "destination exists") {
		t.Fatalf("overwrite exit %d %s", code, stderr.String())
	}
}

func TestGcodeConvertRejectsSamePathAndGeneric(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "cube.gcode")
	body, err := os.ReadFile(filepath.Join("..", "..", "testdata", "public", "valid_bar.gcode"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(src, body, 0o644); err != nil {
		t.Fatal(err)
	}
	var stdout, stderr bytes.Buffer
	if code := run([]string{"gcode", "convert", "--file", src, "--output", src}, &stdout, &stderr); code != 2 || !strings.Contains(stderr.String(), "same") {
		t.Fatalf("same path exit %d %s", code, stderr.String())
	}
	stdout.Reset()
	stderr.Reset()
	if code := run([]string{"gcode", "convert", "--file", filepath.Join("..", "..", "testdata", "public", "incompatible_generic.gcode"), "--output", filepath.Join(dir, "bad.xcode")}, &stdout, &stderr); code == 0 {
		t.Fatal("generic profile converted")
	}
	if _, err := os.Stat(filepath.Join(dir, "bad.xcode")); !os.IsNotExist(err) {
		t.Fatal("failed conversion wrote output")
	}
}
