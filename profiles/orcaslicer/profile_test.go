package orcaslicer

import (
	"os"
	"strings"
	"testing"
)

func TestMachineStartGcodeHasHeaderOnly(t *testing.T) {
	body, err := os.ReadFile("machine_start_gcode.txt")
	if err != nil {
		t.Fatal(err)
	}
	text := string(body)
	if !strings.HasPrefix(text, ";Generated with X-MAKER Slicer.\n") || !strings.Contains(text, ";End of header\n") {
		t.Fatalf("header missing:\n%s", text)
	}
	for _, line := range strings.Split(text, "\n") {
		fields := strings.Fields(line)
		if len(fields) > 0 && (fields[0] == "W0" || fields[0] == "K1" || fields[0] == "G0" || fields[0] == "G1") {
			t.Fatalf("motion line %q", line)
		}
	}
}
