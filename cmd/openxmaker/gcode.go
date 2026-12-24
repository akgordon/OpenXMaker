package main

import (
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"openxmaker/internal/gcode"
)

func runGcode(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 || args[0] == "-h" || args[0] == "--help" {
		fmt.Fprint(stderr, gcodeUsage)
		if len(args) == 0 {
			return 2
		}
		return 0
	}
	if args[0] == "convert" {
		return runGcodeConvert(args[1:], stdout, stderr)
	}
	if args[0] == "validate-xcode" {
		return runGcodeValidateXcode(args[1:], stdout, stderr)
	}
	if args[0] != "inspect" {
		fmt.Fprintf(stderr, "unknown gcode command %q\n%s", args[0], gcodeUsage)
		return 2
	}
	fs := flag.NewFlagSet("gcode inspect", flag.ContinueOnError)
	fs.SetOutput(stderr)
	path := fs.String("file", "", "local .xcode or G-code file")
	if err := fs.Parse(args[1:]); err != nil {
		return 2
	}
	if fs.NArg() != 0 || *path == "" {
		fmt.Fprint(stderr, gcodeUsage)
		return 2
	}
	report, err := gcode.InspectFile(*path)
	if err != nil {
		fmt.Fprintf(stderr, "%s\n", err.Error())
		return 1
	}
	fmt.Fprintf(stdout, "size: %d\n", report.Size)
	note, _ := gcode.StoreNote(report)
	fmt.Fprintf(stdout, "store: %s\n", note)
	base := filepath.Base(*path)
	fmt.Fprintf(stdout, "name: %s\n", base)
	if !strings.HasSuffix(strings.ToLower(base), ".xcode") {
		fmt.Fprintln(stdout, "The store name is not a .xcode file. Change it before storing.")
	}
	fmt.Fprintf(stdout, "crlf: %d\n", report.CRLF)
	fmt.Fprintf(stdout, "lf: %d\n", report.LFOnly)
	fmt.Fprintf(stdout, "endOfGcode: %t\n", report.EndOfGcode)
	fmt.Fprintf(stdout, "endOfHeader: %t\n", report.EndOfHeader)
	fieldKeys := make([]string, 0, len(report.Fields))
	for key := range report.Fields {
		fieldKeys = append(fieldKeys, key)
	}
	sort.Strings(fieldKeys)
	for _, key := range fieldKeys {
		fmt.Fprintf(stdout, "field %s: %s\n", key, report.Fields[key])
	}
	fmt.Fprintf(stdout, "timeElapsedCount: %d\n", report.TimeElapsedCount)
	if report.TimeElapsedCount > 0 {
		fmt.Fprintf(stdout, "timeElapsedFirst: %s\n", report.TimeElapsedFirst)
		fmt.Fprintf(stdout, "timeElapsedLast: %s\n", report.TimeElapsedLast)
	}
	if report.TotalLayerSeen {
		fmt.Fprintf(stdout, "totalLayer: %d\n", report.TotalLayer)
	}
	fmt.Fprintf(stdout, "currentLayers: %d\n", report.CurrentLayers)
	if report.CurrentLayers > 0 {
		fmt.Fprintf(stdout, "currentLayerMin: %d\n", report.CurrentLayerMin)
		fmt.Fprintf(stdout, "currentLayerMax: %d\n", report.CurrentLayerMax)
	}
	fmt.Fprintf(stdout, "layerComments: %d\n", report.LayerComments)
	if report.LayerComments > 0 {
		fmt.Fprintf(stdout, "layerMin: %d\n", report.LayerMin)
		fmt.Fprintf(stdout, "layerMax: %d\n", report.LayerMax)
		fmt.Fprintf(stdout, "layerGaps: %d\n", report.LayerGaps)
		if report.LayerGaps > 0 {
			fmt.Fprintf(stdout, "layerFirstGap: %d\n", report.LayerFirstGap)
		}
	}
	preamble := make([]string, 0, len(report.Preamble))
	for key := range report.Preamble {
		preamble = append(preamble, key)
	}
	sort.Strings(preamble)
	for _, key := range preamble {
		fmt.Fprintf(stdout, "preamble %s: %d\n", key, report.Preamble[key])
	}
	heat := make([]string, 0, len(report.HeatFan))
	for key := range report.HeatFan {
		heat = append(heat, key)
	}
	sort.Strings(heat)
	for _, key := range heat {
		fmt.Fprintf(stdout, "heat %s: %d\n", key, report.HeatFan[key])
	}
	moves := make([]string, 0, len(report.MoveE))
	for key := range report.MoveE {
		moves = append(moves, key)
	}
	sort.Strings(moves)
	for _, key := range moves {
		fmt.Fprintf(stdout, "move %s: %d\n", key, report.MoveE[key])
	}
	feeds := make([]string, 0, len(report.W0Feed))
	for key := range report.W0Feed {
		feeds = append(feeds, key)
	}
	sort.Strings(feeds)
	for _, key := range feeds {
		fmt.Fprintf(stdout, "w0feed %s: %d\n", key, report.W0Feed[key])
	}
	typeKeys := make([]string, 0, len(report.Types))
	for key := range report.Types {
		typeKeys = append(typeKeys, key)
	}
	sort.Strings(typeKeys)
	for _, key := range typeKeys {
		fmt.Fprintf(stdout, "type %s: %d\n", key, report.Types[key])
	}
	fmt.Fprintf(stdout, "imageLines: %d\n", report.ImageLines)
	fmt.Fprintf(stdout, "longLines: %d\n", report.LongLines)
	for _, line := range report.Header {
		fmt.Fprintf(stdout, "header: %s\n", line)
	}
	keys := make([]string, 0, len(report.Commands))
	for key := range report.Commands {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	for _, key := range keys {
		fmt.Fprintf(stdout, "command %s: %d\n", key, report.Commands[key])
	}
	return 0
}

func runGcodeConvert(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("gcode convert", flag.ContinueOnError)
	fs.SetOutput(stderr)
	path := fs.String("file", "", "local OrcaSlicer G-code file")
	output := fs.String("output", "", "destination .xcode path")
	overwrite := fs.Bool("overwrite", false, "replace an existing destination file")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if fs.NArg() != 0 || *path == "" || *output == "" {
		fmt.Fprint(stderr, gcodeUsage)
		return 2
	}
	inAbs, err := filepath.Abs(*path)
	if err != nil {
		fmt.Fprintf(stderr, "%s\n", err.Error())
		return 1
	}
	outAbs, err := filepath.Abs(*output)
	if err != nil {
		fmt.Fprintf(stderr, "%s\n", err.Error())
		return 1
	}
	if samePath(inAbs, outAbs) {
		fmt.Fprintln(stderr, "input and output paths are the same")
		return 2
	}
	body, err := os.ReadFile(*path)
	if err != nil {
		fmt.Fprintf(stderr, "%s\n", err.Error())
		return 1
	}
	converted, report, err := gcode.Convert(body, gcode.Options{})
	if err != nil {
		fmt.Fprintf(stderr, "%s\n", err.Error())
		return 1
	}
	if err := gcode.WriteFile(*output, converted, *overwrite); err != nil {
		fmt.Fprintf(stderr, "%s\n", err.Error())
		return 1
	}
	fmt.Fprintf(stdout, "experimental: true\n")
	fmt.Fprintln(stdout, "This file is experimental and is not approved for upload.")
	fmt.Fprintf(stdout, "size: %d\n", report.OutputSize)
	fmt.Fprintf(stdout, "sha256: %s\n", report.OutputSHA256)
	fmt.Fprintf(stdout, "layers: %d\n", report.Layers)
	fmt.Fprintf(stdout, "width_mm: %g\n", report.WidthMM)
	fmt.Fprintf(stdout, "depth_mm: %g\n", report.DepthMM)
	fmt.Fprintf(stdout, "height_mm: %g\n", report.HeightMM)
	fmt.Fprintf(stdout, "header_width: %d\n", report.HeaderWidth)
	fmt.Fprintf(stdout, "header_depth: %d\n", report.HeaderDepth)
	fmt.Fprintf(stdout, "header_height: %d\n", report.HeaderHeight)
	fmt.Fprintf(stdout, "time_s: %d\n", report.TimeSeconds)
	fmt.Fprintf(stdout, "filament_mm: %d\n", report.FilamentMM)
	fmt.Fprintf(stdout, "volume_mm3: %d\n", report.VolumeMM3)
	fmt.Fprintf(stdout, "weight_g: %d\n", report.WeightG)
	fmt.Fprintf(stdout, "feed_changes: %d\n", len(report.FeedChanges))
	fmt.Fprintf(stdout, "rounding_continuations: %d\n", report.RoundingContinuations)
	fmt.Fprintf(stdout, "bed_temperature_commands_removed: %d\n", report.BedTemperatureCommandsRemoved)
	for _, change := range report.FeedChanges {
		fmt.Fprintf(stdout, "feed line %d: %s -> %s then G1 F%s\n", change.Line, change.Original, change.Rewritten, formatCLIFeed(change.RestoredF))
	}
	for _, warning := range report.Warnings {
		fmt.Fprintf(stdout, "warning: %s\n", warning)
	}
	return 0
}

func runGcodeValidateXcode(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("gcode validate-xcode", flag.ContinueOnError)
	fs.SetOutput(stderr)
	path := fs.String("file", "", "local translated .xcode file")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if fs.NArg() != 0 || *path == "" {
		fmt.Fprint(stderr, gcodeUsage)
		return 2
	}
	body, err := gcode.ReadBoundedFile(*path)
	if err != nil {
		fmt.Fprintf(stderr, "%s\n", err.Error())
		return 1
	}
	report, err := gcode.ValidateTranslatedXcode(body, gcode.DefaultMachineLimits())
	fmt.Fprintf(stdout, "size: %d\n", report.Size)
	fmt.Fprintf(stdout, "sha256: %s\n", report.SHA256)
	if err != nil {
		fmt.Fprintf(stdout, "result: invalid\n")
		fmt.Fprintf(stderr, "%s\n", err.Error())
		fmt.Fprintln(stdout, "This command does not authorize upload or contact a printer.")
		return 1
	}
	fmt.Fprintf(stdout, "layers: %d\n", report.Layers)
	if report.MotionObserved {
		fmt.Fprintf(stdout, "motion_x: %g %g\n", report.MinX, report.MaxX)
		fmt.Fprintf(stdout, "motion_y: %g %g\n", report.MinY, report.MaxY)
		fmt.Fprintf(stdout, "motion_z: %g %g\n", report.MinZ, report.MaxZ)
		fmt.Fprintf(stdout, "max_path_feed: %g\n", report.MaxPathFeed)
		fmt.Fprintf(stdout, "max_z_feed: %g\n", report.MaxZFeed)
		fmt.Fprintf(stdout, "max_e_feed: %g\n", report.MaxEOnlyFeed)
		fmt.Fprintf(stdout, "max_cross_section: %g\n", report.MaxCrossSection)
		fmt.Fprintf(stdout, "max_flow: %g\n", report.MaxFlow)
		fmt.Fprintf(stdout, "rounding_continuations: %d\n", report.RoundingContinuations)
	}
	fmt.Fprintf(stdout, "result: valid\n")
	for _, warning := range report.Warnings {
		fmt.Fprintf(stdout, "warning: %s\n", warning)
	}
	fmt.Fprintln(stdout, "This command does not authorize upload or contact a printer.")
	return 0
}

func samePath(a, b string) bool {
	return strings.EqualFold(filepath.Clean(a), filepath.Clean(b))
}

func formatCLIFeed(feed float64) string {
	if feed == float64(int(feed)) {
		return fmt.Sprintf("%d", int(feed))
	}
	return fmt.Sprintf("%g", feed)
}

const gcodeUsage = `openxmaker gcode inspect --file PATH
openxmaker gcode convert --file PATH --output PATH [--overwrite]
openxmaker gcode validate-xcode --file PATH

gcode inspect reads a local file and counts line endings and command words.
It prints whether the file is ready to store and whether its basename is a .xcode file.
It does not upload the file or send commands to a printer.
gcode convert translates supported OrcaSlicer 2.5.4 G-code into experimental Xcode.
It writes only after validation, refuses to overwrite by default, and does not upload or contact a printer.
Converted output is experimental and is not approved for upload.
gcode validate-xcode independently checks translated Xcode with the default machine limits.
It reports size, SHA-256, layers, observed motion and extrusion bounds, and warnings.
It does not authorize upload or contact a printer.
`
