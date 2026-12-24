package gcode

import (
	"bytes"
	"crypto/sha256"
	"fmt"
	"strings"
)

// Options selects machine constraints for Convert.
type Options struct {
	Machine MachineLimits
}

// ConvertReport describes a completed offline conversion.
type ConvertReport struct {
	OutputSHA256                  string
	OutputSize                    int64
	Layers                        int
	WidthMM                       float64
	DepthMM                       float64
	HeightMM                      float64
	EnvelopeWidth                 float64
	EnvelopeDepth                 float64
	HeaderWidth                   int
	HeaderDepth                   int
	HeaderHeight                  int
	TimeSeconds                   int
	FilamentMM                    int
	VolumeMM3                     int
	WeightG                       int
	Warnings                      []string
	FeedChanges                   []FeedChange
	Experimental                  bool
	RoundingContinuations         int
	BedTemperatureCommandsRemoved int
}

// Convert translates supported OrcaSlicer G-code into experimental Xcode.
func Convert(input []byte, opt Options) ([]byte, ConvertReport, error) {
	parsed, err := parseInput(input)
	if err != nil {
		return nil, ConvertReport{}, err
	}
	meta, err := parseMetadata(parsed.Lines)
	if err != nil {
		return nil, ConvertReport{}, err
	}
	thumbs, err := parseThumbnails(parsed.Lines)
	if err != nil {
		return nil, ConvertReport{}, err
	}
	limits := opt.Machine.withDefaults()
	state, err := validateSource(parsed.Lines, meta, limits)
	if err != nil {
		return nil, ConvertReport{}, err
	}
	envelopeX, envelopeY, widthMM, depthMM, err := state.modelSize()
	if err != nil {
		return nil, ConvertReport{}, err
	}
	exec, err := executableLines(parsed.Lines)
	if err != nil {
		return nil, ConvertReport{}, err
	}
	filtered, removed := filterBedTemperatureCommands(exec)
	if removed != state.bedTemperatureCommandsRemoved {
		return nil, ConvertReport{}, lineErrorf(0, "bed temperature removal count %d does not match validated count %d", removed, state.bedTemperatureCommandsRemoved)
	}
	body, changes, err := rewriteBody(filtered, limits)
	if err != nil {
		return nil, ConvertReport{}, err
	}
	header := HeaderValues{
		TimeSeconds: meta.TimeSeconds,
		FilamentMM:  headerFilamentMM(meta.FilamentMM),
		VolumeMM3:   headerVolume(meta.FilamentMM),
		WeightG:     headerWeightG(meta.FilamentG),
		Width:       headerDimension(widthMM),
		Depth:       headerDimension(depthMM),
		Height:      headerDimension(meta.MaxZHeight),
		LayerHeight: "0.2",
	}
	output := serializeXcode(thumbs, header, body)
	if err := revalidateOutput(output, filtered, state, meta, limits, changes); err != nil {
		return nil, ConvertReport{}, err
	}
	if executableBedTemperaturePresent(output) {
		return nil, ConvertReport{}, lineErrorf(0, "translated output still contains an executable bed temperature command")
	}
	sum := sha256.Sum256(output)
	report := ConvertReport{
		OutputSHA256:                  fmt.Sprintf("%x", sum[:]),
		OutputSize:                    int64(len(output)),
		Layers:                        meta.Layers,
		WidthMM:                       widthMM,
		DepthMM:                       depthMM,
		HeightMM:                      meta.MaxZHeight,
		EnvelopeWidth:                 envelopeX,
		EnvelopeDepth:                 envelopeY,
		HeaderWidth:                   header.Width,
		HeaderDepth:                   header.Depth,
		HeaderHeight:                  header.Height,
		TimeSeconds:                   header.TimeSeconds,
		FilamentMM:                    header.FilamentMM,
		VolumeMM3:                     header.VolumeMM3,
		WeightG:                       header.WeightG,
		FeedChanges:                   changes,
		Experimental:                  true,
		RoundingContinuations:         state.roundingContinuations,
		BedTemperatureCommandsRemoved: removed,
		Warnings: []string{
			"experimental output; not approved for upload",
			"header WIDTH/DEPTH are expanded outer-wall estimates, not measured STL sizes",
			"PNG encoding may differ from any historical converter",
		},
	}
	return output, report, nil
}

