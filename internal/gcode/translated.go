package gcode

import (
	"crypto/sha256"
	"encoding/base64"
	"fmt"
	"math"
	"strconv"
	"strings"
)

const translatedHeaderLines = 20

// TranslatedXcodeReport describes an independent offline validation of
// OpenXMaker-translated Xcode. A valid result is format and safety-limit
// conformance. It is not upload authorization.
type TranslatedXcodeReport struct {
	Size                  int64
	SHA256                string
	Layers                int
	MinX, MaxX            float64
	MinY, MaxY            float64
	MinZ, MaxZ            float64
	MaxPathFeed           float64
	MaxZFeed              float64
	MaxEOnlyFeed          float64
	MaxCrossSection       float64
	MaxFlow               float64
	RoundingContinuations int
	MotionObserved        bool
	Warnings              []string
	Valid                 bool
}

// ValidateTranslatedXcode independently checks translated Xcode bytes.
// The original OrcaSlicer source is not required. Success does not authorize upload.
func ValidateTranslatedXcode(body []byte, limits MachineLimits) (TranslatedXcodeReport, error) {
	report := TranslatedXcodeReport{
		Size:   int64(len(body)),
		SHA256: fmt.Sprintf("%x", sha256.Sum256(body)),
		Warnings: []string{
			"independent validation is not upload authorization",
			"header TIME, WEIGHT, WIDTH, DEPTH, HEIGHT, provenance, and filename are advisory",
			"independent validation does not detect every possible byte modification",
			"source-dependent conversion checks were not performed",
			"PNG encoding may differ from any historical converter",
		},
	}
	limits = limits.withDefaults()
	parsed, _, err := parseTranslatedContainer(body)
	if err != nil {
		return report, err
	}
	state, layers, err := validateTranslatedBody(parsed.Lines[translatedHeaderLines:], limits)
	if err != nil {
		return report, err
	}
	observeTranslatedBounds(&report, state)
	report.Layers = layers
	report.RoundingContinuations = state.roundingContinuations
	report.Valid = true
	return report, nil
}

type translatedHeader struct {
	TimeSeconds int
	FilamentMM  int
	VolumeMM3   int
	WeightG     int
	Width       int
	Depth       int
	Height      int
}

