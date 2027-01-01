package lan

import (
	"archive/zip"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"github.com/fatedier/frp/pkg/util/version"
)

const androidVersion = "1.4.4"
const androidCoreVersion = "0.73.0-perm.5"

// Use an explicit file list rather than copying a platform directory. Never
// open the data directory or put identity, configuration or scripts into an update.
var programs = map[string][]string{
	"Windows": {"Windows/frpc.exe"},
	"Android": {"Android/FRP-WADB.apk", "Android/Shizuku-Next.apk", "Android/Shizuku-Next-LICENSE.txt"},
	"Linux":   {"Linux/x64/frpc", "Linux/arm64/frpc", "Linux/armv7/frpc"},
	"macOS":   {"macOS/x64/frpc", "macOS/arm64/frpc"},
}

func downloadProgram(w http.ResponseWriter, platform string) error {
	path, err := os.Executable()
	if err != nil {
		return err
	}
	payload, err := zip.OpenReader(filepath.Join(filepath.Dir(path), "frpc-all.zip"))
	if err != nil {
		return err
	}
	defer payload.Close()
	return writeProgram(w, &payload.Reader, platform)
}
func writeProgram(w http.ResponseWriter, payload *zip.Reader, platform string) error {
	names, ok := programs[platform]
	if !ok {
		return errors.New("unsupported platform")
	}
	files := map[string]*zip.File{}
	for _, f := range payload.File {
		if files[f.Name] != nil {
			return errors.New("duplicate entry")
		}
		files[f.Name] = f
	}
	var sums strings.Builder
	names = append(append([]string{}, names...), "LICENSE.txt")
	for _, name := range names {
		f := files[name]
		if f == nil || !f.Mode().IsRegular() || f.UncompressedSize64 == 0 || f.UncompressedSize64 > 128<<20 {
			return errors.New("missing or invalid program")
		}
		in, err := f.Open()
		if err != nil {
			return err
		}
		h := sha256.New()
		n, err := io.Copy(h, in)
		in.Close()
		if err != nil || uint64(n) != f.UncompressedSize64 {
			return errors.New("bad payload")
		}
		fmt.Fprintf(&sums, "%x  %s\n", h.Sum(nil), name)
	}
	ver := version.Full()
	if platform == "Android" {
		ver = androidVersion
	}
	label := "frp-perm-" + platform + "-" + ver + "-program"
	setDownloadHeader(w, label, label)
	dst := zip.NewWriter(w)
	for _, name := range names {
		if err := dst.Copy(files[name]); err != nil {
			panic(http.ErrAbortHandler)
		}
	}
	f, err := dst.Create("SHA256SUMS.txt")
	if err != nil {
		panic(http.ErrAbortHandler)
	}
	if _, err = io.WriteString(f, sums.String()); err != nil {
		panic(http.ErrAbortHandler)
	}
	if dst.Close() != nil {
		panic(http.ErrAbortHandler)
	}
	return nil
}
