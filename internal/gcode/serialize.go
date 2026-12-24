package gcode

import (
	"bytes"
	"fmt"
	"strconv"
	"strings"
)

const (
	endOfHeaderPadded = ";End of header                                                                 "
	provenanceComment = "; Experimental OpenXMaker conversion from OrcaSlicer 2.5.4 - not approved for upload"
)

// HeaderValues are the derived Xcode header numbers.
type HeaderValues struct {
	TimeSeconds int
	FilamentMM  int
	VolumeMM3   int
	WeightG     int
	Width       int
	Depth       int
	Height      int
	LayerHeight string
}

func serializeXcode(thumbs Thumbnails, header HeaderValues, body []string) []byte {
	var b bytes.Buffer
	writeCRLF := func(line string) {
		b.WriteString(line)
		b.WriteString("\r\n")
	}
	writeCRLF(";Generated with X-MAKER Slicer.")
	writeCRLF(";Layer height: " + header.LayerHeight)
	writeCRLF(";PRINTER:X-MAKER JOY AI+")
	writeCRLF("")
	writeCRLF(";Start Of Image")
	writeCRLF(thumbs.Line48)
	writeCRLF(thumbs.Line140)
	writeCRLF("")
	writeCRLF(";Filament type:X-MAKER PLA(1.75mm)")
	writeCRLF(";ESMode:false")
	writeCRLF(";VIDEO_MODE:1")
	writeCRLF(";SEED:00000041")
	writeCRLF(fmt.Sprintf(";TIME:%d", header.TimeSeconds))
	writeCRLF(fmt.Sprintf(";Filament used:%d", header.FilamentMM))
	writeCRLF(fmt.Sprintf(";Volume used:%d", header.VolumeMM3))
	writeCRLF(fmt.Sprintf(";WEIGHT:%d", header.WeightG))
	writeCRLF(fmt.Sprintf(";WIDTH:%d", header.Width))
	writeCRLF(fmt.Sprintf(";DEPTH:%d", header.Depth))
	writeCRLF(fmt.Sprintf(";HEIGHT:%d", header.Height))
	writeCRLF(endOfHeaderPadded)
	writeCRLF("")
	writeCRLF(provenanceComment)
	for _, line := range body {
		writeCRLF(line)
	}
	return b.Bytes()
}

func rewriteBody(exec []SourceLine, limits MachineLimits) ([]string, []FeedChange, error) {
	limits = limits.withDefaults()
	var (
		out      []string
		changes  []FeedChange
		inserted bool
		x, y, z  float64
		feed     float64
		feedSet  bool
		homed    bool
	)
	for _, line := range exec {
		text := string(line.Text)
		trimmed := strings.TrimSpace(text)
		if !inserted && trimmed == ";LAYER_CHANGE" {
			return nil, nil, lineErrorf(line.Number, "missing startup fan command before first layer")
		}
		if isCommentOrBlank(line.Text) {
			out = append(out, text)
			continue
		}
		word, rest, ok := commandWord(line.Text)
		if !ok {
			out = append(out, text)
			continue
		}
		if isBedTemperatureCommand(word) {
			if _, err := parsePlaceholderBedTemperature(word, rest); err != nil {
				return nil, nil, lineErrorf(line.Number, "%v", err)
			}
			continue
		}
		if word == "G28" {
			homed = true
			x, y, z = limits.HomeX, limits.HomeY, limits.HomeZ
		}
		if word == "G0" || word == "G1" {
			move, err := parseMove(word, rest)
			if err != nil {
				return nil, nil, lineErrorf(line.Number, "%v", err)
			}
			if move.f != nil {
				feed = *move.f
				feedSet = true
			}
			nextX, nextY, nextZ := x, y, z
			if move.x != nil {
				nextX = *move.x
			}
			if move.y != nil {
				nextY = *move.y
			}
			if move.z != nil {
				nextZ = *move.z
			}
			zMove := homed && move.z != nil
			effective := feed
			if zMove && feedSet && effective > limits.MaxZFeed {
				rewritten := replaceFeed(text, limits.MaxZFeed)
				out = append(out, rewritten)
				restore := "G1 F" + formatFeed(feed)
				out = append(out, restore)
				changes = append(changes, FeedChange{
					Line:       line.Number,
					Original:   text,
					Rewritten:  rewritten,
					RestoredF:  feed,
					SourceFeed: effective,
				})
				x, y, z = nextX, nextY, nextZ
				continue
			}
			x, y, z = nextX, nextY, nextZ
		}
		if word == "M106" && !inserted && normalizeCommand(string(trimComment(line.Text))) == "M106 S0" {
			out = append(out, text)
			// Insert totals only for the startup cooling-off command, identified
			// by the following executable content still being pre-layer.
			if upcomingLayerChange(exec, line.Number) {
				out = append(out, fmt.Sprintf(";LAYER_COUNT:%d", countLayerChanges(exec)))
				out = append(out, fmt.Sprintf("SET_PRINT_STATS_INFO TOTAL_LAYER=%d", countLayerChanges(exec)))
				inserted = true
			}
			continue
		}
		if word == "SET_PRINT_STATS_INFO" {
			n, err := parseCurrentLayer(rest)
			if err != nil {
				return nil, nil, lineErrorf(line.Number, "%v", err)
			}
			out = append(out, fmt.Sprintf(";LAYER:%d", n-1))
			out = append(out, text)
			continue
		}
		out = append(out, text)
	}
	if !inserted {
		return nil, nil, lineErrorf(0, "did not insert layer totals")
	}
	return out, changes, nil
}

func upcomingLayerChange(exec []SourceLine, after int) bool {
	for _, line := range exec {
		if line.Number <= after {
			continue
		}
		text := strings.TrimSpace(string(line.Text))
		if text == "" {
			continue
		}
		return text == ";LAYER_CHANGE"
	}
	return false
}

func countLayerChanges(exec []SourceLine) int {
	n := 0
	for _, line := range exec {
		if strings.TrimSpace(string(line.Text)) == ";LAYER_CHANGE" {
			n++
		}
	}
	return n
}

func replaceFeed(line string, feed float64) string {
	comment := ""
	body := line
	if i := strings.IndexByte(line, ';'); i >= 0 {
		body = strings.TrimRight(line[:i], " \t")
		comment = line[i:]
	}
	fields := strings.Fields(body)
	replaced := false
	for i, field := range fields {
		if len(field) > 0 && (field[0] == 'F' || field[0] == 'f') {
			fields[i] = "F" + formatFeed(feed)
			replaced = true
		}
	}
	if !replaced {
		fields = append(fields, "F"+formatFeed(feed))
	}
	out := strings.Join(fields, " ")
	if comment != "" {
		out += " " + comment
	}
	return out
}

func formatFeed(feed float64) string {
	return strconv.FormatFloat(feed, 'f', -1, 64)
}
