package pkg

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestMaterializeCmdTar(t *testing.T) {
	if _, err := exec.LookPath("tar"); err != nil {
		t.Skip("tar not available")
	}
	configDir := t.TempDir()
	tree := filepath.Join(configDir, "tree")
	if err := os.MkdirAll(filepath.Join(tree, "Sample.app", "Contents"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(tree, "Sample.app", "Contents", "Info.plist"), []byte("<plist/>"), 0644); err != nil {
		t.Fatal(err)
	}
	archive := filepath.Join(configDir, "payload.tar")
	cmd := exec.Command("tar", "-cf", archive, "-C", tree, ".")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("tar create: %v\n%s", err, out)
	}

	sess := NewArchiveSession()
	defer sess.Close()
	got, err := sess.MaterializeCmd(SourceApp, [][]string{{"tar", "-xf", "payload.tar"}}, "", configDir)
	if err != nil {
		t.Fatal(err)
	}
	if filepath.Base(got) != "Sample.app" {
		t.Fatalf("app path %s", got)
	}
	if _, err := os.Stat(filepath.Join(got, "Contents", "Info.plist")); err != nil {
		t.Fatal(err)
	}
}

func TestMaterializeCmdPipeline(t *testing.T) {
	if _, err := exec.LookPath("tar"); err != nil {
		t.Skip("tar not available")
	}
	configDir := t.TempDir()
	tree := filepath.Join(configDir, "root")
	if err := os.MkdirAll(filepath.Join(tree, "bin"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(tree, "bin", "tool"), []byte("tool"), 0755); err != nil {
		t.Fatal(err)
	}

	sess := NewArchiveSession()
	defer sess.Close()
	got, err := sess.MaterializeCmd(SourceInputDir, [][]string{
		{"tar", "-cf", "-", "-C", filepath.Join(configDir, "root"), "."},
		{"tar", "-xf", "-"},
	}, "", configDir)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(got, "bin", "tool")); err != nil {
		t.Fatal(err)
	}
}

func TestMaterializeCmdErrors(t *testing.T) {
	sess := NewArchiveSession()
	defer sess.Close()
	if _, err := sess.MaterializeCmd(SourceBinary, [][]string{{"tar", "-cf", "-", "."}}, "", t.TempDir()); err == nil || !strings.Contains(err.Error(), "needs src") {
		t.Fatalf("binary without src: %v", err)
	}
	if _, err := sess.MaterializeCmd(SourceInputDir, [][]string{{"crate-missing-cmd-xyz"}}, "", t.TempDir()); err == nil {
		t.Fatal("missing program accepted")
	}
	if _, err := sess.MaterializeCmd(SourceInputDir, [][]string{{"false"}}, "", t.TempDir()); err == nil {
		t.Fatal("failing command accepted")
	}
}