func parseTranslatedContainer(body []byte) (*ParsedFile, translatedHeader, error) {
	parsed, err := parseInput(body)
	if err != nil {
		return nil, translatedHeader{}, err
	}
	if parsed.LFOnly != 0 || parsed.CRLF == 0 {
		return nil, translatedHeader{}, lineErrorf(0, "translated Xcode must use CRLF line endings")
	}
	for _, line := range parsed.Lines {
		if !line.CRLF {
			return nil, translatedHeader{}, lineErrorf(line.Number, "translated Xcode must use CRLF line endings")
		}
	}
	if len(parsed.Lines) < translatedHeaderLines+2 {
		return nil, translatedHeader{}, lineErrorf(0, "translated Xcode header is truncated")
	}

	headerEnds := 0
	generators := 0
	imageStarts := 0
	for _, line := range parsed.Lines {
		text := string(line.Text)
		switch text {
		case ";Generated with X-MAKER Slicer.":
			generators++
		case ";Start Of Image":
			imageStarts++
		case endOfHeaderPadded:
			headerEnds++
		}
		if strings.HasPrefix(strings.TrimSpace(text), ";End of header") && text != endOfHeaderPadded {
			return nil, translatedHeader{}, lineErrorf(line.Number, "malformed end-of-header marker")
		}
	}
	if generators != 1 {
		return nil, translatedHeader{}, lineErrorf(0, "expected exactly one X-MAKER generator line, found %d", generators)
	}
	if imageStarts != 1 {
		return nil, translatedHeader{}, lineErrorf(0, "expected exactly one image section, found %d", imageStarts)
	}
	if headerEnds != 1 {
		return nil, translatedHeader{}, lineErrorf(0, "expected exactly one padded end-of-header marker, found %d", headerEnds)
	}

	want := []string{
		";Generated with X-MAKER Slicer.",
		";Layer height: 0.2",
		";PRINTER:X-MAKER JOY AI+",
		"",
		";Start Of Image",
	}
	for i, expected := range want {
		if string(parsed.Lines[i].Text) != expected {
			return nil, translatedHeader{}, lineErrorf(parsed.Lines[i].Number, "header expected %q", expected)
		}
	}
	if err := decodeXcodeThumbnailLine(parsed.Lines[5], thumb48, thumb48); err != nil {
		return nil, translatedHeader{}, err
	}
	if err := decodeXcodeThumbnailLine(parsed.Lines[6], thumb140, thumb140); err != nil {
		return nil, translatedHeader{}, err
	}
	if string(parsed.Lines[7].Text) != "" {
		return nil, translatedHeader{}, lineErrorf(parsed.Lines[7].Number, "expected blank line after image section")
	}
	fixed := []string{
		";Filament type:X-MAKER PLA(1.75mm)",
		";ESMode:false",
		";VIDEO_MODE:1",
		";SEED:00000041",
	}
	for i, expected := range fixed {
		line := parsed.Lines[8+i]
		if string(line.Text) != expected {
			return nil, translatedHeader{}, lineErrorf(line.Number, "header expected %q", expected)
		}
	}
	header := translatedHeader{}
	fields := []struct {
		index  int
		prefix string
		dst    *int
	}{
		{12, ";TIME:", &header.TimeSeconds},
		{13, ";Filament used:", &header.FilamentMM},
		{14, ";Volume used:", &header.VolumeMM3},
		{15, ";WEIGHT:", &header.WeightG},
		{16, ";WIDTH:", &header.Width},
		{17, ";DEPTH:", &header.Depth},
		{18, ";HEIGHT:", &header.Height},
	}
	for _, field := range fields {
		line := parsed.Lines[field.index]
		value, err := parseHeaderInt(string(line.Text), field.prefix)
		if err != nil {
			return nil, translatedHeader{}, lineErrorf(line.Number, "%v", err)
		}
		*field.dst = value
	}
	if string(parsed.Lines[19].Text) != endOfHeaderPadded {
		return nil, translatedHeader{}, lineErrorf(20, "missing padded end-of-header marker")
	}
	for i := 0; i < translatedHeaderLines; i++ {
		line := parsed.Lines[i]
		if isCommentOrBlank(line.Text) {
			continue
		}
		if _, _, ok := commandWord(line.Text); ok {
			return nil, translatedHeader{}, lineErrorf(line.Number, "executable command hidden in header")
		}
	}
	return parsed, header, nil
}

func parseHeaderInt(text, prefix string) (int, error) {
	if !strings.HasPrefix(text, prefix) {
		return 0, fmt.Errorf("header expected %s", prefix)
	}
	raw := strings.TrimPrefix(text, prefix)
	if raw == "" || strings.ContainsAny(raw, " \t") {
		return 0, fmt.Errorf("malformed header field %s", prefix)
	}
	n, err := strconv.Atoi(raw)
	if err != nil || n < 0 {
		return 0, fmt.Errorf("malformed header field %s", prefix)
	}
	return n, nil
}

