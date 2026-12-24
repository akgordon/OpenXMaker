package gcode

import (
	"fmt"
)

func isBedTemperatureCommand(word string) bool {
	return word == "M140" || word == "M190"
}

func parsePlaceholderBedTemperature(word string, rest []byte) (float64, error) {
	if !isBedTemperatureCommand(word) {
		return 0, fmt.Errorf("unsupported command %s", word)
	}
	temp, err := parseSValue(rest)
	if err != nil {
		return 0, err
	}
	if temp != 0 && temp != 1 {
		return 0, fmt.Errorf("unsupported command %s", word)
	}
	return temp, nil
}

func removableBedTemperatureCommand(line []byte) bool {
	word, rest, ok := commandWord(line)
	if !ok || !isBedTemperatureCommand(word) {
		return false
	}
	_, err := parsePlaceholderBedTemperature(word, rest)
	return err == nil
}

func filterBedTemperatureCommands(lines []SourceLine) ([]SourceLine, int) {
	out := make([]SourceLine, 0, len(lines))
	removed := 0
	for _, line := range lines {
		if removableBedTemperatureCommand(line.Text) {
			removed++
			continue
		}
		out = append(out, line)
	}
	return out, removed
}

func executableBedTemperaturePresent(body []byte) bool {
	parsed, err := parseInput(body)
	if err != nil {
		return true
	}
	for _, line := range parsed.Lines {
		word, _, ok := commandWord(line.Text)
		if ok && isBedTemperatureCommand(word) {
			return true
		}
	}
	return false
}
