package pkg

import (
	"archive/zip"
	"os"
	"path/filepath"
	"testing"
)

func TestSplitZIP(t *testing.T) {
	archive, inner, ok := SplitZIP("Sample.zip:Sample.app")
	if !ok || archive != "Sample.zip" || inner != "Sample.app" {
		t.Fatalf("local: %q %q %v", archive, inner, ok)
	}
	archive, inner, ok = SplitZIP("https://example.com/App.zip:Grok Build.app")
	if !ok || archive != "https://example.com/App.zip" || inner != "Grok Build.app" {
		t.Fatalf("remote: %q %q %v", archive, inner, ok)
	}
	if _, _, ok := SplitZIP("https://example.com/App.dmg"); ok {
		t.Fatal("dmg URL treated as zip")
	}
	if _, _, ok := SplitArchive("Sample.zip"); !ok {
		t.Fatal("SplitArchive missed zip")
	}
}

func TestZIPWalkXattrsAndBuild(t *testing.T) {
	dir := t.TempDir()
	archive := filepath.Join(dir, "Sample.zip")
	if err := WriteSampleZIP(archive); err != nil {
		t.Fatal(err)
	}
	z, err := OpenZIP(archive)
	if err != nil {
		t.Fatal(err)
	}
	defer z.Close()
	apps, err := z.Apps()
	if err != nil {
		t.Fatal(err)
	}
	if len(apps) != 1 || apps[0] != "/Sample.app" {
		t.Fatalf("apps=%v", apps)
	}
	target, err := z.Readlink("/Sample.app/Contents/MacOS/Current")
	if err != nil {
		t.Fatal(err)
	}
	if target != "Sample" {
		t.Fatalf("symlink %q", target)
	}
	attrs, err := z.Xattrs("/Sample.app/Contents/MacOS/Sample")
	if err != nil {
		t.Fatal(err)
	}
	if string(attrs["com.apple.cs.CodeDirectory"]) != "sample-cd" {
		t.Fatalf("xattrs=%v", attrs)
	}
	if err := z.Verify(); err != nil {
		t.Fatal(err)
	}
	ver, err := AppVersion(archive)
	if err != nil || ver != "1.2.3" {
		t.Fatalf("version %q %v", ver, err)
	}

	sess := NewArchiveSession()
	defer sess.Close()
	m, err := scanBundleSession(archive, sess)
	if err != nil {
		t.Fatal(err)
	}
	if err := m.attachSidecars(); err != nil {
		t.Fatal(err)
	}
	found := false
	for _, n := range m.nodes {
		if n.name != "./Sample.app/Contents/MacOS/._Sample" {
			continue
		}
		found = true
		got, err := decodeAppleDouble(n.data)
		if err != nil {
			t.Fatal(err)
		}
		if string(got["com.apple.cs.CodeDirectory"]) != "sample-cd" {
			t.Fatalf("sidecar attrs=%v", got)
		}
	}
	if !found {
		t.Fatal("zip xattrs missing from package sidecar")
	}

	out := filepath.Join(dir, "sample.pkg")
	if err := Build(BuildConfig{App: archive, OutputPath: out}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(out); err != nil {
		t.Fatal(err)
	}
}

func TestZIPSniffDownload(t *testing.T) {
	dir := t.TempDir()
	archive := filepath.Join(dir, "Sample.zip")
	if err := WriteSampleZIP(archive); err != nil {
		t.Fatal(err)
	}
	if got := sniffExt(archive); got != ".zip" {
		t.Fatalf("sniff=%q", got)
	}
}

func TestZIPRejectsEscapingSymlinkTargetRead(t *testing.T) {
	dir := t.TempDir()
	archive := filepath.Join(dir, "link.zip")
	f, err := os.Create(archive)
	if err != nil {
		t.Fatal(err)
	}
	w := zip.NewWriter(f)
	h := &zip.FileHeader{Name: "Sample.app/link", Method: zip.Store}
	h.SetMode(os.ModeSymlink | 0755)
	lw, err := w.CreateHeader(h)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := lw.Write([]byte("Sample")); err != nil {
		t.Fatal(err)
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	z, err := OpenZIP(archive)
	if err != nil {
		t.Fatal(err)
	}
	defer z.Close()
	if _, err := z.ReadFile("/Sample.app/link"); err == nil {
		t.Fatal("symlink read as file")
	}
}
