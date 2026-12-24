package gcode

import (
	"bytes"
	"fmt"
	"math"
	"strconv"
	"strings"
)

// MachineLimits are the Phase 5A offline constraints.
type MachineLimits struct {
	MinX, MaxX          float64
	MinY, MaxY          float64
	MinZ, MaxZ          float64
	MaxPathFeed         float64
	MaxZFeed            float64
	MaxEOnlyFeed        float64
	MaxAccel            float64
	NozzleTemp          float64
	MaxVolumetric       float64
	MaxRetract          float64
	MaxUnretract        float64
	MaxOutstanding      float64
	ShutdownRetract     float64
	FilamentDiameter    float64
	FlowTolerance       float64
	MaxCrossSection     float64
	MinWidth, MaxWidth  float64
	HomeX, HomeY, HomeZ float64
}

// DefaultMachineLimits is the validated JOY AI+ PLA baseline.
func DefaultMachineLimits() MachineLimits {
	return MachineLimits{
		MinX: 0, MaxX: 120,
		MinY: 0, MaxY: 120,
		MinZ: 0, MaxZ: 120,
		MaxPathFeed:      9000,
		MaxZFeed:         600,
		MaxEOnlyFeed:     2100,
		MaxAccel:         1500,
		NozzleTemp:       225,
		MaxVolumetric:    8,
		MaxRetract:       4.5,
		MaxUnretract:     4.5,
		MaxOutstanding:   4.5,
		ShutdownRetract:  2.0,
		FilamentDiameter: 1.75,
		FlowTolerance:    0.15,
		MaxCrossSection:  0.40,
		MinWidth:         0.08,
		MaxWidth:         0.75,
		HomeX:            0,
		HomeY:            120,
		HomeZ:            120,
	}
}

func (m MachineLimits) withDefaults() MachineLimits {
	if m.MaxX == 0 && m.MaxY == 0 && m.MaxZ == 0 {
		return DefaultMachineLimits()
	}
	return m
}

// FeedChange records one Z-feed clamp and the restoration that followed it.
type FeedChange struct {
	Line       int
	Original   string
	Rewritten  string
	RestoredF  float64
	SourceFeed float64
}

type moveKind int

const (
	kindNone moveKind = iota
	kindTravel
	kindRetract
	kindUnretract
	kindPrime
	kindDeposit
	kindEOnly
	kindRounding
)

type machineState struct {
	limits                        MachineLimits
	x, y, z, e                    float64
	knownXYZ                      bool
	homed                         bool
	feed                          float64
	feedSet                       bool
	heated                        bool
	waitingHeat                   bool
	targetTemp                    float64
	fan                           int
	accel                         float64
	layer                         int
	seenLayer                     bool
	shutdown                      bool
	afterHeatOff                  bool
	primeDone                     bool
	inPrime                       bool
	primeStep                     int
	homeCount                     int
	disableCount                  int
	outstanding                   float64
	shutdownRetractLine           int
	shutdownRetractUsed           bool
	absE                          bool
	absXYZ                        bool
	unitsMM                       bool
	requireActiveLayer            bool
	currentType                   string
	currentWidth                  float64
	layerHeight                   float64
	layerZ                        float64
	layerZs                       []float64
	maxDepositZ                   float64
	depositSeen                   bool
	layerDeposits                 int
	outerMinX, outerMaxX          float64
	outerMinY, outerMaxY          float64
	outerSeen                     bool
	expandedMinX, expandedMaxX    float64
	expandedMinY, expandedMaxY    float64
	commands                      []string
	trajectory                    []trajPoint
	roundingEligible              bool
	lastDepositPath               float64
	lastDepositE                  float64
	lastDepositFeed               float64
	roundingContinuations         int
	bedTemperatureCommandsRemoved int
}

type trajPoint struct {
	X, Y, Z, E float64
	Feed       float64
	EDelta     float64
	Kind       moveKind
}

type parsedMove struct {
	word          string
	x, y, z, e, f *float64
	raw           string
}

