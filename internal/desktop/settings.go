package desktop

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
)

const settingsFileName = "settings.json"

// Settings is the local desktop configuration. It stores no credentials.
type Settings struct {
	LastAddress string `json:"lastAddress"`
}

// SettingsPath returns the settings file under os.UserConfigDir().
func SettingsPath() (string, error) {
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "OpenXMaker", settingsFileName), nil
}

// LoadSettings reads the local settings file. Missing or malformed files
// return empty settings and an error describing the problem.
func LoadSettings(path string) (Settings, error) {
	if path == "" {
		return Settings{}, fmt.Errorf("settings path is empty")
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return Settings{}, nil
		}
		return Settings{}, err
	}
	var settings Settings
	if err := json.Unmarshal(raw, &settings); err != nil {
		return Settings{}, fmt.Errorf("settings file is malformed")
	}
	return settings, nil
}

// SaveSettings writes settings through a temporary file and then replaces the
// destination so a crash does not leave a partially written settings file.
func SaveSettings(path string, settings Settings) error {
	if path == "" {
		return fmt.Errorf("settings path is empty")
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	raw, err := json.MarshalIndent(settings, "", "  ")
	if err != nil {
		return err
	}
	raw = append(raw, '\n')
	tmp, err := os.CreateTemp(filepath.Dir(path), "settings-*.tmp")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName)
	if _, err := tmp.Write(raw); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return replaceFile(tmpName, path)
}

var renamePath = os.Rename

func replaceFile(tmpName, path string) error {
	if _, err := os.Stat(path); os.IsNotExist(err) {
		return renamePath(tmpName, path)
	} else if err != nil {
		return err
	}
	backup := path + ".bak"
	_ = os.Remove(backup)
	if err := renamePath(path, backup); err != nil {
		return err
	}
	if err := renamePath(tmpName, path); err != nil {
		if restoreErr := renamePath(backup, path); restoreErr != nil {
			return fmt.Errorf("settings replacement failed and previous file could not be restored: %v", err)
		}
		return err
	}
	_ = os.Remove(backup)
	return nil
}
