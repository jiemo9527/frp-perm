package lan

import (
	"bytes"
	"crypto/sha1"
	"crypto/sha256"
	"crypto/x509"
	"encoding/asn1"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"errors"
	"math/big"
	"net/http"
	"strings"
	"time"

	qrcode "github.com/skip2/go-qrcode"
)

const qrPrefix = "FRP3:"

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

// The helpers below rebuild the exact DER that issue and signIdentity produce.
// Der.java does the same on the phone, so the code carries only what varies.
func der(tag byte, parts ...[]byte) []byte {
	b := bytes.Join(parts, nil)
	head := []byte{tag}
	switch n := len(b); {
	case n < 128:
		head = append(head, byte(n))
	case n < 256:
		head = append(head, 0x81, byte(n))
	default:
		head = append(head, 0x82, byte(n>>8), byte(n))
	}
	return append(head, b...)
}

func derInt(b []byte) []byte {
	b = bytes.TrimLeft(b, "\x00")
	if len(b) == 0 || b[0] > 127 {
		b = append([]byte{0}, b...)
	}
	return der(2, b)
}

func unhex(s string) []byte { b, _ := hex.DecodeString(s); return b }

var (
	derSigAlg = unhex("300a06082a8648ce3d040302")
	derKeyAlg = unhex("301306072a8648ce3d020106082a8648ce3d030107")
)

func derName(cn string) []byte {
	tag := byte(0x13)
	if strings.Contains(cn, "_") {
		tag = 0x0c // Not a PrintableString character.
	}
	return der(0x30, der(0x31, der(0x30, unhex("0603550403"), der(tag, []byte(cn)))))
}

type compactCert struct {
	serial, sig []byte // 16 and 64 bytes
	from, to    uint32
	point       []byte // 65 bytes, uncompressed
}

func (c compactCert) der(subject string, id []byte, ca bool) []byte {
	stamp := func(t uint32) []byte {
		return der(0x17, []byte(time.Unix(int64(t), 0).UTC().Format("060102150405Z")))
	}
	var ext []byte
	if ca {
		ext = der(0x30, unhex("300e0603551d0f0101ff040403020284"), unhex("30120603551d130101ff040830060101ff020100"), unhex("301d0603551d0e04160414"), id)
	} else {
		ext = der(0x30, unhex("300e0603551d0f0101ff040403020780"), unhex("30130603551d25040c300a06082b06010505070302"), unhex("300c0603551d130101ff04023000"), unhex("301f0603551d23041830168014"), id)
	}
	tbs := der(0x30, unhex("a003020102"), derInt(c.serial), derSigAlg, derName("FRP device CA"), der(0x30, stamp(c.from), stamp(c.to)), derName(subject),
		der(0x30, derKeyAlg, der(3, []byte{0}, c.point)), der(0xa3, ext))
	return der(0x30, tbs, derSigAlg, der(3, []byte{0}, der(0x30, derInt(c.sig[:32]), derInt(c.sig[32:]))))
}

func parseCompact(raw []byte) (c compactCert, ok bool) {
	x, err := x509.ParseCertificate(raw)
	if err != nil {
		return c, false
	}
	var sig struct{ R, S *big.Int }
	if _, err = asn1.Unmarshal(x.Signature, &sig); err != nil {
		return c, false
	}
	spki := x.RawSubjectPublicKeyInfo
	if len(spki) < 65 || x.SerialNumber.BitLen() > 128 || sig.R.BitLen() > 256 || sig.S.BitLen() > 256 {
		return c, false
	}
	c.serial = x.SerialNumber.FillBytes(make([]byte, 16))
	c.sig = append(sig.R.FillBytes(make([]byte, 32)), sig.S.FillBytes(make([]byte, 32))...)
	c.from, c.to = uint32(x.NotBefore.Unix()), uint32(x.NotAfter.Unix())
	c.point = spki[len(spki)-65:]
	return c, true
}

func compress(point []byte) []byte { return append([]byte{2 + point[64]&1}, point[1:33]...) }

func privateDER(d, point []byte) []byte {
	return der(0x30, unhex("020100"), derKeyAlg, der(4, der(0x30, unhex("020101"), der(4, d), der(0xa1, der(3, []byte{0}, point)))))
}

// identityCode carries the whole device identity, private key included, so a
// phone can import it on any network. Android reads it in Profile.scan. One code
// has to stay small enough for a phone to read off a screen.
func (g *Gate) identityCode(id string, rt runtimeInfo) (string, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	d, ok := g.st.Devices[id]
	if !ok || d.Disabled {
		return "", errors.New("未知或已停用的设备")
	}
	opts := g.st.options(d, rt)
	token, err := hex.DecodeString(d.Token)
	if err != nil || len(token) != 32 || len(opts.Host) > 253 {
		return "", errors.New("设备凭据不完整，请重置身份")
	}
	var raw [3][]byte
	for i, s := range []string{g.st.CA, d.Cert, d.Private} {
		block, _ := pem.Decode([]byte(s))
		if block == nil {
			return "", errors.New("设备凭据不完整，请重置身份")
		}
		raw[i] = block.Bytes
	}
	ca, ok1 := parseCompact(raw[0])
	own, ok2 := parseCompact(raw[1])
	unsupported := errors.New("这台设备的证书格式不支持扫码，请下载 ZIP 导入")
	if !ok1 || !ok2 || len(raw[2]) != 138 {
		return "", unsupported
	}
	// Go derived the CA key ID with SHA-1 before it moved to SHA-256.
	long, short := sha256.Sum256(ca.point), sha1.Sum(ca.point)
	kind, keyID := byte(0), long[:20]
	if bytes.Contains(raw[0], short[:]) {
		kind, keyID = 1, short[:]
	}
	// Never show a code the phone would turn into something else.
	if !bytes.Equal(ca.der("FRP device CA", keyID, true), raw[0]) || !bytes.Equal(own.der(id, keyID, false), raw[1]) ||
		!bytes.Equal(privateDER(raw[2][36:68], own.point), raw[2]) {
		return "", unsupported
	}
	var b []byte
	b = append(append(b, byte(len(id))), id...)
	b = append(append(b, byte(len(opts.Host))), opts.Host...)
	b = binary.BigEndian.AppendUint16(b, uint16(opts.Port))
	b = append(append(append(b, token...), raw[2][36:68]...), compress(own.point)...)
	for _, c := range []compactCert{ca, own} {
		b = append(b, c.serial...)
		b = binary.BigEndian.AppendUint32(binary.BigEndian.AppendUint32(b, c.from), c.to)
		b = append(b, c.sig...)
	}
	b = append(b, kind)
	return qrPrefix + encode45(append(b, compress(ca.point)...)), nil
}

func (g *Gate) sendQR(w http.ResponseWriter, id string, rt runtimeInfo, source string) {
	code, err := g.identityCode(id, rt)
	if err != nil {
		http.Error(w, err.Error(), 400)
		return
	}
	// A negative size is pixels per module, so the browser never blurs edges.
	data, err := qrcode.Encode(code, qrcode.Low, -6)
	if err != nil {
		http.Error(w, "生成二维码失败", 500)
		return
	}
	g.recordEvent("export", source, id, "显示配置二维码")
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]string{"Image": "data:image/png;base64," + base64.StdEncoding.EncodeToString(data)})
}