func validateSource(lines []SourceLine, meta Metadata, limits MachineLimits) (*machineState, error) {
	exec, err := executableLines(lines)
	if err != nil {
		return nil, err
	}
	if err := requireEndOfGcode(exec); err != nil {
		return nil, err
	}
	state := newState(limits)
	state.shutdownRetractLine = identifyTerminalShutdownRetract(exec)
	currentLayer := 0
	layerChanges := 0
	for _, line := range exec {
		if err := state.noteComment(line); err != nil {
			return nil, err
		}
		text := strings.TrimSpace(string(line.Text))
		if text == ";LAYER_CHANGE" {
			layerChanges++
			if state.layerDeposits == 0 && state.seenLayer {
				return nil, lineErrorf(line.Number, "layer %d has no deposition", state.layer)
			}
			state.layerDeposits = 0
			state.invalidateRounding()
		}
		if isCommentOrBlank(line.Text) {
			continue
		}
		word, rest, ok := commandWord(line.Text)
		if !ok {
			continue
		}
		if err := state.apply(line.Number, word, rest, string(trimComment(line.Text)), false); err != nil {
			return nil, err
		}
		if word == "SET_PRINT_STATS_INFO" {
			n, err := parseCurrentLayer(rest)
			if err != nil {
				return nil, lineErrorf(line.Number, "%v", err)
			}
			if n != currentLayer+1 {
				return nil, lineErrorf(line.Number, "CURRENT_LAYER %d out of order", n)
			}
			if len(state.layerZs) != n {
				return nil, lineErrorf(line.Number, "CURRENT_LAYER %d does not match %d layer Z comments", n, len(state.layerZs))
			}
			currentLayer = n
			state.layer = n
			state.seenLayer = true
		}
	}
	if err := matchStartup(exec); err != nil {
		return nil, err
	}
	if err := matchShutdown(exec); err != nil {
		return nil, err
	}
	if state.homeCount != 1 {
		return nil, lineErrorf(0, "expected exactly one startup G28, found %d", state.homeCount)
	}
	if state.disableCount != 1 {
		return nil, lineErrorf(0, "expected exactly one shutdown M84, found %d", state.disableCount)
	}
	if !state.primeDone {
		return nil, lineErrorf(0, "tested startup prime sequence is incomplete")
	}
	if currentLayer != meta.Layers || layerChanges != meta.Layers || len(state.layerZs) != meta.Layers {
		return nil, lineErrorf(0, "layer statistics %d changes %d Z comments %d do not match metadata %d", currentLayer, layerChanges, len(state.layerZs), meta.Layers)
	}
	if state.layerDeposits == 0 {
		return nil, lineErrorf(0, "final layer has no deposition")
	}
	if err := checkLayerProgression(state, meta); err != nil {
		return nil, err
	}
	if !state.shutdown || !state.afterHeatOff {
		return nil, lineErrorf(0, "missing heater shutdown")
	}
	if state.shutdownRetractLine > 0 && !state.shutdownRetractUsed {
		return nil, lineErrorf(state.shutdownRetractLine, "terminal shutdown retraction was not applied")
	}
	if !state.outerSeen {
		return nil, lineErrorf(0, "could not recover outer-wall deposition bounds")
	}
	return state, nil
}

func (s *machineState) noteComment(line SourceLine) error {
	text := strings.TrimSpace(string(line.Text))
	switch {
	case strings.HasPrefix(text, ";TYPE:"):
		s.currentType = strings.TrimPrefix(text, ";TYPE:")
	case strings.HasPrefix(text, ";WIDTH:"):
		w, err := parseFinite(strings.TrimPrefix(text, ";WIDTH:"))
		if err != nil {
			return lineErrorf(line.Number, "invalid WIDTH")
		}
		if w < s.limits.MinWidth-1e-9 || w > s.limits.MaxWidth+1e-9 {
			return lineErrorf(line.Number, "WIDTH %g is outside the supported profile", w)
		}
		s.currentWidth = w
	case strings.HasPrefix(text, ";HEIGHT:"):
		h, err := parseFinite(strings.TrimPrefix(text, ";HEIGHT:"))
		if err != nil {
			return lineErrorf(line.Number, "invalid HEIGHT")
		}
		if err := checkSupportedHeight(h); err != nil {
			return lineErrorf(line.Number, "%v", err)
		}
		s.layerHeight = h
	case strings.HasPrefix(text, ";Z:"):
		z, err := parseFinite(strings.TrimPrefix(text, ";Z:"))
		if err != nil {
			return lineErrorf(line.Number, "invalid layer Z")
		}
		s.layerZ = z
		s.layerZs = append(s.layerZs, z)
	}
	if text == ";LAYER_CHANGE" {
		s.invalidateRounding()
	}
	return nil
}

func checkSupportedHeight(h float64) error {
	for _, allowed := range []float64{0.2, 0.3, 0.4} {
		if math.Abs(h-allowed) <= 0.001 {
			return nil
		}
	}
	return fmt.Errorf("HEIGHT %g is outside the supported profile", h)
}

func checkLayerProgression(state *machineState, meta Metadata) error {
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
	if math.Abs(state.layerZs[len(state.layerZs)-1]-meta.MaxZHeight) > 0.011 {
		return lineErrorf(0, "last layer Z %g does not agree with max_z_height %g", state.layerZs[len(state.layerZs)-1], meta.MaxZHeight)
	}
	if !state.depositSeen {
		return lineErrorf(0, "no model deposition was found")
	}
	if math.Abs(state.maxDepositZ-meta.MaxZHeight) > 0.011 {
		return lineErrorf(0, "deposition Z %g does not agree with max_z_height %g", state.maxDepositZ, meta.MaxZHeight)
	}
	if meta.MaxZHeight > state.limits.MaxZ+1e-9 {
		return lineErrorf(0, "max_z_height %g exceeds machine Z limit %g", meta.MaxZHeight, state.limits.MaxZ)
	}
	return nil
}

