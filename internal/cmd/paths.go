package cmd

import (
	"fmt"
	"os"
	"path"
	"path/filepath"
	"strings"

	"applecrate/internal/pkg"
)

const pathsDir = "/private/etc/paths.d"

func pathListValue(value any) ([]string, error) {
	switch v := value.(type) {
	case string:
		if v == "" {
			return nil, nil
		}
		return []string{v}, nil
	case []string:
		return append([]string(nil), v...), nil
	case []any:
		out := make([]string, len(v))
		for i, item := range v {
			s, ok := item.(string)
			if !ok || s == "" {
				return nil, fmt.Errorf("path entries must be nonempty strings")
			}
			out[i] = s
		}
		return out, nil
	default:
		return nil, fmt.Errorf("path must be a string or array of strings")
	}
}

func normalizePATHEntries(s *settings) error {
	if len(s.paths) == 0 {
		return nil
	}
	seen := make(map[string]bool, len(s.paths))
	out := make([]string, 0, len(s.paths))
	for _, raw := range s.paths {
		entry, err := cleanPATHEntry(raw)
		if err != nil {
			return err
		}
		if seen[entry] {
			continue
		}
		seen[entry] = true
		out = append(out, entry)
	}
	s.paths = out
	return nil
}

func cleanPATHEntry(raw string) (string, error) {
	if raw == "" {
		return "", fmt.Errorf("--path requires a directory")
	}
	if strings.Contains(raw, "==") {
		return "", fmt.Errorf("--path takes an install directory, not dest==src")
	}
	if strings.ContainsAny(raw, "\n\r") {
		return "", fmt.Errorf("--path %q must not contain a newline", raw)
	}
	if !strings.HasPrefix(raw, "/") {
		return "", fmt.Errorf("--path %q must be an absolute install path", raw)
	}
	for _, part := range strings.Split(raw, "/") {
		if part == ".." {
			return "", fmt.Errorf("--path %q must not contain ..", raw)
		}
	}
	cleaned := path.Clean(raw)
	if cleaned == "/" {
		return "", fmt.Errorf("--path %q is not a useful PATH directory", raw)
	}
	return cleaned, nil
}

func materializePATHFile(id string, s *settings, sess *pkg.ArchiveSession) error {
	if len(s.paths) == 0 {
		return nil
	}
	if err := safePATHFileName(id); err != nil {
		return err
	}
	dir, err := sess.TempDir("crate-paths-*")
	if err != nil {
		return err
	}
	name := filepath.Join(dir, id)
	body := strings.Join(s.paths, "\n") + "\n"
	if err := os.WriteFile(name, []byte(body), 0644); err != nil {
		return err
	}
	s.files = append(s.files, sourceItem{
		object: true,
		src:    name,
		dest:   path.Join(pathsDir, id),
	})
	return nil
}

func safePATHFileName(id string) error {
	if id == "" || id == "." || id == ".." || strings.ContainsAny(id, `/\`) {
		return fmt.Errorf("cannot write paths.d file from id %q", id)
	}
	return nil
}
