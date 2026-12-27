package pkg

import (
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// MaterializeCmd runs an argv pipeline in a session temp directory and
// returns the local path that directory contributes for kind.
// inner is an optional path under that directory. configDir is the
// manifest directory used for {config} and relative input files.
func (s *ArchiveSession) MaterializeCmd(kind string, pipeline [][]string, inner, configDir string) (string, error) {
	if s == nil {
		return "", fmt.Errorf("%s cmd needs an open session", kind)
	}
	if len(pipeline) == 0 {
		return "", fmt.Errorf("%s cmd is empty", kind)
	}
	if (kind == SourceBinary || kind == SourceFile) && inner == "" {
		return "", fmt.Errorf("%s object with cmd needs src", kind)
	}
	out, err := os.MkdirTemp("", "crate-cmd-*")
	if err != nil {
		return "", err
	}
	s.cmdDirs = append(s.cmdDirs, out)
	if err := runCmdPipeline(pipeline, out, configDir); err != nil {
		return "", err
	}
	entries, err := os.ReadDir(out)
	if err != nil {
		return "", err
	}
	if len(entries) == 0 {
		return "", fmt.Errorf("%s cmd produced an empty directory", kind)
	}
	return resolveCmdOutput(kind, out, inner)
}

func runCmdPipeline(pipeline [][]string, outDir, configDir string) error {
	cmds := make([]*exec.Cmd, len(pipeline))
	for i, argv := range pipeline {
		if len(argv) == 0 || argv[0] == "" {
			return fmt.Errorf("cmd argv must not be empty")
		}
		resolved := substituteCmdArgv(argv, outDir, configDir)
		Tracef("cmd %s", strings.Join(resolved, " "))
		cmd := exec.Command(resolved[0], resolved[1:]...)
		cmd.Dir = outDir
		cmd.Stderr = os.Stderr
		cmds[i] = cmd
	}

	var parentEnds []*os.File
	closeParent := func() {
		for _, f := range parentEnds {
			_ = f.Close()
		}
		parentEnds = nil
	}
	for i := 0; i < len(cmds)-1; i++ {
		r, w, err := os.Pipe()
		if err != nil {
			closeParent()
			return err
		}
		cmds[i].Stdout = w
		cmds[i+1].Stdin = r
		parentEnds = append(parentEnds, r, w)
	}

	for i, cmd := range cmds {
		if err := cmd.Start(); err != nil {
			closeParent()
			for j := 0; j < i; j++ {
				_ = cmds[j].Process.Kill()
				_ = cmds[j].Wait()
			}
			return fmt.Errorf("cmd %s: %w", pipeline[i][0], err)
		}
	}
	closeParent()

	var first error
	for i, cmd := range cmds {
		if err := cmd.Wait(); err != nil && first == nil {
			first = fmt.Errorf("cmd %s: %w", pipeline[i][0], err)
		}
	}
	return first
}

func substituteCmdArgv(argv []string, outDir, configDir string) []string {
	out := make([]string, len(argv))
	for i, arg := range argv {
		arg = strings.ReplaceAll(arg, "{out}", outDir)
		if configDir != "" {
			arg = strings.ReplaceAll(arg, "{config}", configDir)
		}
		if i > 0 && configDir != "" && arg != "" && arg != "-" && arg != "." && arg != ".." && !filepath.IsAbs(arg) && !strings.HasPrefix(arg, "-") {
			candidate := filepath.Join(configDir, arg)
			if _, err := os.Lstat(candidate); err == nil {
				arg = candidate
			}
		}
		if i == 0 && configDir != "" && strings.Contains(arg, string(os.PathSeparator)) && !filepath.IsAbs(arg) {
			candidate := filepath.Join(configDir, arg)
			if _, err := os.Lstat(candidate); err == nil {
				arg = candidate
			}
		}
		out[i] = arg
	}
	return out
}

func resolveCmdOutput(kind, outDir, inner string) (string, error) {
	if inner != "" {
		path := inner
		if !filepath.IsAbs(path) {
			path = filepath.Join(outDir, path)
		}
		if _, err := os.Lstat(path); err != nil {
			return "", fmt.Errorf("%s cmd: %w", kind, err)
		}
		return path, nil
	}
	switch kind {
	case SourceApp:
		apps, err := findCmdApps(outDir)
		if err != nil {
			return "", err
		}
		switch len(apps) {
		case 1:
			return apps[0], nil
		case 0:
			return "", fmt.Errorf("%s: no .app bundle found", outDir)
		default:
			return "", fmt.Errorf("%s contains several apps: %s", outDir, strings.Join(apps, ", "))
		}
	case SourceInputDir:
		return outDir, nil
	case SourceBinary, SourceFile:
		return "", fmt.Errorf("%s object with cmd needs src", kind)
	default:
		return "", fmt.Errorf("unknown source kind %q", kind)
	}
}

func findCmdApps(root string) ([]string, error) {
	var apps []string
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !d.IsDir() {
			return nil
		}
		if strings.HasSuffix(d.Name(), ".app") {
			apps = append(apps, path)
			return filepath.SkipDir
		}
		return nil
	})
	return apps, err
}
