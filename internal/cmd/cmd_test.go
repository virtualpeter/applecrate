package cmd

import (
	"encoding/json"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestConfigCmdTarApp(t *testing.T) {
	if _, err := exec.LookPath("tar"); err != nil {
		t.Skip("tar not available")
	}
	t.Setenv("CRATE_XAR_BACKEND", "xardoz")
	t.Setenv("CRATE_BOM_BACKEND", "gobom")
	dir := t.TempDir()
	app := filepath.Join(dir, "tree", "Sample.app")
	if err := os.MkdirAll(filepath.Join(app, "Contents"), 0755); err != nil {
		t.Fatal(err)
	}
	plist := `<plist version="1.0"><dict><key>CFBundleIdentifier</key><string>org.example.Sample</string>` +
		`<key>CFBundleShortVersionString</key><string>2.5</string></dict></plist>`
	if err := os.WriteFile(filepath.Join(app, "Contents", "Info.plist"), []byte(plist), 0644); err != nil {
		t.Fatal(err)
	}
	archive := filepath.Join(dir, "payload.tar")
	if out, err := exec.Command("tar", "-cf", archive, "-C", filepath.Join(dir, "tree"), ".").CombinedOutput(); err != nil {
		t.Fatalf("tar create: %v\n%s", err, out)
	}
	manifest := filepath.Join(dir, "crate.json")
	body := `{
  "org.example.receipt": {
    "app": { "cmd": [["tar", "-xf", "payload.tar"]], "dest": "/Applications" },
    "output": "Sample.pkg"
  }
}`
	if err := os.WriteFile(manifest, []byte(body), 0644); err != nil {
		t.Fatal(err)
	}
	if err := BuildCommand([]string{"--config", manifest}); err != nil {
		t.Fatal(err)
	}
	info := string(readXARMember(t, filepath.Join(dir, "Sample.pkg"), "PackageInfo"))
	if !strings.Contains(info, `identifier="org.example.receipt"`) || !strings.Contains(info, `version="2.5.0"`) {
		t.Fatalf("PackageInfo:\n%s", info)
	}
}

func TestConfigCmdWriteRoundTrip(t *testing.T) {
	if _, err := exec.LookPath("tar"); err != nil {
		t.Skip("tar not available")
	}
	dir := t.TempDir()
	app := filepath.Join(dir, "tree", "Sample.app")
	if err := os.MkdirAll(filepath.Join(app, "Contents"), 0755); err != nil {
		t.Fatal(err)
	}
	plist := `<plist version="1.0"><dict><key>CFBundleIdentifier</key><string>org.example.Sample</string>` +
		`<key>CFBundleShortVersionString</key><string>2.5</string></dict></plist>`
	if err := os.WriteFile(filepath.Join(app, "Contents", "Info.plist"), []byte(plist), 0644); err != nil {
		t.Fatal(err)
	}
	archive := filepath.Join(dir, "payload.tar")
	if out, err := exec.Command("tar", "-cf", archive, "-C", filepath.Join(dir, "tree"), ".").CombinedOutput(); err != nil {
		t.Fatalf("tar create: %v\n%s", err, out)
	}
	manifest := filepath.Join(dir, "crate.json")
	body := `{
  "org.example.receipt": {
    "app": { "cmd": [["tar", "-xf", "payload.tar"]], "dest": "/Applications" },
    "version": "2.5"
  }
}`
	if err := os.WriteFile(manifest, []byte(body), 0644); err != nil {
		t.Fatal(err)
	}
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	old := os.Stdout
	os.Stdout = w
	callErr := BuildCommand([]string{"--config", manifest, "--write"})
	_ = w.Close()
	os.Stdout = old
	out, _ := io.ReadAll(r)
	_ = r.Close()
	if callErr != nil {
		t.Fatal(callErr)
	}
	var top map[string]any
	if err := json.Unmarshal(out, &top); err != nil {
		t.Fatalf("write output: %v\n%s", err, out)
	}
	pkg, _ := top["org.example.receipt"].(map[string]any)
	appObj, _ := pkg["app"].(map[string]any)
	if appObj["cmd"] == nil {
		t.Fatalf("written config lost cmd:\n%s", out)
	}
}

func TestConfigCmdRejectsAndBinarySrc(t *testing.T) {
	dir := t.TempDir()
	manifest := filepath.Join(dir, "crate.json")
	write := func(s string) {
		if err := os.WriteFile(manifest, []byte(s), 0644); err != nil {
			t.Fatal(err)
		}
	}
	write(`{"org.example.receipt":{"app":{"cmd":"tar -xf payload.tar"}}}`)
	if err := BuildCommand([]string{"--config", manifest, "--write"}); err == nil || !strings.Contains(err.Error(), "cmd") {
		t.Fatalf("shell string accepted: %v", err)
	}
	write(`{"org.example.receipt":{"binary":{"cmd":[["curl","-fsSL","https://example.com/tool"]]}}}`)
	if err := BuildCommand([]string{"--config", manifest, "--write"}); err == nil || !strings.Contains(err.Error(), "needs src") {
		t.Fatalf("binary cmd without src accepted: %v", err)
	}
}

func TestConfigCmdFailure(t *testing.T) {
	dir := t.TempDir()
	manifest := filepath.Join(dir, "crate.json")
	body := `{"org.example.receipt":{"inputdir":{"cmd":[["false"]]},"output":"out.pkg"}}`
	if err := os.WriteFile(manifest, []byte(body), 0644); err != nil {
		t.Fatal(err)
	}
	if err := BuildCommand([]string{"--config", manifest}); err == nil {
		t.Fatal("failing cmd accepted")
	}
}

func TestConfigCmdSeveralApps(t *testing.T) {
	if _, err := exec.LookPath("tar"); err != nil {
		t.Skip("tar not available")
	}
	dir := t.TempDir()
	for _, name := range []string{"One.app", "Two.app"} {
		app := filepath.Join(dir, "tree", name, "Contents")
		if err := os.MkdirAll(app, 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(app, "Info.plist"), []byte("<plist/>"), 0644); err != nil {
			t.Fatal(err)
		}
	}
	archive := filepath.Join(dir, "payload.tar")
	if out, err := exec.Command("tar", "-cf", archive, "-C", filepath.Join(dir, "tree"), ".").CombinedOutput(); err != nil {
		t.Fatalf("tar create: %v\n%s", err, out)
	}
	manifest := filepath.Join(dir, "crate.json")
	body := `{"org.example.receipt":{"app":{"cmd":[["tar","-xf","payload.tar"]]},"output":"out.pkg"}}`
	if err := os.WriteFile(manifest, []byte(body), 0644); err != nil {
		t.Fatal(err)
	}
	err := BuildCommand([]string{"--config", manifest})
	if err == nil || !strings.Contains(err.Error(), "several apps") {
		t.Fatalf("several apps: %v", err)
	}
}
