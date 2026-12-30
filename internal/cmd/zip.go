package cmd

import (
	"fmt"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"strings"

	"applecrate/internal/pkg"
)

func openZIPArg(arg string) (*pkg.ZIP, string, error) {
	archive, inner, ok := pkg.SplitZIP(arg)
	if !ok {
		return nil, "", fmt.Errorf("%s: not a zip archive", arg)
	}
	z, err := pkg.OpenZIP(archive)
	return z, inner, err
}

func listZIP(z *pkg.ZIP, root string) error {
	var walk func(string) error
	walk = func(p string) error {
		info, err := z.Lstat(p)
		if err != nil {
			return err
		}
		label := p
		if strings.HasSuffix(info.Name, ".app") && info.Mode.IsDir() {
			label += "  [app]"
			if id, ver := zipAppMeta(z, p); id != "" {
				label += " " + id
				if ver != "" {
					label += " " + ver
				}
			}
		}
		fmt.Println(label)
		if !info.Mode.IsDir() {
			return nil
		}
		entries, err := z.ReadDir(p)
		if err != nil {
			return err
		}
		for _, e := range entries {
			child := path.Join(p, e.Name)
			if p == "/" {
				child = "/" + e.Name
			}
			if err := walk(child); err != nil {
				return err
			}
		}
		return nil
	}
	return walk(root)
}

func zipAppMeta(z *pkg.ZIP, app string) (string, string) {
	data, err := z.ReadFile(path.Join(app, "Contents", "Info.plist"))
	if err != nil {
		return "", ""
	}
	info, err := pkg.ParseInfoPlistBytes(data)
	if err != nil {
		return "", ""
	}
	ver := info.ShortVersion
	if ver == "" {
		ver = info.Version
	}
	return info.Identifier, ver
}

func extractZIP(z *pkg.ZIP, inner, dest string) error {
	info, err := z.Lstat("/" + inner)
	if err != nil {
		return err
	}
	if info.Mode.IsDir() && filepath.Base(dest) != info.Name {
		if st, err := os.Stat(dest); err == nil && st.IsDir() {
			dest = filepath.Join(dest, info.Name)
		}
	}
	if err := z.Extract("/"+inner, dest); err != nil {
		return err
	}
	if err := restoreZIPTimes(z, "/"+inner, dest); err != nil {
		return err
	}
	if runtime.GOOS == "darwin" {
		if err := restoreZIPNativeAttrs(z, "/"+inner, dest); err != nil {
			return err
		}
	}
	return pkg.StripExtractSkippedXattrs(dest)
}

func restoreZIPTimes(z *pkg.ZIP, root, dest string) error {
	info, err := z.Lstat(root)
	if err != nil {
		return err
	}
	if err := pkg.SetMtime(dest, info.ModTime, info.Mode&os.ModeSymlink != 0); err != nil {
		return err
	}
	if !info.Mode.IsDir() {
		return nil
	}
	return filepath.WalkDir(dest, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if p == dest {
			return nil
		}
		if strings.HasPrefix(d.Name(), "._") {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		rel, err := filepath.Rel(dest, p)
		if err != nil {
			return err
		}
		st, err := z.Lstat(path.Join(root, filepath.ToSlash(rel)))
		if err != nil {
			return err
		}
		return pkg.SetMtime(p, st.ModTime, st.Mode&os.ModeSymlink != 0)
	})
}

func restoreZIPNativeAttrs(z *pkg.ZIP, root, dest string) error {
	info, err := z.Lstat(root)
	if err != nil {
		return err
	}
	if err := applyZIPHostAttrs(z, root, dest); err != nil {
		return err
	}
	if !info.Mode.IsDir() {
		return nil
	}
	return filepath.WalkDir(dest, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if strings.HasPrefix(d.Name(), "._") {
			_ = os.Remove(p)
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		rel, err := filepath.Rel(dest, p)
		if err != nil {
			return err
		}
		volPath := root
		if rel != "." {
			volPath = path.Join(root, filepath.ToSlash(rel))
		}
		return applyZIPHostAttrs(z, volPath, p)
	})
}

func applyZIPHostAttrs(z *pkg.ZIP, volPath, host string) error {
	attrs, err := z.Xattrs(volPath)
	if err != nil {
		return err
	}
	for name, val := range attrs {
		if pkg.SkipXattr(name) {
			continue
		}
		if err := pkg.SetXattr(host, name, val); err != nil {
			return err
		}
	}
	return nil
}

func zipInnerApp(z *pkg.ZIP, arg, inner string) (string, error) {
	if inner != "" {
		return inner, nil
	}
	apps, err := z.Apps()
	if err != nil {
		return "", err
	}
	switch len(apps) {
	case 1:
		return strings.TrimPrefix(apps[0], "/"), nil
	case 0:
		return "", fmt.Errorf("%s: no .app bundle found", arg)
	default:
		return "", fmt.Errorf("%s contains several apps: %s", arg, strings.Join(apps, ", "))
	}
}
