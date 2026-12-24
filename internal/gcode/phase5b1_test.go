//go:build private

package gcode

import (
	"bytes"
	"math"
	"strings"
	"testing"
)

func TestPhase5B1CubeAndSyntheticStillConvert(t *testing.T) {
	input := privateSampleBytes(t, "XMaker_Cube_Test_01.gcode")
	out, _, err := Convert(input, Options{})
	if err != nil {
		t.Fatal(err)
	}
	if err := ValidateExperimentalFile(out); err != nil {
		t.Fatal(err)
	}
	if _, _, err := Convert(syntheticBarGcode(t), Options{}); err != nil {
		t.Fatal(err)
	}
}

func TestPhase5B1ShutdownExceptionRequiresTerminalSequence(t *testing.T) {
	cube := readCubeSample(t)
	synthetic := syntheticBarGcode(t)
	cases := []struct {
		name string
		src  []byte
		mut  func([]byte) []byte
		want string
	}{
		{"midprint-fan-excessive", cube, func(in []byte) []byte {
			return bytes.Replace(in, []byte("G1 E-4.5 F2100\nG92 E0\n"), []byte("G1 E-4.5 F2100\nG92 E0\nM106 S0\nG1 F2100 E-2\n"), 1)
		}, "outstanding retraction"},
		{"legal-fan-off-retract", cube, func(in []byte) []byte {
			return bytes.Replace(in, []byte("G1 X65.63 Y65.63 F9000\n"), []byte("M106 S0\nG1 X65.63 Y65.63 F9000\n"), 1)
		}, ""},
		{"g92-cumulative", cube, func(in []byte) []byte {
			return bytes.Replace(in, []byte("G1 E-4.5 F2100\nG92 E0\n"), []byte("G1 E-4.5 F2100\nG92 E0\nG1 E-4.5 F2100\n"), 1)
		}, "outstanding retraction"},
		{"altered-shutdown-retract", cube, func(in []byte) []byte {
			return bytes.Replace(in, []byte("G1 F2100 E-2\n"), []byte("G1 F2100 E-3\n"), 1)
		}, "retraction"},
		{"duplicated-shutdown-retract", cube, func(in []byte) []byte {
			return bytes.Replace(in, []byte("G1 F2100 E-2\nG92 E0\nG90\n"), []byte("G1 F2100 E-2\nG92 E0\nG1 F2100 E-2\nG92 E0\nG90\n"), 1)
		}, "retraction"},
		{"incomplete-shutdown", cube, func(in []byte) []byte {
			return bytes.Replace(in, []byte("M84 XYZE\nM82\n"), []byte("M84 XYZE\n"), 1)
		}, "retraction"},
		{"nonterminal-shutdown", cube, func(in []byte) []byte {
			return bytes.Replace(in, []byte("M82\n;End of Gcode\n"), []byte("M82\nG0 X1 Y1 F6000\n;End of Gcode\n"), 1)
		}, "retraction"},
		{"motion-after-shutdown", cube, func(in []byte) []byte {
			return bytes.Replace(in, []byte("M104 S0\nM84 XYZE\n"), []byte("M104 S0\nG0 X1 Y1 F6000\nM84 XYZE\n"), 1)
		}, "retraction"},
		{"synthetic-accepted", synthetic, func(in []byte) []byte { return in }, ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			mut := tc.mut(tc.src)
			if tc.want == "" {
				if _, _, err := Convert(mut, Options{}); err != nil {
					t.Fatal(err)
				}
				return
			}
			_, _, err := Convert(mut, Options{})
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("got %v want %q", err, tc.want)
			}
			if !strings.Contains(err.Error(), "line ") {
				t.Fatalf("missing line diagnostic: %v", err)
			}
		})
	}
}

