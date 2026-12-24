package gcode

import (
	"fmt"
	"os"
	"path/filepath"
)

// WriteFile publishes data to path using a temporary file in the destination directory.
// Existing destinations are refused unless overwrite is true. Input bytes are never rewritten.
func WriteFile(path string, data []byte, overwrite bool) error {
	if path == "" {
		return fmt.Errorf("output path is empty")
	}
	dir := filepath.Dir(path)
	if dir == "" {
		dir = "."
	}
	if !overwrite {
		if _, err := os.Stat(path); err == nil {
			return fmt.Errorf("destination exists: %s", path)
		} else if !os.IsNotExist(err) {
			return err
		}
	}
	tmp, err := os.CreateTemp(dir, ".openxmaker-*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	ok := false
	defer func() {
		if !ok {
			_ = tmp.Close()
			_ = os.Remove(tmpName)
		}
	}()
	if _, err := tmp.Write(data); err != nil {
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if overwrite {
		if err := os.Rename(tmpName, path); err != nil {
			return err
		}
		ok = true
		return nil
	}
	if err := os.Link(tmpName, path); err != nil {
		if os.IsExist(err) {
			return fmt.Errorf("destination exists: %s", path)
		}
		return fmt.Errorf("could not link %s into place: %w", path, err)
	}
	_ = os.Remove(tmpName)
	ok = true
	return nil
}