func requireEndOfGcode(lines []SourceLine) error {
	for i := len(lines) - 1; i >= 0; i-- {
		text := strings.TrimSpace(string(lines[i].Text))
		if text == "" {
			continue
		}
		if text != ";End of Gcode" {
			return lineErrorf(lines[i].Number, "expected ;End of Gcode as the final nonblank line")
		}
		return nil
	}
	return lineErrorf(0, "missing ;End of Gcode")
}

func executableLines(lines []SourceLine) ([]SourceLine, error) {
	start, end := -1, -1
	starts, ends := 0, 0
	for i, line := range lines {
		text := strings.TrimSpace(string(line.Text))
		if strings.Contains(text, "EXECUTABLE_BLOCK") && text != "; EXECUTABLE_BLOCK_START" && text != "; EXECUTABLE_BLOCK_END" {
			return nil, lineErrorf(line.Number, "malformed executable block marker")
		}
		if text == "; EXECUTABLE_BLOCK_START" {
			starts++
			if starts > 1 {
				return nil, lineErrorf(line.Number, "duplicate EXECUTABLE_BLOCK_START")
			}
			if ends > 0 {
				return nil, lineErrorf(line.Number, "nested or out-of-order executable block markers")
			}
			start = i
		}
		if text == "; EXECUTABLE_BLOCK_END" {
			ends++
			if ends > 1 {
				return nil, lineErrorf(line.Number, "duplicate EXECUTABLE_BLOCK_END")
			}
			if starts == 0 {
				return nil, lineErrorf(line.Number, "EXECUTABLE_BLOCK_END before EXECUTABLE_BLOCK_START")
			}
			end = i
		}
	}
	if starts != 1 || ends != 1 || start < 0 || end < 0 {
		return nil, lineErrorf(0, "missing EXECUTABLE_BLOCK")
	}
	if end <= start {
		return nil, lineErrorf(lines[end].Number, "malformed executable block markers")
	}
	for i, line := range lines {
		if i > start && i < end {
			continue
		}
		if isCommentOrBlank(line.Text) {
			continue
		}
		if _, _, ok := commandWord(line.Text); ok {
			return nil, lineErrorf(line.Number, "executable command outside EXECUTABLE_BLOCK")
		}
	}
	return lines[start+1 : end], nil
}

