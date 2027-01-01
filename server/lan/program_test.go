package lan

import (
	"archive/zip"
	"bytes"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestProgramOnly(t *testing.T) {
	var src bytes.Buffer
	z := zip.NewWriter(&src)
	for _, n := range []string{"Windows/frpc.exe", "Windows/frpc.toml", "Windows/client.key", "macOS/arm64/frpc", "Linux/x64/frpc", "Android/FRP-WADB.apk", "Windows/启动.cmd", "LICENSE.txt"} {
		f, err := z.Create(n)
		if err != nil {
			t.Fatal(err)
		}
		f.Write([]byte(n))
	}
	z.Close()
	reader, err := zip.NewReader(bytes.NewReader(src.Bytes()), int64(src.Len()))
	if err != nil {
		t.Fatal(err)
	}
	w := httptest.NewRecorder()
	if err := writeProgram(w, reader, "Windows"); err != nil {
		t.Fatal(err)
	}
	dst, err := zip.NewReader(bytes.NewReader(w.Body.Bytes()), int64(w.Body.Len()))
	if err != nil {
		t.Fatal(err)
	}
	if len(dst.File) != 3 {
		t.Fatal("program, license and digest only", len(dst.File))
	}
	for _, n := range []string{"Windows/frpc.exe", "LICENSE.txt", "SHA256SUMS.txt"} {
		if _, err := dst.Open(n); err != nil {
			t.Fatal(err)
		}
	}
	if !strings.Contains(w.Header().Get("Content-Disposition"), "Windows") {
		t.Fatal("missing program name")
	}
	for _, p := range []string{"", "iOS", "Windows/..", "macOS", "Linux", "Android"} {
		bad := httptest.NewRecorder()
		if writeProgram(bad, reader, p) == nil || bad.Body.Len() != 0 {
			t.Fatal("accepted unknown or incomplete program", p)
		}
	}
}
