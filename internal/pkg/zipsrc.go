package pkg

import (
	"archive/zip"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// IsZIP reports whether path looks like a zip archive.
func IsZIP(name string) bool {
	return strings.EqualFold(filepath.Ext(name), ".zip")
}

// SplitZIP splits a source of the form Archive.zip or Archive.zip:Inner/Path.
func SplitZIP(src string) (archive, inner string, ok bool) {
	if src == "" {
		return "", "", false
	}
	if raw, inner, ok := SplitRemote(src); ok {
		if remoteExt(raw) == ".zip" {
			return raw, inner, true
		}
		return "", "", false
	}
	if IsZIP(src) {
		return src, "", true
	}
	for i := 0; i < len(src); i++ {
		if src[i] != ':' {
			continue
		}
		left, right := src[:i], src[i+1:]
		if left != "" && IsZIP(left) {
			return left, strings.TrimPrefix(right, "/"), true
		}
	}
	return "", "", false
}

// ZIPInfo is one indexed member of a zip archive.
type ZIPInfo struct {
	Name    string
	Mode    os.FileMode
	Size    int64
	ModTime time.Time
	Nlink   uint32
	LinkID  uint64
}

type zipEntry struct {
	info   ZIPInfo
	file   *zip.File
	target string
}

// ZIP is an opened zip archive indexed in memory. File bytes stay in the
// zip until a caller reads them.
type ZIP struct {
	path    string
	rc      *zip.ReadCloser
	entries map[string]*zipEntry
	kids    map[string][]string
	sides   map[string][]byte
}

// OpenZIP indexes name without extracting it to a host directory.
func OpenZIP(name string) (*ZIP, error) {
	rc, err := zip.OpenReader(name)
	if err != nil {
		return nil, err
	}
	z := &ZIP{
		path:    name,
		rc:      rc,
		entries: map[string]*zipEntry{},
		kids:    map[string][]string{},
		sides:   map[string][]byte{},
	}
	if err := z.load(); err != nil {
		_ = rc.Close()
		return nil, err
	}
	Tracef("open zip %s entries=%d", name, len(z.entries))
	return z, nil
}

// Close releases the archive.
func (z *ZIP) Close() error {
	if z == nil || z.rc == nil {
		return nil
	}
	err := z.rc.Close()
	z.rc = nil
	return err
}

func (z *ZIP) load() error {
	z.ensureDir("/", ZIPInfo{Name: "/", Mode: os.ModeDir | 0755, ModTime: time.Unix(0, 0), Nlink: 1})
	var link uint64 = 1
	for _, f := range z.rc.File {
		name := zipMemberName(f.Name)
		if name == "" || name == "/" {
			continue
		}
		if zipSidecarPath(name) {
			data, err := readZipFile(f)
			if err != nil {
				return fmt.Errorf("%s: %s: %w", z.path, f.Name, err)
			}
			z.sides[name] = data
			continue
		}
		if zipMetaPath(name) {
			continue
		}
		mode := zipFileMode(f)
		info := ZIPInfo{
			Name:    path.Base(name),
			Mode:    mode,
			Size:    int64(f.UncompressedSize64),
			ModTime: f.Modified,
			Nlink:   1,
			LinkID:  link,
		}
		link++
		if err := z.ensureParents(name); err != nil {
			return err
		}
		switch {
		case mode.IsDir():
			z.ensureDir(name, info)
		case mode&os.ModeSymlink != 0:
			data, err := readZipFile(f)
			if err != nil {
				return fmt.Errorf("%s: %s: %w", z.path, f.Name, err)
			}
			info.Size = int64(len(data))
			z.add(name, &zipEntry{info: info, file: f, target: string(data)})
		case mode.IsRegular():
			z.add(name, &zipEntry{info: info, file: f})
		default:
			return fmt.Errorf("%s: %s: unsupported file type %s", z.path, f.Name, mode.Type())
		}
	}
	for parent := range z.kids {
		sort.Strings(z.kids[parent])
	}
	return nil
}

func (z *ZIP) ensureParents(name string) error {
	dir := path.Dir(name)
	for dir != "/" && dir != "." {
		z.ensureDir(dir, ZIPInfo{Name: path.Base(dir), Mode: os.ModeDir | 0755, ModTime: time.Unix(0, 0), Nlink: 1})
		dir = path.Dir(dir)
	}
	return nil
}

func (z *ZIP) ensureDir(name string, info ZIPInfo) {
	if _, ok := z.entries[name]; ok {
		if info.Mode.IsDir() && z.entries[name].info.Mode.Perm() == 0755 && info.Mode.Perm() != 0 {
			z.entries[name].info.Mode = info.Mode
			z.entries[name].info.ModTime = info.ModTime
		}
		return
	}
	info.Mode |= os.ModeDir
	z.add(name, &zipEntry{info: info})
}

func (z *ZIP) add(name string, e *zipEntry) {
	if _, ok := z.entries[name]; ok {
		return
	}
	z.entries[name] = e
	if name == "/" {
		return
	}
	parent := path.Dir(name)
	z.kids[parent] = append(z.kids[parent], name)
}

// Lstat returns metadata for path.
func (z *ZIP) Lstat(p string) (ZIPInfo, error) {
	e, ok := z.entries[zipClean(p)]
	if !ok {
		return ZIPInfo{}, fmt.Errorf("%s: %s not found", z.path, p)
	}
	return e.info, nil
}

// ReadDir lists a directory.
func (z *ZIP) ReadDir(p string) ([]ZIPInfo, error) {
	p = zipClean(p)
	e, ok := z.entries[p]
	if !ok {
		return nil, fmt.Errorf("%s: %s not found", z.path, p)
	}
	if !e.info.Mode.IsDir() {
		return nil, fmt.Errorf("%s: %s is not a directory", z.path, p)
	}
	var out []ZIPInfo
	for _, child := range z.kids[p] {
		out = append(out, z.entries[child].info)
	}
	return out, nil
}

// Apps returns top-level .app bundles.
func (z *ZIP) Apps() ([]string, error) {
	var apps []string
	for _, child := range z.kids["/"] {
		e := z.entries[child]
		if e.info.Mode.IsDir() && strings.HasSuffix(e.info.Name, ".app") {
			apps = append(apps, child)
		}
	}
	return apps, nil
}

// Readlink returns a symlink target.
func (z *ZIP) Readlink(p string) (string, error) {
	e, ok := z.entries[zipClean(p)]
	if !ok {
		return "", fmt.Errorf("%s: %s not found", z.path, p)
	}
	if e.info.Mode&os.ModeSymlink == 0 {
		return "", fmt.Errorf("%s: %s is not a symlink", z.path, p)
	}
	return e.target, nil
}

// ReadFile returns a regular file's contents.
func (z *ZIP) ReadFile(p string) ([]byte, error) {
	e, ok := z.entries[zipClean(p)]
	if !ok {
		return nil, fmt.Errorf("%s: %s not found", z.path, p)
	}
	if !e.info.Mode.IsRegular() {
		return nil, fmt.Errorf("%s: %s is not a regular file", z.path, p)
	}
	return readZipFile(e.file)
}

// Xattrs returns AppleDouble attributes stored for path, if any.
func (z *ZIP) Xattrs(p string) (map[string][]byte, error) {
	p = zipClean(p)
	for _, side := range zipSidecarCandidates(p) {
		data, ok := z.sides[side]
		if !ok {
			continue
		}
		return decodeAppleDouble(data)
	}
	return nil, nil
}

// Verify checks that every member can be read.
func (z *ZIP) Verify() error {
	for name, e := range z.entries {
		switch {
		case e.info.Mode.IsDir():
			if _, err := z.ReadDir(name); err != nil {
				return err
			}
		case e.info.Mode&os.ModeSymlink != 0:
			if _, err := z.Readlink(name); err != nil {
				return err
			}
		case e.info.Mode.IsRegular():
			data, err := z.ReadFile(name)
			if err != nil {
				return err
			}
			if int64(len(data)) != e.info.Size {
				return fmt.Errorf("%s: %s: read %d bytes, want %d", z.path, name, len(data), e.info.Size)
			}
		}
	}
	return nil
}

// Extract writes path to dest.
func (z *ZIP) Extract(src, dest string) error {
	src = zipClean(src)
	e, ok := z.entries[src]
	if !ok {
		return fmt.Errorf("%s: %s not found", z.path, src)
	}
	return z.extract(src, dest, e)
}

func (z *ZIP) extract(src, dest string, e *zipEntry) error {
	switch {
	case e.info.Mode.IsDir():
		if err := os.MkdirAll(dest, e.info.Mode.Perm()); err != nil {
			return err
		}
		for _, child := range z.kids[src] {
			if err := z.extract(child, filepath.Join(dest, z.entries[child].info.Name), z.entries[child]); err != nil {
				return err
			}
		}
		return os.Chmod(dest, e.info.Mode.Perm())
	case e.info.Mode&os.ModeSymlink != 0:
		_ = os.Remove(dest)
		return os.Symlink(e.target, dest)
	case e.info.Mode.IsRegular():
		data, err := z.ReadFile(src)
		if err != nil {
			return err
		}
		if err := os.MkdirAll(filepath.Dir(dest), 0755); err != nil {
			return err
		}
		if err := os.WriteFile(dest, data, e.info.Mode.Perm()); err != nil {
			return err
		}
		return os.Chmod(dest, e.info.Mode.Perm()|e.info.Mode&(os.ModeSetuid|os.ModeSetgid|os.ModeSticky))
	default:
		return fmt.Errorf("%s: unsupported file type", src)
	}
}

func zipClean(p string) string {
	if p == "" || p == "/" {
		return "/"
	}
	return path.Clean("/" + strings.TrimPrefix(p, "/"))
}

func zipMemberName(name string) string {
	name = strings.ReplaceAll(name, "\\", "/")
	name = strings.TrimPrefix(name, "./")
	name = strings.TrimSuffix(name, "/")
	if name == "" || name == "." {
		return "/"
	}
	return zipClean(name)
}

func zipMetaPath(name string) bool {
	return name == "/__MACOSX" || strings.HasPrefix(name, "/__MACOSX/")
}

func zipSidecarPath(name string) bool {
	base := path.Base(name)
	return strings.HasPrefix(base, "._")
}

func zipSidecarCandidates(p string) []string {
	base := "._" + path.Base(p)
	if p == "/" {
		base = "._."
	}
	dir := path.Dir(p)
	beside := path.Join(dir, base)
	mac := path.Join("/__MACOSX", strings.TrimPrefix(beside, "/"))
	if dir == "/" {
		mac = "/__MACOSX/" + base
	}
	return []string{beside, mac}
}

func zipFileMode(f *zip.File) os.FileMode {
	mode := f.Mode()
	if strings.HasSuffix(f.Name, "/") && !mode.IsDir() {
		mode |= os.ModeDir
	}
	if mode.Perm() == 0 {
		if mode.IsDir() {
			mode |= 0755
		} else if mode&os.ModeSymlink == 0 {
			mode |= 0644
		}
	}
	return mode
}

func readZipFile(f *zip.File) ([]byte, error) {
	r, err := f.Open()
	if err != nil {
		return nil, err
	}
	defer r.Close()
	return io.ReadAll(r)
}
