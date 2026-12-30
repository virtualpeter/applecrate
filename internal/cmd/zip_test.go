package cmd

import (
	"os"
	"path/filepath"
	"testing"

	"applecrate/internal/pkg"
)

func TestZIPListExtractBuild(t *testing.T) {
	dir := t.TempDir()
	archive := filepath.Join(dir, "Sample.zip")
	if err := pkg.WriteSampleZIP(archive); err != nil {
		t.Fatal(err)
	}
	if err := ListCommand([]string{archive}); err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(dir, "out")
	if err := os.Mkdir(out, 0755); err != nil {
		t.Fatal(err)
	}
	if err := ExtractCommand([]string{archive, out}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(out, "Sample.app", "Contents", "Info.plist")); err != nil {
		t.Fatal(err)
	}
	if err := VerifyCommand([]string{archive}); err != nil {
		t.Fatal(err)
	}
	if err := VersionCommand([]string{archive}); err != nil {
		t.Fatal(err)
	}
	pkgPath := filepath.Join(dir, "sample.pkg")
	if err := BuildCommand([]string{"--app", archive, "--output", pkgPath}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(pkgPath); err != nil {
		t.Fatal(err)
	}
	innerPkg := filepath.Join(dir, "inner.pkg")
	if err := BuildCommand([]string{"--app", archive + ":Sample.app", "--output", innerPkg}); err != nil {
		t.Fatal(err)
	}
	if err := ListCommand([]string{archive + ":Sample.app"}); err != nil {
		t.Fatal(err)
	}
}
