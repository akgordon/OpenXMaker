package desktop

import (
	"os"
	"path/filepath"
	"testing"
)

func TestSaveSettingsPreservesPreviousFileOnReplacementFailure(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "settings.json")
	if err := SaveSettings(path, Settings{LastAddress: "192.168.4.10"}); err != nil {
		t.Fatal(err)
	}
	original, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}

	renamePath = func(oldpath, newpath string) error {
		if newpath == path && oldpath != path+".bak" {
			return os.ErrPermission
		}
		return os.Rename(oldpath, newpath)
	}
	t.Cleanup(func() { renamePath = os.Rename })

	if err := SaveSettings(path, Settings{LastAddress: "192.168.4.11"}); err == nil {
		t.Fatal("replacement failure was ignored")
	}
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != string(original) {
		t.Fatalf("previous settings were not preserved: %s", got)
	}
	loaded, err := LoadSettings(path)
	if err != nil || loaded.LastAddress != "192.168.4.10" {
		t.Fatalf("loaded %+v %v", loaded, err)
	}
}