func decodeXcodeThumbnailLine(line SourceLine, width, height int) error {
	text := string(line.Text)
	if !strings.HasPrefix(text, ";") || strings.HasPrefix(text, "; ") {
		return lineErrorf(line.Number, "malformed Xcode thumbnail line")
	}
	payload := strings.TrimPrefix(text, ";")
	if payload == "" || strings.ContainsAny(payload, " \t") {
		return lineErrorf(line.Number, "malformed Xcode thumbnail payload")
	}
	if len(payload) > base64.StdEncoding.EncodedLen(maxThumbnailDecoded) {
		return lineErrorf(line.Number, "thumbnail encoded length %d exceeds limit", len(payload))
	}
	if base64.StdEncoding.DecodedLen(len(payload)) > maxThumbnailDecoded+2 {
		return lineErrorf(line.Number, "thumbnail encoded length %d exceeds limit", len(payload))
	}
	raw, err := base64.StdEncoding.DecodeString(payload)
	if err != nil {
		return lineErrorf(line.Number, "invalid thumbnail base64")
	}
	if len(raw) == 0 || len(raw) > maxThumbnailDecoded {
		return lineErrorf(line.Number, "thumbnail decoded size %d is out of bounds", len(raw))
	}
	if err := checkPNGHeader(raw, width, height); err != nil {
		return lineErrorf(line.Number, "%v", err)
	}
	if _, err := decodePNG(raw, width, height); err != nil {
		return lineErrorf(line.Number, "thumbnail decode failed: %v", err)
	}
	return nil
}

