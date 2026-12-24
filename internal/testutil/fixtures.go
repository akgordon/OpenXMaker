package testutil

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func PublicFile(t *testing.T, name string) string {
	t.Helper()
	path := filepath.Join(moduleRoot(t), "testdata", "public", name)
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("public fixture %s: %v", name, err)
	}
	return path
}

func PublicBytes(t *testing.T, name string) []byte {
	t.Helper()
	body, err := os.ReadFile(PublicFile(t, name))
	if err != nil {
		t.Fatal(err)
	}
	return body
}

func PrivateBytes(t *testing.T, names ...string) []byte {
	t.Helper()
	path, body, err := findPrivate(names...)
	if err != nil {
		t.Fatalf("required private fixture missing: %v", err)
	}
	if len(body) == 0 {
		t.Fatalf("required private fixture %s is empty", path)
	}
	return body
}

func PrivatePath(t *testing.T, names ...string) string {
	t.Helper()
	path, _, err := findPrivate(names...)
	if err != nil {
		t.Fatalf("required private fixture missing: %v", err)
	}
	return path
}

func LookupPrivate(names ...string) (string, []byte, error) {
	return findPrivate(names...)
}

func findPrivate(names ...string) (string, []byte, error) {
	var last error
	for _, root := range privateRoots() {
		for _, name := range names {
			for _, candidate := range []string{
				filepath.Join(root, name),
				filepath.Join(root, "sample-models", name),
				filepath.Join(root, "sample-models", "samples", name),
				filepath.Join(root, "private-fixtures", name),
			} {
				body, err := os.ReadFile(candidate)
				if err == nil {
					return candidate, body, nil
				}
				last = err
			}
		}
	}
	if last == nil {
		last = os.ErrNotExist
	}
	return "", nil, last
}

func privateRoots() []string {
	if env := strings.TrimSpace(os.Getenv("OPENXMAKER_PRIVATE_FIXTURES")); env != "" {
		return []string{env}
	}
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		return nil
	}
	module := filepath.Clean(filepath.Join(filepath.Dir(file), "..", ".."))
	return []string{
		filepath.Join(module, "samples"),
		filepath.Join(module, "..", "research"),
		filepath.Join(module, "..", "research", "repo-archive"),
		filepath.Join(module, "..", "research", "repo-archive", "sample-models"),
		filepath.Join(module, "..", "research", "repo-archive", "private-fixtures"),
	}
}

func moduleRoot(t *testing.T) string {
	t.Helper()
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("cannot resolve module root")
	}
	return filepath.Clean(filepath.Join(filepath.Dir(file), "..", ".."))
}