func matchStartup(lines []SourceLine) error {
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
		"G0 F6000 X12 Y0 Z0.3",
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

func validatedTerminalShutdown() []string {
	return []string{
		"G92 E0",
		"M106 S0",
		"G92 E0",
		"G1 F2100 E-2",
		"G92 E0",
		"G90",
		"G0 X0 Y120 F6000",
		"G0 Z120 F500",
		"M107",
		"M104 S0",
		"M84 XYZE",
		"M82",
	}
}

func identifyTerminalShutdownRetract(lines []SourceLine) int {
	want := validatedTerminalShutdown()
	got := commandTexts(lines)
	if len(got) < len(want) {
		return 0
	}
	tail := got[len(got)-len(want):]
	for i := range want {
		if !commandEqual(tail[i].text, want[i]) {
			return 0
		}
	}
	return tail[3].line
}

func matchShutdown(lines []SourceLine) error {
	want := validatedTerminalShutdown()
	got := commandTexts(lines)
	if len(got) < len(want) {
		return lineErrorf(0, "shutdown sequence is incomplete")
	}
	tail := got[len(got)-len(want):]
	for i := range want {
		if !commandEqual(tail[i].text, want[i]) {
			return lineErrorf(tail[i].line, "shutdown expected %s, got %s", want[i], tail[i].text)
		}
	}
	seenOff := false
	for _, item := range got {
		if commandEqual(item.text, "M104 S0") {
			seenOff = true
			continue
		}
		if seenOff {
			word := strings.Fields(item.text)[0]
			if word == "M104" || word == "M109" || word == "G0" || word == "G1" {
				return lineErrorf(item.line, "heating or motion after heater shutdown")
			}
		}
	}
	if !seenOff {
		return lineErrorf(0, "missing M104 S0")
	}
	return nil
}

type cmdItem struct {
	line int
	text string
}

func commandTexts(lines []SourceLine) []cmdItem {
	var out []cmdItem
	for _, line := range lines {
		if isCommentOrBlank(line.Text) {
			continue
		}
		body := string(trimComment(line.Text))
		if body == "" {
			continue
		}
		out = append(out, cmdItem{line: line.Number, text: body})
	}
	return out
}

func matchCommandPrefix(lines []SourceLine, want []string, label string) error {
	got := commandTexts(lines)
	if len(got) < len(want) {
		return lineErrorf(0, "%s sequence is incomplete", label)
	}
	for i, expected := range want {
		if !commandEqual(got[i].text, expected) {
			return lineErrorf(got[i].line, "%s expected %s, got %s", label, expected, got[i].text)
		}
	}
	return nil
}

func commandEqual(got, want string) bool {
	return normalizeCommand(got) == normalizeCommand(want)
}

func normalizeCommand(text string) string {
	return strings.Join(strings.Fields(text), " ")
}

func newState(limits MachineLimits) *machineState {
	return &machineState{limits: limits.withDefaults(), absE: false, absXYZ: true}
}

func (s *machineState) apply(line int, word string, rest []byte, raw string, output bool) error {
	s.commands = append(s.commands, word)
	switch word {
	case "G0", "G1":
		return s.applyMove(line, word, rest, raw, output)
	case "G21":
		if len(bytes.TrimSpace(rest)) != 0 {
			return lineErrorf(line, "G21 accepts no parameters")
		}
		s.unitsMM = true
		s.invalidateRounding()
		return nil
	case "G28":
		if len(bytes.TrimSpace(rest)) != 0 {
			return lineErrorf(line, "G28 must be the tested full homing sequence")
		}
		if s.homeCount > 0 || s.homed {
			return lineErrorf(line, "additional G28 is not allowed")
		}
		s.homeCount++
		s.homed = true
		s.knownXYZ = true
		s.x, s.y, s.z = s.limits.HomeX, s.limits.HomeY, s.limits.HomeZ
		s.invalidateRounding()
		return nil
	case "G90":
		if len(bytes.TrimSpace(rest)) != 0 {
			return lineErrorf(line, "G90 accepts no parameters")
		}
		s.absXYZ = true
		s.invalidateRounding()
		return nil
	case "G92":
		if normalizeCommand(string(rest)) != "E0" {
			return lineErrorf(line, "G92 is restricted to E0")
		}
		s.e = 0
		if s.inPrime && s.primeStep == 3 {
			s.inPrime = false
			s.primeDone = true
		}
		s.invalidateRounding()
		return nil
	case "M82":
		if len(bytes.TrimSpace(rest)) != 0 {
			return lineErrorf(line, "M82 accepts no parameters")
		}
		s.absE = true
		s.invalidateRounding()
		return nil
	case "M140", "M190":
		if output {
			return lineErrorf(line, "unsupported command %s", word)
		}
		if _, err := parsePlaceholderBedTemperature(word, rest); err != nil {
			return lineErrorf(line, "%v", err)
		}
		s.bedTemperatureCommandsRemoved++
		s.invalidateRounding()
		return nil
	case "M104", "M109":
		temp, err := parseSValue(rest)
		if err != nil {
			return lineErrorf(line, "%v", err)
		}
		if s.afterHeatOff && temp != 0 {
			return lineErrorf(line, "heating after shutdown")
		}
		if temp != 0 && temp != s.limits.NozzleTemp {
			return lineErrorf(line, "unsupported nozzle temperature %g", temp)
		}
		s.targetTemp = temp
		if word == "M109" && temp == s.limits.NozzleTemp {
			s.heated = true
			s.waitingHeat = false
		}
		if word == "M104" && temp == s.limits.NozzleTemp {
			s.waitingHeat = true
		}
		if temp == 0 {
			s.heated = false
			s.afterHeatOff = true
		}
		s.invalidateRounding()
		return nil
	case "M105":
		if len(bytes.TrimSpace(rest)) != 0 {
			return lineErrorf(line, "M105 accepts no parameters")
		}
		return nil
	case "M106":
		speed, err := parseSValue(rest)
		if err != nil {
			return lineErrorf(line, "%v", err)
		}
		if speed < 0 || speed > 255 {
			return lineErrorf(line, "M106 S out of range")
		}
		s.fan = int(speed)
		return nil
	case "M107":
		if len(bytes.TrimSpace(rest)) != 0 {
			return lineErrorf(line, "M107 accepts no parameters")
		}
		s.fan = 0
		return nil
	case "M84":
		if normalizeCommand(string(rest)) != "XYZE" {
			return lineErrorf(line, "M84 is restricted to XYZE")
		}
		if !s.afterHeatOff {
			return lineErrorf(line, "M84 is restricted to the tested shutdown sequence")
		}
		if s.disableCount > 0 {
			return lineErrorf(line, "additional M84 is not allowed")
		}
		s.disableCount++
		s.shutdown = true
		s.invalidateRounding()
		return nil
	case "SET_PRINT_STATS_INFO":
		if output && bytes.HasPrefix(bytes.TrimSpace(rest), []byte("TOTAL_LAYER=")) {
			if _, err := parseTotalLayer(rest); err != nil {
				return lineErrorf(line, "%v", err)
			}
			return nil
		}
		if _, err := parseCurrentLayer(rest); err != nil {
			return lineErrorf(line, "%v", err)
		}
		s.invalidateRounding()
		return nil
	case "SET_VELOCITY_LIMIT":
		accel, err := parseAccel(rest)
		if err != nil {
			return lineErrorf(line, "%v", err)
		}
		if accel <= 0 || accel > s.limits.MaxAccel {
			return lineErrorf(line, "ACCEL %g is outside the validated profile limit", accel)
		}
		s.accel = accel
		return nil
	default:
		return lineErrorf(line, "unsupported command %s", word)
	}
}

func (s *machineState) applyMove(line int, word string, rest []byte, raw string, output bool) error {
	move, err := parseMove(word, rest)
	if err != nil {
		return lineErrorf(line, "%v", err)
	}
	if !s.homed && (move.x != nil || move.y != nil || move.z != nil) {
		return lineErrorf(line, "motion before homing")
	}
	if !s.absXYZ && (move.x != nil || move.y != nil || move.z != nil) {
		return lineErrorf(line, "relative XYZ motion is not supported")
	}
	if move.e != nil && !s.absE {
		return lineErrorf(line, "relative extrusion is not supported")
	}
	if move.f != nil {
		if *move.f <= 0 {
			return lineErrorf(line, "invalid feed")
		}
		s.feed = *move.f
		s.feedSet = true
	}

	nextX, nextY, nextZ, nextE := s.x, s.y, s.z, s.e
	if move.x != nil {
		nextX = *move.x
	}
	if move.y != nil {
		nextY = *move.y
	}
	if move.z != nil {
		nextZ = *move.z
	}
	if move.e != nil {
		nextE = *move.e
	}

	xyzMove := nextX != s.x || nextY != s.y || nextZ != s.z
	zMove := move.z != nil
	eDelta := nextE - s.e
	if xyzMove && !s.knownXYZ {
		return lineErrorf(line, "motion with unresolved coordinates")
	}
	if xyzMove {
		if err := s.checkEnvelope(line, nextX, nextY, nextZ); err != nil {
			return err
		}
	}

	prime := s.isExactPrime(nextX, nextY, nextZ, eDelta)
	kind := classifyMove(xyzMove, eDelta, prime)
	if eDelta > 0 && !s.heated {
		return lineErrorf(line, "extrusion before heating sequence")
	}
	if eDelta < -1e-9 {
		if err := s.checkRetract(line, -eDelta, xyzMove, raw); err != nil {
			return err
		}
		if err := s.checkRetractSpeed(line, nextX, nextY, nextZ, eDelta); err != nil {
			return err
		}
	}
	if kind == kindUnretract && s.isRoundingCandidate(move, xyzMove, eDelta) {
		if eDelta > s.maxRoundingExtrusion()+1e-12 {
			if s.roundingContextOK() {
				return lineErrorf(line, "rounding continuation extrusion %g exceeds bound %g", eDelta, s.maxRoundingExtrusion())
			}
		} else if s.roundingContextOK() {
			kind = kindRounding
		}
	}
	if kind == kindUnretract {
		if err := s.checkUnretract(line, eDelta); err != nil {
			return err
		}
	}
	if kind == kindPrime {
		s.inPrime = true
		s.primeStep++
	}
	if (kind == kindDeposit || kind == kindRounding) && s.outstanding > 1e-4 {
		return lineErrorf(line, "deposition while retraction is outstanding")
	}
	if (kind == kindDeposit || kind == kindRounding) && !s.primeDone {
		return lineErrorf(line, "deposition before the tested startup prime sequence")
	}
	if (kind == kindDeposit || kind == kindRounding) && s.requireActiveLayer && !s.seenLayer {
		return lineErrorf(line, "model deposition before an active layer")
	}

	effectiveFeed := s.feed
	if xyzMove {
		if !s.feedSet {
			return lineErrorf(line, "motion without a feed")
		}
		if zMove {
			if output && effectiveFeed > s.limits.MaxZFeed+1e-6 {
				return lineErrorf(line, "Z feed %g exceeds %g", effectiveFeed, s.limits.MaxZFeed)
			}
			if !output && effectiveFeed > s.limits.MaxPathFeed+1e-6 {
				return lineErrorf(line, "feed %g exceeds path limit", effectiveFeed)
			}
		} else if effectiveFeed > s.limits.MaxPathFeed+1e-6 {
			return lineErrorf(line, "feed %g exceeds path limit", effectiveFeed)
		}
	}
	if kind == kindRounding {
		if !s.feedSet {
			return lineErrorf(line, "extrusion without feed")
		}
		if effectiveFeed > s.limits.MaxPathFeed+1e-6 {
			return lineErrorf(line, "feed %g exceeds path limit", effectiveFeed)
		}
	}

	if kind == kindDeposit || kind == kindPrime {
		if err := s.checkExtrusion(line, s.x, s.y, s.z, nextX, nextY, nextZ, eDelta, effectiveFeed, kind); err != nil {
			return err
		}
	}
	if kind == kindRounding {
		if err := s.checkRoundingContinuation(line, eDelta, effectiveFeed); err != nil {
			return err
		}
	}

	if kind == kindDeposit && s.currentType == "Outer wall" {
		s.noteOuter(nextX, nextY)
	}
	if kind == kindDeposit {
		if s.layerZ > 0 && math.Abs(nextZ-s.layerZ) > 0.05 {
			return lineErrorf(line, "deposition Z %g does not match layer Z %g", nextZ, s.layerZ)
		}
		s.depositSeen = true
		s.layerDeposits++
		if nextZ > s.maxDepositZ {
			s.maxDepositZ = nextZ
		}
	}

	depositPath := math.Hypot(nextX-s.x, nextY-s.y)
	if depositPath == 0 {
		depositPath = math.Abs(nextZ - s.z)
	}

	s.x, s.y, s.z, s.e = nextX, nextY, nextZ, nextE
	if move.x != nil || move.y != nil || move.z != nil {
		s.knownXYZ = true
	}
	if !s.primeDone && s.primeStep == 0 && math.Abs(s.x-12) < 1e-6 && math.Abs(s.y) < 1e-6 && math.Abs(s.z-0.3) < 1e-6 && eDelta == 0 && xyzMove {
		s.primeStep = 1
	}
	if xyzMove || eDelta != 0 {
		s.trajectory = append(s.trajectory, trajPoint{X: s.x, Y: s.y, Z: s.z, E: s.e, Feed: s.feed, EDelta: eDelta, Kind: kind})
	}
	switch kind {
	case kindDeposit:
		s.roundingEligible = depositPath > 0
		s.lastDepositPath = depositPath
		s.lastDepositE = eDelta
		s.lastDepositFeed = effectiveFeed
	case kindRounding:
		s.invalidateRounding()
		s.roundingContinuations++
	default:
		s.invalidateRounding()
	}
	return nil
}

// maxRoundingExtrusion is the largest filament increment that three-decimal
// XY quantization can hide without exceeding MaxCrossSection. The supported
// artifact assumes OrcaSlicer XY coordinates rounded to 0.001 mm. The hidden
// path is at most sqrt(2)*0.001 mm. This is not a general stationary-extrusion
// tolerance.
func (s *machineState) maxRoundingExtrusion() float64 {
	return s.limits.MaxCrossSection * math.Sqrt(2) * 0.001 / filamentArea()
}

func (s *machineState) invalidateRounding() {
	s.roundingEligible = false
	s.lastDepositPath = 0
	s.lastDepositE = 0
	s.lastDepositFeed = 0
}

func (s *machineState) isRoundingCandidate(move parsedMove, xyzMove bool, eDelta float64) bool {
	if xyzMove || eDelta <= 1e-9 {
		return false
	}
	if move.x == nil && move.y == nil {
		return false
	}
	if s.outstanding > 1e-6 {
		return false
	}
	return true
}

func (s *machineState) roundingContextOK() bool {
	if !s.roundingEligible || s.lastDepositPath <= 0 {
		return false
	}
	if !s.heated || !s.primeDone || s.inPrime || s.afterHeatOff || s.shutdown {
		return false
	}
	if !s.seenLayer {
		return false
	}
	if s.outstanding > 1e-6 {
		return false
	}
	return true
}

func (s *machineState) checkRoundingContinuation(line int, eDelta, feed float64) error {
	if !s.roundingEligible || s.lastDepositPath <= 0 {
		return lineErrorf(line, "rounding continuation without a preceding deposition segment")
	}
	combinedE := s.lastDepositE + eDelta
	combinedFeed := feed
	if s.lastDepositFeed > combinedFeed {
		combinedFeed = s.lastDepositFeed
	}
	cross := combinedE * filamentArea() / s.lastDepositPath
	if cross > s.limits.MaxCrossSection {
		return lineErrorf(line, "extrusion cross-section %g exceeds independent limit %g", cross, s.limits.MaxCrossSection)
	}
	return s.checkFlow(line, s.lastDepositPath, combinedE, combinedFeed)
}

func classifyMove(xyz bool, eDelta float64, prime bool) moveKind {
	switch {
	case prime:
		return kindPrime
	case eDelta < -1e-9:
		return kindRetract
	case !xyz && eDelta > 1e-9:
		return kindUnretract
	case !xyz:
		return kindEOnly
	case eDelta > 1e-9:
		return kindDeposit
	default:
		return kindTravel
	}
}

func (s *machineState) isExactPrime(x, y, z, eDelta float64) bool {
	if s.primeDone || !s.heated {
		return false
	}
	if math.Abs(y) > 1e-6 || math.Abs(z-0.3) > 1e-6 {
		return false
	}
	switch s.primeStep {
	case 1:
		return math.Abs(s.x-12) < 1e-6 && math.Abs(x-108) < 1e-6 && math.Abs(eDelta-13.5) < 1e-6
	case 2:
		return math.Abs(s.x-108) < 1e-6 && math.Abs(x-12) < 1e-6 && math.Abs(eDelta-13.5) < 1e-6
	default:
		return false
	}
}

const retractSpeedTolerance = 1e-6 // mm/s; does not admit 2101 mm/min

func (s *machineState) checkRetract(line int, retract float64, xyzMove bool, raw string) error {
	shutdown := line == s.shutdownRetractLine && s.shutdownRetractLine > 0 && !s.shutdownRetractUsed && !xyzMove && commandEqual(raw, "G1 F2100 E-2") && math.Abs(retract-s.limits.ShutdownRetract) < 1e-6
	limit := s.limits.MaxRetract
	if shutdown {
		limit = s.limits.ShutdownRetract
		s.shutdownRetractUsed = true
	}
	if retract > limit+1e-6 {
		return lineErrorf(line, "retraction distance %g exceeds limit", retract)
	}
	s.outstanding += retract
	maxOut := s.limits.MaxOutstanding
	if shutdown {
		maxOut += s.limits.ShutdownRetract
	}
	if s.outstanding > maxOut+1e-6 {
		return lineErrorf(line, "outstanding retraction %g exceeds limit", s.outstanding)
	}
	return nil
}

func (s *machineState) checkRetractSpeed(line int, nextX, nextY, nextZ, eDelta float64) error {
	if !s.feedSet {
		return lineErrorf(line, "retraction without a feed")
	}
	speed, err := nominalRetractSpeed(nextX-s.x, nextY-s.y, nextZ-s.z, eDelta, s.feed)
	if err != nil {
		return lineErrorf(line, "%v", err)
	}
	limit := s.limits.MaxEOnlyFeed / 60
	if speed > limit+retractSpeedTolerance {
		return lineErrorf(line, "retraction speed %g mm/s exceeds %g mm/s", speed, limit)
	}
	return nil
}

func nominalRetractSpeed(dx, dy, dz, eDelta, feed float64) (float64, error) {
	if feed <= 0 || math.IsNaN(feed) || math.IsInf(feed, 0) {
		return 0, fmt.Errorf("invalid effective feed")
	}
	if math.IsNaN(dx) || math.IsNaN(dy) || math.IsNaN(dz) || math.IsNaN(eDelta) || math.IsInf(dx, 0) || math.IsInf(dy, 0) || math.IsInf(dz, 0) || math.IsInf(eDelta, 0) {
		return 0, fmt.Errorf("nonfinite retraction motion")
	}
	length := math.Sqrt(dx*dx + dy*dy + dz*dz)
	if math.IsNaN(length) || math.IsInf(length, 0) {
		return 0, fmt.Errorf("nonfinite path length")
	}
	var speed float64
	if length == 0 {
		speed = feed / 60
	} else {
		duration := 60 * length / feed
		if duration <= 0 || math.IsNaN(duration) || math.IsInf(duration, 0) {
			return 0, fmt.Errorf("nonfinite retraction duration")
		}
		speed = math.Abs(eDelta) / duration
	}
	if math.IsNaN(speed) || math.IsInf(speed, 0) {
		return 0, fmt.Errorf("nonfinite retraction speed")
	}
	return speed, nil
}

func (s *machineState) checkUnretract(line int, eDelta float64) error {
	if s.outstanding <= 1e-6 {
		return lineErrorf(line, "unretract without outstanding retraction")
	}
	if eDelta > s.limits.MaxUnretract+1e-6 {
		return lineErrorf(line, "unretract distance %g exceeds limit", eDelta)
	}
	if eDelta > s.outstanding+1e-6 {
		return lineErrorf(line, "unretract %g exceeds outstanding retraction %g", eDelta, s.outstanding)
	}
	if s.feedSet && s.feed > s.limits.MaxEOnlyFeed+1e-6 {
		return lineErrorf(line, "E-only feed %g exceeds limit", s.feed)
	}
	s.outstanding -= eDelta
	if s.outstanding < 0 {
		s.outstanding = 0
	}
	return nil
}

func (s *machineState) checkEnvelope(line int, x, y, z float64) error {
	lim := s.limits
	if x < lim.MinX-1e-9 || x > lim.MaxX+1e-9 || y < lim.MinY-1e-9 || y > lim.MaxY+1e-9 || z < lim.MinZ-1e-9 || z > lim.MaxZ+1e-9 {
		return lineErrorf(line, "destination %.4f,%.4f,%.4f is outside the printable envelope", x, y, z)
	}
	return nil
}

func (s *machineState) checkExtrusion(line int, x0, y0, z0, x1, y1, z1, eDelta, feed float64, kind moveKind) error {
	if eDelta <= 0 {
		return nil
	}
	path := math.Hypot(x1-x0, y1-y0)
	if path == 0 {
		path = math.Abs(z1 - z0)
	}
	if kind == kindPrime {
		if eDelta > 27+1e-6 {
			return lineErrorf(line, "prime extrusion %g is outside the tested sequence", eDelta)
		}
		return s.checkFlow(line, path, eDelta, feed)
	}
	if path <= 0 {
		return lineErrorf(line, "deposition without path length")
	}
	cross := eDelta * filamentArea() / path
	if cross > s.limits.MaxCrossSection {
		return lineErrorf(line, "extrusion cross-section %g exceeds independent limit %g", cross, s.limits.MaxCrossSection)
	}
	return s.checkFlow(line, path, eDelta, feed)
}

func (s *machineState) checkFlow(line int, path, eDelta, feed float64) error {
	if feed <= 0 {
		return lineErrorf(line, "extrusion without feed")
	}
	seconds := path / (feed / 60)
	if path == 0 {
		seconds = eDelta / (feed / 60)
	}
	if seconds <= 0 {
		return lineErrorf(line, "invalid extrusion duration")
	}
	flow := eDelta * filamentArea() / seconds
	if flow > s.limits.MaxVolumetric+s.limits.FlowTolerance {
		return lineErrorf(line, "volumetric flow %g exceeds %g mm3/s", flow, s.limits.MaxVolumetric)
	}
	return nil
}

func (s *machineState) noteOuter(x, y float64) {
	width := s.currentWidth
	if width <= 0 {
		width = 0.4
	}
	half := width / 2
	if !s.outerSeen {
		s.outerMinX, s.outerMaxX = x, x
		s.outerMinY, s.outerMaxY = y, y
		s.expandedMinX, s.expandedMaxX = x-half, x+half
		s.expandedMinY, s.expandedMaxY = y-half, y+half
		s.outerSeen = true
		return
	}
	if x < s.outerMinX {
		s.outerMinX = x
	}
	if x > s.outerMaxX {
		s.outerMaxX = x
	}
	if y < s.outerMinY {
		s.outerMinY = y
	}
	if y > s.outerMaxY {
		s.outerMaxY = y
	}
	if x-half < s.expandedMinX {
		s.expandedMinX = x - half
	}
	if x+half > s.expandedMaxX {
		s.expandedMaxX = x + half
	}
	if y-half < s.expandedMinY {
		s.expandedMinY = y - half
	}
	if y+half > s.expandedMaxY {
		s.expandedMaxY = y + half
	}
}

func (s *machineState) modelSize() (envelopeX, envelopeY, width, depth float64, err error) {
	if !s.outerSeen {
		return 0, 0, 0, 0, lineErrorf(0, "outer-wall bounds are missing")
	}
	envelopeX = s.outerMaxX - s.outerMinX
	envelopeY = s.outerMaxY - s.outerMinY
	width = s.expandedMaxX - s.expandedMinX
	depth = s.expandedMaxY - s.expandedMinY
	if width <= 0 || depth <= 0 {
		return 0, 0, 0, 0, lineErrorf(0, "ambiguous model bounds")
	}
	return envelopeX, envelopeY, width, depth, nil
}

func parseMove(word string, rest []byte) (parsedMove, error) {
	move := parsedMove{word: word, raw: string(rest)}
	if len(bytes.TrimSpace(rest)) == 0 {
		return move, fmt.Errorf("%s requires parameters", word)
	}
	seen := map[byte]bool{}
	for _, field := range strings.Fields(string(rest)) {
		if len(field) < 2 {
			return move, fmt.Errorf("malformed parameter %s", field)
		}
		axis := field[0]
		if axis >= 'a' && axis <= 'z' {
			axis -= 'a' - 'A'
		}
		if seen[axis] {
			return move, fmt.Errorf("duplicate parameter %c", axis)
		}
		seen[axis] = true
		value, err := parseFinite(field[1:])
		if err != nil {
			return move, fmt.Errorf("malformed number %s", field)
		}
		v := value
		switch axis {
		case 'X':
			move.x = &v
		case 'Y':
			move.y = &v
		case 'Z':
			move.z = &v
		case 'E':
			move.e = &v
		case 'F':
			move.f = &v
		default:
			return move, fmt.Errorf("unsupported parameter %s", field)
		}
	}
	if move.x == nil && move.y == nil && move.z == nil && move.e == nil && move.f == nil {
		return move, fmt.Errorf("%s requires parameters", word)
	}
	return move, nil
}

func parseSValue(rest []byte) (float64, error) {
	fields := strings.Fields(string(rest))
	if len(fields) != 1 || (fields[0][0] != 'S' && fields[0][0] != 's') {
		return 0, fmt.Errorf("expected S parameter")
	}
	return parseFinite(fields[0][1:])
}

func parseCurrentLayer(rest []byte) (int, error) {
	text := strings.TrimSpace(string(rest))
	if !strings.HasPrefix(text, "CURRENT_LAYER=") {
		return 0, fmt.Errorf("unsupported statistics field")
	}
	n, err := strconv.Atoi(strings.TrimPrefix(text, "CURRENT_LAYER="))
	if err != nil || n <= 0 {
		return 0, fmt.Errorf("invalid CURRENT_LAYER")
	}
	return n, nil
}

func parseTotalLayer(rest []byte) (int, error) {
	text := strings.TrimSpace(string(rest))
	if !strings.HasPrefix(text, "TOTAL_LAYER=") {
		return 0, fmt.Errorf("unsupported statistics field")
	}
	n, err := strconv.Atoi(strings.TrimPrefix(text, "TOTAL_LAYER="))
	if err != nil || n <= 0 {
		return 0, fmt.Errorf("invalid TOTAL_LAYER")
	}
	return n, nil
}

func parseAccel(rest []byte) (float64, error) {
	text := strings.TrimSpace(string(rest))
	if !strings.HasPrefix(text, "ACCEL=") {
		return 0, fmt.Errorf("SET_VELOCITY_LIMIT supports only ACCEL")
	}
	return parseFinite(strings.TrimPrefix(text, "ACCEL="))
}