func validateTranslatedBody(lines []SourceLine, limits MachineLimits) (*machineState, int, error) {
	endIndex := -1
	endCount := 0
	for i, line := range lines {
		if strings.TrimSpace(string(line.Text)) != ";End of Gcode" {
			continue
		}
		endCount++
		endIndex = i
	}
	if endCount != 1 || endIndex < 0 {
		return nil, 0, lineErrorf(0, "expected exactly one ;End of Gcode marker, found %d", endCount)
	}
	for i := endIndex + 1; i < len(lines); i++ {
		if strings.TrimSpace(string(lines[i].Text)) == "" {
			continue
		}
		if _, _, ok := commandWord(lines[i].Text); ok {
			return nil, 0, lineErrorf(lines[i].Number, "executable command after ;End of Gcode")
		}
		return nil, 0, lineErrorf(lines[i].Number, "content after ;End of Gcode")
	}
	body := lines[:endIndex+1]
	if err := rejectUnsupportedTranslatedCommands(body); err != nil {
		return nil, 0, err
	}
	state := newState(limits)
	state.requireActiveLayer = true
	state.shutdownRetractLine = identifyTerminalShutdownRetract(body)
	sawTotal := false
	totalLayers := 0
	current := 0
	layerComments := 0
	layerChanges := 0
	layerCountSeen := false
	layerCount := 0
	seenExecutable := false
	inLayer := false
	zInLayer := 0
	layerCommentPending := false
	for _, line := range body {
		text := strings.TrimSpace(string(line.Text))
		if err := state.noteComment(line); err != nil {
			return nil, 0, err
		}
		if text == ";LAYER_CHANGE" {
			if !sawTotal || !layerCountSeen {
				return nil, 0, lineErrorf(line.Number, "LAYER_CHANGE before TOTAL_LAYER")
			}
			if inLayer {
				return nil, 0, lineErrorf(line.Number, "LAYER_CHANGE before CURRENT_LAYER")
			}
			layerChanges++
			if state.layerDeposits == 0 && state.seenLayer {
				return nil, 0, lineErrorf(line.Number, "layer %d has no deposition", state.layer)
			}
			state.layerDeposits = 0
			state.seenLayer = false
			inLayer = true
			zInLayer = 0
			layerCommentPending = false
		}
		if strings.HasPrefix(text, ";LAYER_COUNT:") {
			if layerCountSeen {
				return nil, 0, lineErrorf(line.Number, "duplicate LAYER_COUNT")
			}
			if sawTotal || layerChanges > 0 {
				return nil, 0, lineErrorf(line.Number, "LAYER_COUNT is out of order")
			}
			n, err := strconv.Atoi(strings.TrimPrefix(text, ";LAYER_COUNT:"))
			if err != nil || n <= 0 {
				return nil, 0, lineErrorf(line.Number, "invalid LAYER_COUNT")
			}
			layerCount = n
			layerCountSeen = true
		}
		if strings.HasPrefix(text, ";Z:") {
			if !inLayer {
				return nil, 0, lineErrorf(line.Number, "layer Z outside an open layer")
			}
			if layerCommentPending {
				return nil, 0, lineErrorf(line.Number, "layer Z after LAYER declaration")
			}
			zInLayer++
			if zInLayer > 1 {
				return nil, 0, lineErrorf(line.Number, "duplicate layer Z declaration")
			}
		}
		if strings.HasPrefix(text, ";LAYER:") {
			if !inLayer {
				return nil, 0, lineErrorf(line.Number, "LAYER comment outside an open layer")
			}
			if zInLayer != 1 {
				return nil, 0, lineErrorf(line.Number, "LAYER declaration before a single layer Z declaration")
			}
			if layerCommentPending {
				return nil, 0, lineErrorf(line.Number, "duplicate LAYER declaration")
			}
			n, err := strconv.Atoi(strings.TrimPrefix(text, ";LAYER:"))
			if err != nil || n < 0 {
				return nil, 0, lineErrorf(line.Number, "invalid LAYER comment")
			}
			if n != layerComments {
				return nil, 0, lineErrorf(line.Number, "LAYER %d out of order", n)
			}
			layerComments++
			layerCommentPending = true
		}
		if isCommentOrBlank(line.Text) {
			continue
		}
		word, rest, ok := commandWord(line.Text)
		if !ok {
			return nil, 0, lineErrorf(line.Number, "ambiguous executable syntax")
		}
		if !seenExecutable {
			seenExecutable = true
		}
		if word == "SET_PRINT_STATS_INFO" && strings.HasPrefix(strings.TrimSpace(string(rest)), "TOTAL_LAYER=") {
			if sawTotal {
				return nil, 0, lineErrorf(line.Number, "duplicate TOTAL_LAYER")
			}
			if !layerCountSeen || layerChanges > 0 || current > 0 {
				return nil, 0, lineErrorf(line.Number, "TOTAL_LAYER is out of order")
			}
			n, err := parseTotalLayer(rest)
			if err != nil {
				return nil, 0, lineErrorf(line.Number, "%v", err)
			}
			totalLayers = n
			sawTotal = true
		}
		if err := state.apply(line.Number, word, rest, string(trimComment(line.Text)), true); err != nil {
			return nil, 0, err
		}
		if word == "SET_PRINT_STATS_INFO" && strings.HasPrefix(strings.TrimSpace(string(rest)), "CURRENT_LAYER=") {
			n, err := parseCurrentLayer(rest)
			if err != nil {
				return nil, 0, lineErrorf(line.Number, "%v", err)
			}
			if !inLayer {
				return nil, 0, lineErrorf(line.Number, "CURRENT_LAYER without LAYER_CHANGE")
			}
			if zInLayer != 1 {
				return nil, 0, lineErrorf(line.Number, "CURRENT_LAYER before a single layer Z declaration")
			}
			if !layerCommentPending {
				return nil, 0, lineErrorf(line.Number, "CURRENT_LAYER before LAYER comment")
			}
			if n != current+1 {
				return nil, 0, lineErrorf(line.Number, "CURRENT_LAYER %d out of order", n)
			}
			if len(state.layerZs) != n {
				return nil, 0, lineErrorf(line.Number, "CURRENT_LAYER %d does not match %d layer Z comments", n, len(state.layerZs))
			}
			current = n
			state.layer = n
			state.seenLayer = true
			inLayer = false
			layerCommentPending = false
		}
	}
	if !seenExecutable {
		return nil, 0, lineErrorf(0, "translated Xcode body has no executable commands")
	}
	if err := matchTranslatedStartup(body); err != nil {
		return nil, 0, err
	}
	if err := matchShutdown(body); err != nil {
		return nil, 0, err
	}
	if state.homeCount != 1 {
		return nil, 0, lineErrorf(0, "expected exactly one startup G28, found %d", state.homeCount)
	}
	if state.disableCount != 1 {
		return nil, 0, lineErrorf(0, "expected exactly one shutdown M84, found %d", state.disableCount)
	}
	if !state.primeDone {
		return nil, 0, lineErrorf(0, "tested startup prime sequence is incomplete")
	}
	if !state.absXYZ || !state.absE || !state.unitsMM {
		return nil, 0, lineErrorf(0, "absolute millimetre coordinate and extrusion modes are required")
	}
	if !sawTotal || !layerCountSeen {
		return nil, 0, lineErrorf(0, "translated layer statistics are incomplete")
	}
	if totalLayers != current || totalLayers != layerChanges || totalLayers != len(state.layerZs) || totalLayers != layerComments || totalLayers != layerCount {
		return nil, 0, lineErrorf(0, "layer statistics TOTAL_LAYER %d CURRENT_LAYER %d changes %d Z comments %d LAYER comments %d LAYER_COUNT %d", totalLayers, current, layerChanges, len(state.layerZs), layerComments, layerCount)
	}
	if totalLayers > maxLayers {
		return nil, 0, lineErrorf(0, "layer count %d exceeds %d", totalLayers, maxLayers)
	}
	if state.layerDeposits == 0 {
		return nil, 0, lineErrorf(0, "final layer has no deposition")
	}
	if err := checkTranslatedLayerProgression(state); err != nil {
		return nil, 0, err
	}
	if !state.shutdown || !state.afterHeatOff {
		return nil, 0, lineErrorf(0, "missing heater shutdown")
	}
	if state.shutdownRetractLine > 0 && !state.shutdownRetractUsed {
		return nil, 0, lineErrorf(state.shutdownRetractLine, "terminal shutdown retraction was not applied")
	}
	return state, totalLayers, nil
}