func revalidateOutput(output []byte, sourceExec []SourceLine, source *machineState, meta Metadata, limits MachineLimits, changes []FeedChange) error {
	if bytes.Contains(output, []byte{'\n'}) && !bytes.Contains(output, []byte("\r\n")) {
		return lineErrorf(0, "output is not CRLF")
	}
	parsed, err := parseInput(output)
	if err != nil {
		return err
	}
	if parsed.LFOnly != 0 || parsed.CRLF == 0 {
		return lineErrorf(0, "output must use CRLF line endings")
	}
	if len(parsed.Lines) < 22 {
		return lineErrorf(0, "output header is truncated")
	}
	if string(parsed.Lines[0].Text) != ";Generated with X-MAKER Slicer." {
		return lineErrorf(1, "missing X-MAKER generator line")
	}
	if string(parsed.Lines[19].Text) != endOfHeaderPadded {
		return lineErrorf(20, "missing padded end-of-header marker")
	}
	if err := requireEndOfGcode(parsed.Lines); err != nil {
		return err
	}

	state := newState(limits)
	state.shutdownRetractLine = identifyTerminalShutdownRetract(parsed.Lines)
	sawTotal := false
	current := 0
	layerComments := 0
	inBody := false
	var body []SourceLine
	for _, line := range parsed.Lines {
		if string(line.Text) == endOfHeaderPadded {
			inBody = true
			continue
		}
		if !inBody {
			continue
		}
		text := strings.TrimSpace(string(line.Text))
		body = append(body, line)
		if err := state.noteComment(line); err != nil {
			return err
		}
		if strings.HasPrefix(text, ";LAYER:") {
			layerComments++
		}
		if isCommentOrBlank(line.Text) {
			continue
		}
		word, rest, ok := commandWord(line.Text)
		if !ok {
			continue
		}
		if word == "SET_PRINT_STATS_INFO" && strings.HasPrefix(strings.TrimSpace(string(rest)), "TOTAL_LAYER=") {
			n, err := parseTotalLayer(rest)
			if err != nil {
				return lineErrorf(line.Number, "%v", err)
			}
			if n != meta.Layers {
				return lineErrorf(line.Number, "TOTAL_LAYER %d does not match %d", n, meta.Layers)
			}
			sawTotal = true
		}
		if err := state.apply(line.Number, word, rest, string(trimComment(line.Text)), true); err != nil {
			return err
		}
		if word == "SET_PRINT_STATS_INFO" && strings.HasPrefix(strings.TrimSpace(string(rest)), "CURRENT_LAYER=") {
			n, err := parseCurrentLayer(rest)
			if err != nil {
				return lineErrorf(line.Number, "%v", err)
			}
			if n != current+1 {
				return lineErrorf(line.Number, "output CURRENT_LAYER out of order")
			}
			current = n
			state.layer = n
			state.seenLayer = true
		}
	}
	if !inBody {
		return lineErrorf(0, "output body is missing")
	}
	if !sawTotal || current != meta.Layers || layerComments != meta.Layers {
		return lineErrorf(0, "output layer statistics are incomplete")
	}
	if state.shutdownRetractLine > 0 && !state.shutdownRetractUsed {
		return lineErrorf(state.shutdownRetractLine, "output terminal shutdown retraction was not applied")
	}
	if err := checkLayerProgression(state, meta); err != nil {
		return err
	}
	if err := compareTrajectory(source.trajectory, state.trajectory); err != nil {
		return err
	}
	if err := compareExecutableRewrite(sourceExec, body, limits, changes); err != nil {
		return err
	}
	return nil
}

func compareTrajectory(source, output []trajPoint) error {
	if len(source) != len(output) {
		return lineErrorf(0, "output trajectory length %d does not match source %d", len(output), len(source))
	}
	for i := range source {
		if source[i].X != output[i].X || source[i].Y != output[i].Y || source[i].Z != output[i].Z || source[i].E != output[i].E {
			return lineErrorf(0, "output trajectory diverged at move %d", i+1)
		}
		if source[i].EDelta != output[i].EDelta || source[i].Kind != output[i].Kind {
			return lineErrorf(0, "output extrusion delta or move kind diverged at move %d", i+1)
		}
	}
	return nil
}

