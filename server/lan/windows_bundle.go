package lan

import (
	"archive/zip"
	"bytes"
	"errors"
	"io/fs"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unicode"
)

type platforms map[string]bool

func selectedPlatforms(names []string) (platforms, bool) {
	valid := platforms{"Windows": true, "Android": true, "macOS": true, "Linux": true}
	if names == nil {
		return valid, true
	}
	picked := platforms{}
	for _, name := range names {
		if !valid[name] {
			return nil, false
		}
		picked[name] = true
	}
	return picked, len(picked) > 0
}
func downloadName(label, id string, now time.Time) string {
	label = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || unicode.Is(unicode.Cf, r) || strings.ContainsRune(`<>:"/\|?*%`, r) {
			return '_'
		}
		return r
	}, strings.TrimSpace(label))
	label = strings.Trim(label, " .")
	if label == "" {
		label = id
	}
	return label + now.In(time.FixedZone("UTC+8", 8*3600)).Format("_20060102_150405.zip")
}

// Stream pre-compressed, immutable files outside the policy lock. No device material is cached.
func clientBundle(w http.ResponseWriter, id, label string, profile []byte, picked platforms, record func()) error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	payload, err := zip.OpenReader(filepath.Join(filepath.Dir(exe), "frpc-all.zip"))
	if err != nil {
		return err
	}
	defer payload.Close()
	files := map[string]bool{
		"Windows/frpc.exe":     true,
		"macOS/x64/frpc":       true,
		"macOS/arm64/frpc":     true,
		"Linux/x64/frpc":       true,
		"Linux/arm64/frpc":     true,
		"Linux/armv7/frpc":     true,
		"Android/FRP-WADB.apk": true,
		"macOS/启动.command":     true,
		"Linux/start.sh":       true,
		"Windows/启动.cmd":       true,
		"Windows/停止.cmd":       true,
		"使用说明.txt":             true,
		"iOS/导入说明.txt":         true,
		"LICENSE.txt":          true,
		"SHA256SUMS.txt":       true,
	}
	for _, f := range payload.File {
		if !files[f.Name] || !f.Mode().IsRegular() || f.UncompressedSize64 == 0 {
			return errors.New("unexpected payload entry")
		}
		delete(files, f.Name)
	}
	if len(files) != 0 {
		return errors.New("incomplete payload")
	}
	cfg, err := zip.NewReader(bytes.NewReader(profile), int64(len(profile)))
	if err != nil {
		return err
	}
	keep := func(path string) bool { group, _, sub := strings.Cut(path, "/"); return !sub || picked[group] }
	var sums strings.Builder
	for _, f := range payload.File {
		if f.Name != "SHA256SUMS.txt" {
			continue
		}
		data, err := fs.ReadFile(payload, f.Name)
		if err != nil {
			return err
		}
		for _, line := range strings.Split(strings.TrimSpace(string(data)), "\n") {
			_, path, ok := strings.Cut(line, "  ")
			if !ok {
				return errors.New("invalid checksum entry")
			}
			if keep(path) {
				sums.WriteString(line + "\n")
			}
		}
	}
	// The private key leaves first. An aborted download must still be on record.
	record()
	setDownloadHeader(w, id, label)
	dst := zip.NewWriter(w)
	for _, src := range [][]*zip.File{cfg.File, payload.File} {
		for _, f := range src {
			if !keep(f.Name) || f.Name == "SHA256SUMS.txt" {
				continue
			}
			if err := dst.Copy(f); err != nil {
				panic(http.ErrAbortHandler)
			}
		}
	}
	manifest, err := dst.Create("SHA256SUMS.txt")
	if err != nil {
		panic(http.ErrAbortHandler)
	}
	if _, err = manifest.Write([]byte(sums.String())); err != nil {
		panic(http.ErrAbortHandler)
	}
	if err := dst.Close(); err != nil {
		panic(http.ErrAbortHandler)
	}
	return nil
}
func setDownloadHeader(w http.ResponseWriter, id, label string) {
	now := time.Now()
	filename := downloadName(label, id, now)
	w.Header().Set("Content-Type", "application/zip")
	w.Header().Set("Content-Disposition", `attachment; filename="`+downloadName("", id, now)+`"; filename*=UTF-8''`+url.PathEscape(filename))
}