func rejectUnsupportedTranslatedCommands(lines []SourceLine) error {
	for _, line := range lines {
		if isCommentOrBlank(line.Text) {
			continue
		}
		if err := executableLineAmbiguous(line.Text); err != nil {
			return lineErrorf(line.Number, "%v", err)
		}
		word, _, ok := commandWord(line.Text)
		if !ok {
			return lineErrorf(line.Number, "ambiguous executable syntax")
		}
		switch word {
		case "G0", "G1", "G21", "G28", "G90", "G92", "M82", "M104", "M109", "M105", "M106", "M107", "M84", "SET_PRINT_STATS_INFO", "SET_VELOCITY_LIMIT":
		default:
			return lineErrorf(line.Number, "unsupported command %s", word)
		}
	}
	return nil
}

func matchTranslatedStartup(lines []SourceLine) error {
	want := []string{
		"M104 S225",
		"M105",
		"G28",
		"G0 X0 Y120 F6000",
		"G0 Z15 F500",
		"M109 S225",
		"G90",
		"M82",
		"G92 E0",
		"G0 F600 X12 Y0 Z0.3",
		"G1 F6000",
		"G1 F1200 X108 E13.5",
		"G1 X12 E27",
		"G92 E0",
		"G90",
		"G21",
		"M82",
		"G92 E0",
		"M106 S0",
	}
	return matchCommandPrefix(lines, want, "startup")
}

func checkTranslatedLayerProgression(state *machineState) error {
	if len(state.layerZs) == 0 {
		return lineErrorf(0, "missing layer Z comments")
	}
	if math.Abs(state.layerZs[0]-0.3) > 0.011 {
		return lineErrorf(0, "first layer Z %g is not the supported 0.3 mm", state.layerZs[0])
	}
	for i := 1; i < len(state.layerZs); i++ {
		step := state.layerZs[i] - state.layerZs[i-1]
		if math.Abs(step-0.2) > 0.011 {
			return lineErrorf(0, "layer Z progression %g to %g is not the supported 0.2 mm step", state.layerZs[i-1], state.layerZs[i])
		}
	}
	lastZ := state.layerZs[len(state.layerZs)-1]
	if lastZ > state.limits.MaxZ+1e-9 {
		return lineErrorf(0, "last layer Z %g exceeds machine Z limit %g", lastZ, state.limits.MaxZ)
	}
	if !state.depositSeen {
		return lineErrorf(0, "no model deposition was found")
	}
	if math.Abs(state.maxDepositZ-lastZ) > 0.011 {
		return lineErrorf(0, "deposition Z %g does not agree with last layer Z %g", state.maxDepositZ, lastZ)
	}
	if state.maxDepositZ > state.limits.MaxZ+1e-9 {
		return lineErrorf(0, "deposition Z %g exceeds machine Z limit %g", state.maxDepositZ, state.limits.MaxZ)
	}
	return nil
}

