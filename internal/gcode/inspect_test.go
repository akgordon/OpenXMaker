package gcode

import (
	"os"
	"strings"
	"testing"
)

func TestInspectCRLFHeaderAndCounts(t *testing.T) {
	body := strings.Join([]string{
		";Generated with X-MAKER Slicer.",
		";Layer height: 0.2",
		";Start Of Image",
		"AAAA",
		"W0 F18000 X1 Y2",
		"K1 F4500 X2 Y3 E1",
		";TIME_ELAPSED:4107.492058",
		"G92 E0",
		"SET_PRINT_STATS_INFO TOTAL_LAYER=2",
		"SET_PRINT_STATS_INFO CURRENT_LAYER=1",
		"SET_PRINT_STATS_INFO CURRENT_LAYER=2",
		";End of Gcode",
		"",
	}, "\r\n")
	report, err := Inspect(strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	if report.CRLF != 12 || report.LFOnly != 0 {
		t.Fatalf("endings crlf=%d lf=%d", report.CRLF, report.LFOnly)
	}
	if len(report.Header) != 2 || report.Header[0] != ";Generated with X-MAKER Slicer." {
		t.Fatalf("header = %#v", report.Header)
	}
	if report.ImageLines != 1 || !report.EndOfGcode {
		t.Fatalf("markers image=%d end=%v", report.ImageLines, report.EndOfGcode)
	}
	if report.TimeElapsedFirst != "4107.492058" || report.TimeElapsedLast != "4107.492058" || report.TimeElapsedCount != 1 {
		t.Fatalf("time = %q %q %d", report.TimeElapsedFirst, report.TimeElapsedLast, report.TimeElapsedCount)
	}
	if report.Commands["W0"] != 1 || report.Commands["K1"] != 1 || report.Commands["G92"] != 1 {
		t.Fatalf("commands = %#v", report.Commands)
	}
	if !report.TotalLayerSeen || report.TotalLayer != 2 || report.CurrentLayers != 2 || report.CurrentLayerMin != 1 || report.CurrentLayerMax != 2 {
		t.Fatalf("layers total=%v %d current=%d %d-%d", report.TotalLayerSeen, report.TotalLayer, report.CurrentLayers, report.CurrentLayerMin, report.CurrentLayerMax)
	}
}

func TestInspectLayerCommentGap(t *testing.T) {
	body := "M104 S225\nW0 X1 F6000\nK1 X1 E1\n;LAYER:-2\n;TYPE:SUPPORT\n;LAYER:0\nG1 X1\n;TYPE:WALL-OUTER\n"
	report, err := Inspect(strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	if report.LayerComments != 2 || report.LayerMin != -2 || report.LayerMax != 0 || report.LayerGaps != 1 || report.LayerFirstGap != -1 || report.Types["SUPPORT"] != 1 || report.Types["WALL-OUTER"] != 1 || report.Preamble["M104"] != 1 || report.Preamble["G1"] != 0 || report.HeatFan["M104 S225"] != 1 || report.MoveE["W0 noE"] != 1 || report.MoveE["K1 E"] != 1 || report.W0Feed["F6000"] != 1 {
		t.Fatalf("layers=%d min=%d max=%d gaps=%d first=%d", report.LayerComments, report.LayerMin, report.LayerMax, report.LayerGaps, report.LayerFirstGap)
	}
}

func TestInspectHeaderFields(t *testing.T) {
	body := ";TIME:4107\r\n;Layer height: 0.2\r\n;PRINTER:X-MAKER JOY AI+\r\n;ESMode:false\r\n;VIDEO_MODE:1\r\n;SEED:00000041\r\n;WEIGHT:22\r\n;Filament used:7355\r\n;LAYER_COUNT:94\r\n;End of header\n"
	report, err := Inspect(strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	if !report.EndOfHeader || report.Fields["TIME"] != "4107" || report.Fields["WEIGHT"] != "22" || report.Fields["Filament used"] != "7355" || report.Fields["LAYER_COUNT"] != "94" || report.Fields["Layer height"] != " 0.2" || report.Fields["PRINTER"] != "X-MAKER JOY AI+" || report.Fields["ESMode"] != "false" || report.Fields["VIDEO_MODE"] != "1" || report.Fields["SEED"] != "00000041" {
		t.Fatalf("%#v", report.Fields)
	}
	if report.LFOnly != 1 {
		t.Fatalf("lf=%d", report.LFOnly)
	}
}

func TestInspectLongImageLine(t *testing.T) {
	var b strings.Builder
	b.WriteString(";Start Of Image\r\n")
	b.WriteString(strings.Repeat("A", 400))
	b.WriteString("\nG0 X0\n")
	report, err := Inspect(strings.NewReader(b.String()))
	if err != nil {
		t.Fatal(err)
	}
	if report.ImageLines != 1 || report.LongLines != 1 || report.LFOnly != 2 || report.CRLF != 1 {
		t.Fatalf("%#v", report)
	}
	if report.Commands["G0"] != 1 {
		t.Fatalf("commands = %#v", report.Commands)
	}
}

func TestStoreNoteNamesTheMissingPart(t *testing.T) {
	cases := []struct {
		body string
		part string
		ok   bool
	}{
		{"G1 X1\n", "X-MAKER slicer line", false},
		{";Layer height: 0.2\nW0 X1\n", "The first line is ;Layer height: 0.2.", false},
		{";Generated with X-MAKER Slicer.\nW0 X1\nK1 X1 E1\n", "end-of-header", false},
		{";Generated with X-MAKER Slicer.\n;End of header\nK1 X1 E1\n", "no W0 line", false},
		{";Generated with X-MAKER Slicer.\n;End of header\nW0 X1\n", "no K1 line", false},
		{";Generated with X-MAKER Slicer.\n;End of header\nW0 X1\nK1 X1 E1\n", "X-MAKER header and W0 and K1", true},
	}
	for _, tc := range cases {
		report, err := Inspect(strings.NewReader(tc.body))
		if err != nil {
			t.Fatal(err)
		}
		note, ok := StoreNote(report)
		if ok != tc.ok || !strings.Contains(note, tc.part) || (!tc.ok && !strings.Contains(note, "not ready to store")) {
			t.Fatalf("%q ok=%v note=%s", tc.body, ok, note)
		}
	}
}

func TestOrcaCubeIsNotReady(t *testing.T) {
	f, err := os.Open("../../testdata/public/incompatible_generic.gcode")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	report, err := Inspect(f)
	if err != nil {
		t.Fatal(err)
	}
	note, ready := StoreNote(report)
	if ready || report.Commands["W0"] != 0 || report.Commands["K1"] != 0 || report.EndOfHeader || len(report.Header) == 0 || report.Header[0] != "; HEADER_BLOCK_START" || !strings.Contains(note, "not ready to store") {
		t.Fatalf("ready %v note %s", ready, note)
	}
}

func TestInspectPaddedEndOfHeader(t *testing.T) {
	body := ";Generated with X-MAKER Slicer.\r\n" +
		";End of header       \r\n" +
		"W0 X1\r\n" +
		"K1 X1 E1\r\n"

	report, err := Inspect(strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}

	if !report.EndOfHeader {
		t.Fatal("padded end-of-header not recognized")
	}

	note, ready := StoreNote(report)
	if !ready {
		t.Fatalf("expected ready to store: %s", note)
	}
}
