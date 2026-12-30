package pkg

import (
	"archive/zip"
	"os"
)

// WriteSampleZIP writes a tiny generated zip containing Sample.app.
func WriteSampleZIP(dest string) error {
	f, err := os.Create(dest)
	if err != nil {
		return err
	}
	defer f.Close()
	w := zip.NewWriter(f)
	plist := []byte(`<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0"><dict>
<key>CFBundleIdentifier</key><string>com.example.sample</string>
<key>CFBundleShortVersionString</key><string>1.2.3</string>
<key>CFBundleVersion</key><string>123</string>
</dict></plist>
`)
	files := []struct {
		name string
		mode os.FileMode
		body []byte
	}{
		{"Sample.app/", os.ModeDir | 0755, nil},
		{"Sample.app/Contents/", os.ModeDir | 0755, nil},
		{"Sample.app/Contents/MacOS/", os.ModeDir | 0755, nil},
		{"Sample.app/Contents/Info.plist", 0644, plist},
		{"Sample.app/Contents/MacOS/Sample", 0755, []byte("#!/bin/sh\n")},
	}
	for _, file := range files {
		h := &zip.FileHeader{Name: file.name, Method: zip.Deflate}
		h.SetMode(file.mode)
		fw, err := w.CreateHeader(h)
		if err != nil {
			_ = w.Close()
			return err
		}
		if len(file.body) > 0 {
			if _, err := fw.Write(file.body); err != nil {
				_ = w.Close()
				return err
			}
		}
	}
	link := &zip.FileHeader{Name: "Sample.app/Contents/MacOS/Current", Method: zip.Deflate}
	link.SetMode(os.ModeSymlink | 0755)
	lw, err := w.CreateHeader(link)
	if err != nil {
		_ = w.Close()
		return err
	}
	if _, err := lw.Write([]byte("Sample")); err != nil {
		_ = w.Close()
		return err
	}
	side := &zip.FileHeader{Name: "__MACOSX/Sample.app/Contents/MacOS/._Sample", Method: zip.Deflate}
	side.SetMode(0644)
	sw, err := w.CreateHeader(side)
	if err != nil {
		_ = w.Close()
		return err
	}
	if _, err := sw.Write(encodeAppleDouble(map[string][]byte{
		"com.apple.cs.CodeDirectory": []byte("sample-cd"),
	})); err != nil {
		_ = w.Close()
		return err
	}
	return w.Close()
}