func observeTranslatedBounds(report *TranslatedXcodeReport, state *machineState) {
	if state == nil || len(state.trajectory) == 0 {
		return
	}
	report.MotionObserved = true
	report.MinX, report.MaxX = state.trajectory[0].X, state.trajectory[0].X
	report.MinY, report.MaxY = state.trajectory[0].Y, state.trajectory[0].Y
	report.MinZ, report.MaxZ = state.trajectory[0].Z, state.trajectory[0].Z
	prevX, prevY, prevZ := state.limits.HomeX, state.limits.HomeY, state.limits.HomeZ
	lastDepositPath, lastDepositE, lastDepositFeed := 0.0, 0.0, 0.0
	lastDeposit := false
	for _, point := range state.trajectory {
		if point.X < report.MinX {
			report.MinX = point.X
		}
		if point.X > report.MaxX {
			report.MaxX = point.X
		}
		if point.Y < report.MinY {
			report.MinY = point.Y
		}
		if point.Y > report.MaxY {
			report.MaxY = point.Y
		}
		if point.Z < report.MinZ {
			report.MinZ = point.Z
		}
		if point.Z > report.MaxZ {
			report.MaxZ = point.Z
		}
		xyzMove := point.X != prevX || point.Y != prevY || point.Z != prevZ
		zMove := point.Z != prevZ
		switch {
		case xyzMove && zMove:
			if point.Feed > report.MaxZFeed {
				report.MaxZFeed = point.Feed
			}
		case xyzMove:
			if point.Feed > report.MaxPathFeed {
				report.MaxPathFeed = point.Feed
			}
		default:
			if point.Feed > report.MaxEOnlyFeed {
				report.MaxEOnlyFeed = point.Feed
			}
		}
		if point.Kind == kindDeposit || point.Kind == kindPrime {
			path := math.Hypot(point.X-prevX, point.Y-prevY)
			if path == 0 {
				path = math.Abs(point.Z - prevZ)
			}
			if path > 0 && point.EDelta > 0 {
				cross := point.EDelta * filamentArea() / path
				if cross > report.MaxCrossSection {
					report.MaxCrossSection = cross
				}
				seconds := path / (point.Feed / 60)
				if seconds > 0 {
					flow := point.EDelta * filamentArea() / seconds
					if flow > report.MaxFlow {
						report.MaxFlow = flow
					}
				}
			}
			lastDepositPath = path
			lastDepositE = point.EDelta
			lastDepositFeed = point.Feed
			lastDeposit = path > 0 && point.Kind == kindDeposit
		} else if point.Kind == kindRounding && lastDeposit {
			combinedE := lastDepositE + point.EDelta
			combinedFeed := point.Feed
			if lastDepositFeed > combinedFeed {
				combinedFeed = lastDepositFeed
			}
			if lastDepositPath > 0 && combinedE > 0 {
				cross := combinedE * filamentArea() / lastDepositPath
				if cross > report.MaxCrossSection {
					report.MaxCrossSection = cross
				}
				seconds := lastDepositPath / (combinedFeed / 60)
				if seconds > 0 {
					flow := combinedE * filamentArea() / seconds
					if flow > report.MaxFlow {
						report.MaxFlow = flow
					}
				}
			}
			lastDeposit = false
		} else {
			lastDeposit = false
		}
		prevX, prevY, prevZ = point.X, point.Y, point.Z
	}
}