func TestPhase5B1CoordinatedRetractSpeed(t *testing.T) {
	base := syntheticBarGcode(t)
	cases := []struct {
		name   string
		insert string
		want   string
	}{
		{"10mm-1mm-f6000", "G1 X50 Y50 E3.5 F6000\nG1 E4.5 F2100\nG1 X40 Y50 F6000\n", ""},
		{"1mm-1mm-f6000", "G1 X41 Y50 E3.5 F6000\n", "retraction speed"},
		{"1mm-1mm-f2100", "G1 X41 Y50 E3.5 F2100\nG1 E4.5 F2100\nG1 X40 Y50 F6000\n", ""},
		{"1mm-1mm-f2101", "G1 X41 Y50 E3.5 F2101\n", "retraction speed"},
		{"e-only-f2100", "G1 E3.5 F2100\nG1 E4.5 F2100\n", ""},
		{"e-only-f2101", "G1 E3.5 F2101\n", "retraction speed"},
		{"diagonal", "G1 X43 Y54 E3.5 F6000\nG1 E4.5 F2100\nG1 X40 Y50 F6000\n", ""},
		{"inherited-feed", "G1 F6000\nG1 X50 Y50 E3.5\nG1 E4.5 F2100\nG1 X40 Y50 F6000\n", ""},
		{"unchanged-xyz", "G1 X40 Y50 E3.5 F2100\nG1 E4.5 F2100\n", ""},
		{"unchanged-xyz-fast", "G1 X40 Y50 E3.5 F2101\n", "retraction speed"},
		{"tiny-xyz", "G1 X40.000001 Y50 E3.5 F6000\n", "retraction speed"},
		{"z-clamp-restore", "G1 X50 Y50 Z0.3 E3.5 F9000\nG1 E4.5 F2100\nG1 X40 Y50 F6000\n", ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			mut := insertAfterFirstUnretract(t, base, tc.insert)
			out, report, err := Convert(mut, Options{})
			if tc.want == "" {
				if err != nil {
					t.Fatal(err)
				}
				if tc.name == "z-clamp-restore" {
					if !bytes.Contains(out, []byte("F600")) || len(report.FeedChanges) == 0 {
						t.Fatal("expected Z clamp and feed restoration")
					}
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("got %v want %q", err, tc.want)
			}
			if !strings.Contains(err.Error(), "line ") {
				t.Fatalf("missing line diagnostic: %v", err)
			}
		})
	}
}

func TestPhase5B1RetractSpeedAfterG92AndCumulative(t *testing.T) {
	base := syntheticBarGcode(t)
	mut := insertAfterFirstUnretract(t, base, "G1 E0 F2100\nG92 E0\nG1 E-1 F2100\n")
	_, _, err := Convert(mut, Options{})
	if err == nil || !strings.Contains(err.Error(), "outstanding retraction") {
		t.Fatalf("g92 cumulative: %v", err)
	}
}

func TestNominalRetractSpeedTable(t *testing.T) {
	cases := []struct {
		dx, retract, feed, want float64
		accept                  bool
	}{
		{10, 1, 6000, 10, true},
		{1, 1, 6000, 100, false},
		{1, 1, 2100, 35, true},
		{1, 1, 2101, 35.0166666667, false},
		{0, 1, 2100, 35, true},
		{0, 1, 2101, 35.0166666667, false},
		{3, 1, 6000, 20, true},
	}
	limit := DefaultMachineLimits().MaxEOnlyFeed / 60
	for _, tc := range cases {
		dy := 0.0
		if tc.dx == 3 {
			dy = 4
		}
		speed, err := nominalRetractSpeed(tc.dx, dy, 0, -tc.retract, tc.feed)
		if err != nil {
			t.Fatal(err)
		}
		if math.Abs(speed-tc.want) > 1e-6 {
			t.Fatalf("speed %g want %g", speed, tc.want)
		}
		ok := speed <= limit+retractSpeedTolerance
		if ok != tc.accept {
			t.Fatalf("accept=%v speed=%g", tc.accept, speed)
		}
	}
	if _, err := nominalRetractSpeed(1, 0, 0, -1, 0); err == nil {
		t.Fatal("expected invalid feed rejection")
	}
	if _, err := nominalRetractSpeed(math.NaN(), 0, 0, -1, 2100); err == nil {
		t.Fatal("expected nonfinite rejection")
	}
}

func TestIdentifyCubeTerminalShutdown(t *testing.T) {
	input := readCubeSample(t)
	parsed, err := parseInput(input)
	if err != nil {
		t.Fatal(err)
	}
	exec, err := executableLines(parsed.Lines)
	if err != nil {
		t.Fatal(err)
	}
	line := identifyTerminalShutdownRetract(exec)
	if line == 0 {
		t.Fatal("cube terminal shutdown was not identified")
	}
	found := false
	for _, item := range commandTexts(exec) {
		if item.line == line {
			if !commandEqual(item.text, "G1 F2100 E-2") {
				t.Fatalf("identified %s", item.text)
			}
			found = true
		}
	}
	if !found {
		t.Fatal("identified line missing")
	}
}

func readCubeSample(t *testing.T) []byte {
	t.Helper()
	input := privateSampleBytes(t, "XMaker_Cube_Test_01.gcode")
	return input
}

func insertAfterFirstUnretract(t *testing.T, src []byte, insert string) []byte {
	t.Helper()
	needle := []byte("G1 E4.5 F2100\n")
	idx := bytes.Index(src, needle)
	if idx < 0 {
		t.Fatal("unretract marker missing")
	}
	at := idx + len(needle)
	out := append([]byte{}, src[:at]...)
	out = append(out, insert...)
	out = append(out, src[at:]...)
	return out
}
