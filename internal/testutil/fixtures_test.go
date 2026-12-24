package testutil

import (
	"os"
	"path/filepath"
	"testing"
)

func TestPrivateResolverHonorsExplicitRoot(t *testing.T) {
	explicit := t.TempDir()
	other := t.TempDir()
	if err := os.WriteFile(filepath.Join(explicit, "iso-fixture.bin"), []byte("from-explicit-root"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(other, "iso-fixture.bin"), []byte("from-other-root"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("OPENXMAKER_PRIVATE_FIXTURES", explicit)

	path, body, err := findPrivate("iso-fixture.bin")
	if err != nil {
		t.Fatal(err)
	}
	if string(body) != "from-explicit-root" {
		t.Fatalf("read %q from %s", body, path)
	}
	if filepath.Dir(path) != explicit {
		t.Fatalf("resolved outside explicit root: %s", path)
	}
}

func TestPrivateResolverDoesNotFallBackWhenExplicitRootIsSet(t *testing.T) {
	explicit := t.TempDir()
	other := t.TempDir()
	if err := os.WriteFile(filepath.Join(other, "iso-fixture.bin"), []byte("from-other-root"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("OPENXMAKER_PRIVATE_FIXTURES", explicit)

	if _, _, err := findPrivate("iso-fixture.bin"); err == nil {
		t.Fatal("missing fixture in the explicit root must fail")
	}
	roots := privateRoots()
	if len(roots) != 1 || roots[0] != explicit {
		t.Fatalf("private roots %#v", roots)
	}
}

func TestPrivateLookupMissingFixtureFails(t *testing.T) {
	t.Setenv("OPENXMAKER_PRIVATE_FIXTURES", t.TempDir())
	if _, _, err := LookupPrivate("missing-required-fixture.bin"); err == nil {
		t.Fatal("missing required private fixture must fail rather than skip")
	}
}

func TestPrivateResolverDoesNotUseResearchFallbackWhenExplicitRootIsSet(t *testing.T) {
	t.Setenv("OPENXMAKER_PRIVATE_FIXTURES", t.TempDir())
	if _, _, err := LookupPrivate("XMaker_Cube_Test_01_UNVALIDATED.xcode"); err == nil {
		t.Fatal("explicit fixture root must not fall back to the research archive")
	}
	roots := privateRoots()
	if len(roots) != 1 {
		t.Fatalf("private roots %#v", roots)
	}
}
