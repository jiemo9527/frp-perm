package lan

import (
	"bytes"
	"compress/flate"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"errors"
	"net/http"
	"strconv"
	"strings"

	qrcode "github.com/skip2/go-qrcode"
)

const qrPrefix = "FRP1:"

// Every character is in the QR alphanumeric set, which keeps the code small.
const base45 = "0123456789ABCDEFGHIJKLMNOPQRSTUVWXYZ $%*+-./:"

func encode45(b []byte) string {
	var s strings.Builder
	for ; len(b) > 1; b = b[2:] {
		n := int(b[0])<<8 | int(b[1])
		s.WriteByte(base45[n%45])
		s.WriteByte(base45[n/45%45])
		s.WriteByte(base45[n/2025])
	}
	if len(b) == 1 {
		s.WriteByte(base45[b[0]%45])
		s.WriteByte(base45[b[0]/45])
	}
	return s.String()
}

// identityCode carries the whole device identity, private key included, so a
// phone can import it on any network. Android reads it in Profile.scan: raw
// deflate over length-prefixed ID, host, port, token, CA, certificate and key.
func (g *Gate) identityCode(id string, rt runtimeInfo) (string, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	d, ok := g.st.Devices[id]
	if !ok || d.Disabled {
		return "", errors.New("未知或已停用的设备")
	}
	opts := g.st.options(d, rt)
	token, err := hex.DecodeString(d.Token)
	if err != nil {
		return "", errors.New("设备凭据不完整，请重置身份")
	}
	fields := [][]byte{[]byte(id), []byte(opts.Host), []byte(strconv.Itoa(opts.Port)), token}
	for _, s := range []string{g.st.CA, d.Cert, d.Private} {
		block, _ := pem.Decode([]byte(s))
		if block == nil {
			return "", errors.New("设备凭据不完整，请重置身份")
		}
		fields = append(fields, block.Bytes)
	}
	var out bytes.Buffer
	z, _ := flate.NewWriter(&out, flate.BestCompression)
	for _, f := range fields {
		z.Write(binary.BigEndian.AppendUint16(nil, uint16(len(f))))
		z.Write(f)
	}
	z.Close()
	return qrPrefix + encode45(out.Bytes()), nil
}

func (g *Gate) sendQR(w http.ResponseWriter, id string, rt runtimeInfo, source string) {
	code, err := g.identityCode(id, rt)
	if err != nil {
		http.Error(w, err.Error(), 400)
		return
	}
	// A negative size is pixels per module, so the browser never blurs edges.
	data, err := qrcode.Encode(code, qrcode.Low, -4)
	if err != nil {
		http.Error(w, "生成二维码失败", 500)
		return
	}
	g.recordEvent("export", source, id, "显示配置二维码")
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]string{"Image": "data:image/png;base64," + base64.StdEncoding.EncodeToString(data)})
}