func compareExecutableRewrite(sourceExec, outputBody []SourceLine, limits MachineLimits, changes []FeedChange) error {
	limits = limits.withDefaults()
	src := commandTexts(sourceExec)
	out := commandTexts(outputBody)
	si, oi := 0, 0
	changeIdx := 0
	insertedTotal := false
	for si < len(src) {
		if oi >= len(out) {
			return lineErrorf(src[si].line, "output ended before source command %s", src[si].text)
		}
		srcCmd := src[si]
		outCmd := out[oi]
		if !insertedTotal && commandEqual(srcCmd.text, "M106 S0") {
			if !commandEqual(outCmd.text, srcCmd.text) {
				return lineErrorf(outCmd.line, "startup fan command changed")
			}
			si++
			oi++
			if oi >= len(out) || !strings.HasPrefix(normalizeCommand(out[oi].text), "SET_PRINT_STATS_INFO TOTAL_LAYER=") {
				return lineErrorf(srcCmd.line, "missing TOTAL_LAYER insertion")
			}
			insertedTotal = true
			oi++
			continue
		}
		srcMove, srcIsMove := parseCommandMove(srcCmd.text)
		if srcIsMove && srcMove.z != nil {
			srcFeed := modalFeedBefore(src, si)
			if srcFeed > limits.MaxZFeed+1e-6 {
				if changeIdx >= len(changes) {
					return lineErrorf(srcCmd.line, "missing recorded Z-feed clamp")
				}
				if !sameMoveIgnoringFeed(srcCmd.text, outCmd.text) || commandFeed(outCmd.text) != limits.MaxZFeed {
					return lineErrorf(outCmd.line, "Z-feed clamp does not match the intended rewrite")
				}
				oi++
				if oi >= len(out) {
					return lineErrorf(srcCmd.line, "missing feed restoration")
				}
				restored := commandFeed(out[oi].text)
				if !isFeedOnly(out[oi].text) || restored != srcFeed {
					return lineErrorf(out[oi].line, "feed restoration lost the source modal feed")
				}
				if formatFeed(restored) != formatFeed(srcFeed) {
					return lineErrorf(out[oi].line, "feed restoration lost numeric precision")
				}
				changeIdx++
				si++
				oi++
				continue
			}
		}
		if !commandEqual(srcCmd.text, outCmd.text) {
			return lineErrorf(outCmd.line, "output command %s does not match source %s", outCmd.text, srcCmd.text)
		}
		si++
		oi++
	}
	if oi != len(out) {
		return lineErrorf(out[oi].line, "unexpected extra output command %s", out[oi].text)
	}
	if changeIdx != len(changes) {
		return lineErrorf(0, "feed-change report does not match rewritten commands")
	}
	return nil
}

func parseCommandMove(text string) (parsedMove, bool) {
	word, rest, ok := commandWord([]byte(text))
	if !ok || (word != "G0" && word != "G1") {
		return parsedMove{}, false
	}
	move, err := parseMove(word, rest)
	if err != nil {
		return parsedMove{}, false
	}
	return move, true
}

func modalFeedBefore(cmds []cmdItem, index int) float64 {
	feed := 0.0
	for i := 0; i <= index; i++ {
		move, ok := parseCommandMove(cmds[i].text)
		if ok && move.f != nil {
			feed = *move.f
		}
	}
	return feed
}

func commandFeed(text string) float64 {
	move, ok := parseCommandMove(text)
	if !ok || move.f == nil {
		return 0
	}
	return *move.f
}

func isFeedOnly(text string) bool {
	move, ok := parseCommandMove(text)
	return ok && move.f != nil && move.x == nil && move.y == nil && move.z == nil && move.e == nil
}

func sameMoveIgnoringFeed(a, b string) bool {
	aw, ar, aok := commandWord([]byte(a))
	bw, br, bok := commandWord([]byte(b))
	if !aok || !bok || aw != bw {
		return false
	}
	am, err := parseMove(aw, ar)
	if err != nil {
		return false
	}
	bm, err := parseMove(bw, br)
	if err != nil {
		return false
	}
	return samePtr(am.x, bm.x) && samePtr(am.y, bm.y) && samePtr(am.z, bm.z) && samePtr(am.e, bm.e)
}

func samePtr(a, b *float64) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return *a == *b
}
